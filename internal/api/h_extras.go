package api

// 网页、手机、Mac 共用的“账号数据”：评分、智能歌单、网络电台、播客。
// 这些以前只存在 App 本机，现在都放在服务器上，三端看到的一样。

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/library"
	"smplayer/internal/podcast"
)

func stamp() string { return time.Now().UTC().Format(time.RFC3339) }

// --- ratings ---

// SetRating stores a 1–5 star rating; 0 clears it.
func SetRating(ctx context.Context, db *sql.DB, u int64, kind string, id int64, rating int) error {
	if rating <= 0 {
		_, err := db.ExecContext(ctx, `DELETE FROM ratings WHERE user_id=? AND kind=? AND ref_id=?`, u, kind, id)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO ratings(user_id, kind, ref_id, rating, updated_at) VALUES(?,?,?,?,?)
		ON CONFLICT(user_id, kind, ref_id) DO UPDATE SET rating=excluded.rating, updated_at=excluded.updated_at`, u, kind, id, min(rating, 5), stamp())
	return err
}

// Ratings returns the user's ratings of one kind (id -> stars).
func Ratings(ctx context.Context, db *sql.DB, u int64, kind string) map[int64]int {
	out := map[int64]int{}
	rows, err := db.QueryContext(ctx, `SELECT ref_id, rating FROM ratings WHERE user_id=? AND kind=?`, u, kind)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v int
		rows.Scan(&id, &v)
		out[id] = v
	}
	return out
}

func (s *Server) ratings(w http.ResponseWriter, r *http.Request) {
	out := map[string]map[string]int{}
	for _, k := range []string{"track", "album", "artist"} {
		m := map[string]int{}
		for id, v := range Ratings(r.Context(), s.S.DB, uid(r), k) {
			m[strconv.FormatInt(id, 10)] = v
		}
		out[k] = m
	}
	writeJSON(w, out)
}

func (s *Server) putRating(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	id, ok := pathID(r)
	if !validKind(kind) || !ok {
		httpErr(w, 400, "bad request")
		return
	}
	var b struct {
		Rating int `json:"rating"`
	}
	if err := readJSON(r, &b); err != nil {
		httpErr(w, 400, "bad json")
		return
	}
	if err := SetRating(r.Context(), s.S.DB, uid(r), kind, id, b.Rating); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]int{"rating": max(0, min(b.Rating, 5))})
}

// --- small per-user documents (smart playlists) ---

var userDataKeys = map[string]bool{"smart": true}

// UserData returns a stored JSON document ("" if never saved).
func UserData(ctx context.Context, db *sql.DB, u int64, k string) (string, string) {
	var v, at string
	db.QueryRowContext(ctx, `SELECT v, updated_at FROM user_data WHERE user_id=? AND k=?`, u, k).Scan(&v, &at)
	return v, at
}

// PutUserData stores a JSON document.
func PutUserData(ctx context.Context, db *sql.DB, u int64, k, v string) error {
	if !userDataKeys[k] {
		return errors.New("unknown key")
	}
	if len(v) > 256<<10 || !json.Valid([]byte(v)) {
		return errors.New("bad json")
	}
	_, err := db.ExecContext(ctx, `INSERT INTO user_data(user_id, k, v, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(user_id, k) DO UPDATE SET v=excluded.v, updated_at=excluded.updated_at`, u, k, v, stamp())
	return err
}

func (s *Server) getUserData(w http.ResponseWriter, r *http.Request) {
	k := r.PathValue("k")
	if !userDataKeys[k] {
		httpErr(w, 404, "not found")
		return
	}
	v, at := UserData(r.Context(), s.S.DB, uid(r), k)
	if v == "" {
		v = "null"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(`{"updated_at":` + jsonString(at) + `,"value":` + v + `}`))
}

func (s *Server) putUserData(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		httpErr(w, 400, "too large")
		return
	}
	if err := PutUserData(r.Context(), s.S.DB, uid(r), r.PathValue("k"), string(raw)); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// --- smart playlists ---

// SmartRule matches the apps' SmartPlaylist (same JSON).
type SmartRule struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Icon           string  `json:"icon,omitempty"`
	Source         string  `json:"source"`
	Genre          *string `json:"genre,omitempty"`
	FromYear       *int    `json:"fromYear,omitempty"`
	ToYear         *int    `json:"toYear,omitempty"`
	MinRating      int     `json:"minRating"`
	SkipPlayedDays int     `json:"skipPlayedDays"`
	LosslessOnly   bool    `json:"losslessOnly"`
	HiResOnly      bool    `json:"hiResOnly"`
	Order          string  `json:"order"`
	Limit          int     `json:"limit"`
}

// GenerateSmart picks tracks by a rule, all in SQL.
func (s *Server) GenerateSmart(ctx context.Context, u int64, p SmartRule) ([]library.Track, error) {
	where := []string{"t.present=1"}
	args := []any{}
	albumsBy := func(q string) {
		where = append(where, "t.album_id IN ("+q+")")
		args = append(args, u)
	}
	switch p.Source {
	case "starred":
		where = append(where, "t.id IN (SELECT ref_id FROM favorites WHERE user_id=? AND kind='track')")
		args = append(args, u)
	case "newestAlbums":
		where = append(where, "t.album_id IN (SELECT id FROM albums WHERE present=1 ORDER BY added_at DESC, id DESC LIMIT 25)")
	case "frequentAlbums":
		albumsBy(`SELECT t2.album_id FROM plays p JOIN tracks t2 ON t2.id=p.track_id WHERE p.user_id=? AND t2.album_id IS NOT NULL GROUP BY t2.album_id ORDER BY count(*) DESC LIMIT 25`)
	case "recentAlbums":
		albumsBy(`SELECT t2.album_id FROM plays p JOIN tracks t2 ON t2.id=p.track_id WHERE p.user_id=? AND t2.album_id IS NOT NULL GROUP BY t2.album_id ORDER BY max(p.played_at) DESC LIMIT 25`)
	case "highestAlbums":
		albumsBy(`SELECT ref_id FROM ratings WHERE user_id=? AND kind='album' ORDER BY rating DESC, updated_at DESC LIMIT 25`)
	}
	// 年代、评分都用 IN (小集合)：从专辑 / 评分表出发查，比逐首判断快得多
	if p.FromYear != nil || p.ToYear != nil {
		from, to := 1, 9999
		if p.FromYear != nil {
			from = max(1, *p.FromYear)
		}
		if p.ToYear != nil {
			to = *p.ToYear
		}
		where = append(where, "t.album_id IN (SELECT id FROM albums WHERE present=1 AND year BETWEEN ? AND ?)")
		args = append(args, from, to)
	}
	if p.MinRating > 0 {
		where = append(where, "t.id IN (SELECT ref_id FROM ratings WHERE user_id=? AND kind='track' AND rating>=?)")
		args = append(args, u, p.MinRating)
	}
	if p.SkipPlayedDays > 0 {
		where = append(where, "NOT EXISTS(SELECT 1 FROM plays pp WHERE pp.user_id=? AND pp.track_id=t.id AND pp.played_at>=?)")
		args = append(args, u, time.Now().AddDate(0, 0, -p.SkipPlayedDays).UTC().Format(time.RFC3339))
	}
	hires := "(COALESCE(f.bits,0)>16 OR COALESCE(f.sample_rate,0)>48000 OR f.ext IN ('dsf','dff'))"
	if p.HiResOnly {
		where = append(where, hires)
	} else if p.LosslessOnly {
		where = append(where, "f.ext IN ('flac','wav','ape','dsf','dff','wv','aiff','alac')")
	}
	plays := fmt.Sprintf("(SELECT count(*) FROM plays pc WHERE pc.user_id=%d AND pc.track_id=t.id)", u)
	order := map[string]string{
		"newest":      "COALESCE(al.year,0) DESC, random()",
		"oldest":      "COALESCE(NULLIF(al.year,0),9999), random()",
		"mostPlayed":  plays + " DESC, random()",
		"leastPlayed": plays + ", random()",
		"title":       "t.title",
	}[p.Order]
	if order == "" {
		order = "random()"
	}
	limit := p.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := `SELECT t.id FROM tracks t JOIN files f ON f.fid=t.fid LEFT JOIN albums al ON al.id=t.album_id WHERE ` +
		strings.Join(where, " AND ") + " ORDER BY " + order + " LIMIT ?"
	rows, err := s.S.DB.QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	return s.Lib.TracksByID(ctx, u, ids)
}

func (s *Server) smartGenerate(w http.ResponseWriter, r *http.Request) {
	var p SmartRule
	if err := readJSON(r, &p); err != nil {
		httpErr(w, 400, "bad json")
		return
	}
	ts, err := s.GenerateSmart(r.Context(), uid(r), p)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, ts)
}

// --- internet radio ---

type RadioStation struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	StreamURL string `json:"stream_url"`
	HomeURL   string `json:"home_url"`
}

func RadioStations(ctx context.Context, db *sql.DB, u int64) ([]RadioStation, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, stream_url, home_url FROM radio_stations WHERE user_id=? ORDER BY id`, u)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RadioStation{}
	for rows.Next() {
		var st RadioStation
		rows.Scan(&st.ID, &st.Name, &st.StreamURL, &st.HomeURL)
		out = append(out, st)
	}
	return out, rows.Err()
}

func cleanURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("地址要以 http:// 或 https:// 开头")
	}
	return raw, nil
}

// SaveRadio adds (ID 0) or updates one of the user's stations.
func SaveRadio(ctx context.Context, db *sql.DB, u int64, st RadioStation) (int64, error) {
	var err error
	if st.StreamURL, err = cleanURL(st.StreamURL); err != nil {
		return 0, err
	}
	if st.HomeURL != "" {
		if st.HomeURL, err = cleanURL(st.HomeURL); err != nil {
			return 0, err
		}
	}
	st.Name = strings.TrimSpace(st.Name)
	if st.Name == "" {
		pu, _ := url.Parse(st.StreamURL)
		st.Name = pu.Host
	}
	if st.ID == 0 {
		res, err := db.ExecContext(ctx, `INSERT INTO radio_stations(user_id, name, stream_url, home_url, created_at) VALUES(?,?,?,?,?)`, u, st.Name, st.StreamURL, st.HomeURL, stamp())
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	res, err := db.ExecContext(ctx, `UPDATE radio_stations SET name=?, stream_url=?, home_url=? WHERE id=? AND user_id=?`, st.Name, st.StreamURL, st.HomeURL, st.ID, u)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errNoRows
	}
	return st.ID, nil
}

func DeleteRadio(ctx context.Context, db *sql.DB, u, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM radio_stations WHERE id=? AND user_id=?`, id, u)
	return err
}

func (s *Server) radios(w http.ResponseWriter, r *http.Request) {
	out, err := RadioStations(r.Context(), s.S.DB, uid(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) saveRadio(w http.ResponseWriter, r *http.Request) {
	var st RadioStation
	if err := readJSON(r, &st); err != nil {
		httpErr(w, 400, "bad json")
		return
	}
	st.ID, _ = pathID(r)
	id, err := SaveRadio(r.Context(), s.S.DB, uid(r), st)
	if err != nil {
		if errors.Is(err, errNoRows) {
			s.fail(w, err)
		} else {
			httpErr(w, 400, err.Error())
		}
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}

func (s *Server) deleteRadio(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if err := DeleteRadio(r.Context(), s.S.DB, uid(r), id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// radioStream relays a station so the HTTPS page can play http:// streams.
func (s *Server) radioStream(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	var u string
	if err := s.S.DB.QueryRowContext(r.Context(), `SELECT stream_url FROM radio_stations WHERE id=? AND user_id=?`, id, uid(r)).Scan(&u); err != nil {
		s.fail(w, err)
		return
	}
	s.Net.Relay(w, r, u)
}

// --- podcasts ---

type PodcastChannel struct {
	ID          int64            `json:"id"`
	URL         string           `json:"url"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	ImageURL    string           `json:"image_url,omitempty"`
	Status      string           `json:"status"` // new | completed | error
	Error       string           `json:"error,omitempty"`
	RefreshedAt string           `json:"refreshed_at,omitempty"`
	NEpisodes   int              `json:"n_episodes"`
	Episodes    []PodcastEpisode `json:"episodes,omitempty"`
}

type PodcastEpisode struct {
	ID          int64  `json:"id"`
	ChannelID   int64  `json:"channel_id"`
	Channel     string `json:"channel,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Published   string `json:"published"`
	Duration    int    `json:"duration"`
	Mime        string `json:"mime"`
	Size        int64  `json:"size"`
}

// PodcastChannels lists the user's subscriptions (id 0 = all).
func (s *Server) PodcastChannels(ctx context.Context, u, id int64, episodes bool) ([]PodcastChannel, error) {
	q := `SELECT c.id, c.url, c.title, c.description, c.image_url, c.status, c.error, COALESCE(c.refreshed_at,''),
		(SELECT count(*) FROM podcast_episodes e WHERE e.channel_id=c.id) FROM podcast_channels c WHERE c.user_id=?`
	args := []any{u}
	if id > 0 {
		q += " AND c.id=?"
		args = append(args, id)
	}
	rows, err := s.S.DB.QueryContext(ctx, q+" ORDER BY c.id DESC", args...)
	if err != nil {
		return nil, err
	}
	out := []PodcastChannel{}
	for rows.Next() {
		var c PodcastChannel
		rows.Scan(&c.ID, &c.URL, &c.Title, &c.Description, &c.ImageURL, &c.Status, &c.Error, &c.RefreshedAt, &c.NEpisodes)
		if c.Title == "" {
			c.Title = c.URL
		}
		out = append(out, c)
	}
	rows.Close()
	if episodes {
		for i := range out {
			out[i].Episodes, _ = s.episodes(ctx, "WHERE e.channel_id=? ORDER BY e.published DESC, e.id DESC LIMIT 500", out[i].ID)
		}
	}
	return out, nil
}

func (s *Server) episodes(ctx context.Context, tail string, args ...any) ([]PodcastEpisode, error) {
	rows, err := s.S.DB.QueryContext(ctx, `SELECT e.id, e.channel_id, c.title, e.title, e.description, e.published, e.duration, e.mime, e.size
		FROM podcast_episodes e JOIN podcast_channels c ON c.id=e.channel_id `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PodcastEpisode{}
	for rows.Next() {
		var e PodcastEpisode
		rows.Scan(&e.ID, &e.ChannelID, &e.Channel, &e.Title, &e.Description, &e.Published, &e.Duration, &e.Mime, &e.Size)
		out = append(out, e)
	}
	return out, rows.Err()
}

// NewestEpisodes lists the latest episodes across the user's subscriptions.
func (s *Server) NewestEpisodes(ctx context.Context, u int64, n int) ([]PodcastEpisode, error) {
	if n <= 0 || n > 200 {
		n = 20
	}
	return s.episodes(ctx, "WHERE c.user_id=? ORDER BY e.published DESC, e.id DESC LIMIT ?", u, n)
}

// AddPodcast subscribes to a feed and fetches it in the background.
func (s *Server) AddPodcast(ctx context.Context, u int64, raw string) (int64, error) {
	raw, err := cleanURL(raw)
	if err != nil {
		return 0, err
	}
	var id int64
	if s.S.DB.QueryRowContext(ctx, `SELECT id FROM podcast_channels WHERE user_id=? AND url=?`, u, raw).Scan(&id) == nil {
		return id, nil
	}
	res, err := s.S.DB.ExecContext(ctx, `INSERT INTO podcast_channels(user_id, url, created_at) VALUES(?,?,?)`, u, raw, stamp())
	if err != nil {
		return 0, err
	}
	id, _ = res.LastInsertId()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		s.RefreshPodcast(ctx, id)
	}()
	return id, nil
}

func (s *Server) DeletePodcast(ctx context.Context, u, id int64) error {
	res, err := s.S.DB.ExecContext(ctx, `DELETE FROM podcast_channels WHERE id=? AND user_id=?`, id, u)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		_, err = s.S.DB.ExecContext(ctx, `DELETE FROM podcast_episodes WHERE channel_id=?`, id)
	}
	return err
}

// RefreshPodcast re-reads one feed.
func (s *Server) RefreshPodcast(ctx context.Context, id int64) error {
	var raw string
	if err := s.S.DB.QueryRowContext(ctx, `SELECT url FROM podcast_channels WHERE id=?`, id).Scan(&raw); err != nil {
		return err
	}
	body, err := s.Net.Get(ctx, raw, 20<<20)
	var f *podcast.Feed
	if err == nil {
		f, err = podcast.Parse(body)
	}
	if err != nil {
		s.S.DB.ExecContext(ctx, `UPDATE podcast_channels SET status='error', error=?, refreshed_at=? WHERE id=?`, err.Error(), stamp(), id)
		s.Log.Warn("podcast refresh", "id", id, "err", err)
		return err
	}
	tx, err := s.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `UPDATE podcast_channels SET title=?, description=?, image_url=?, status='completed', error='', refreshed_at=? WHERE id=?`,
		f.Title, f.Description, f.Image, stamp(), id)
	for _, e := range f.Episodes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO podcast_episodes(channel_id, guid, title, description, published, duration, audio_url, mime, size, image_url)
			VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(channel_id, guid) DO UPDATE SET title=excluded.title, description=excluded.description,
			published=excluded.published, duration=excluded.duration, audio_url=excluded.audio_url, mime=excluded.mime, size=excluded.size, image_url=excluded.image_url`,
			id, e.GUID, e.Title, e.Description, e.Published, e.Duration, e.AudioURL, e.Mime, e.Size, e.Image); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RefreshPodcasts re-reads every feed of a user (0 = everyone).
func (s *Server) RefreshPodcasts(ctx context.Context, u int64) {
	q, args := `SELECT id FROM podcast_channels`, []any{}
	if u > 0 {
		q, args = q+` WHERE user_id=?`, append(args, u)
	}
	rows, err := s.S.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		s.RefreshPodcast(ctx, id)
	}
}

// PodcastLoop refreshes all feeds every six hours.
func (s *Server) PodcastLoop(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.RefreshPodcasts(ctx, 0)
		}
	}
}

// EpisodeURL returns the audio of one of the user's episodes.
func (s *Server) EpisodeURL(ctx context.Context, u, id int64) (string, error) {
	var raw string
	err := s.S.DB.QueryRowContext(ctx, `SELECT e.audio_url FROM podcast_episodes e JOIN podcast_channels c ON c.id=e.channel_id WHERE e.id=? AND c.user_id=?`, id, u).Scan(&raw)
	return raw, err
}

// ServePodcastCover writes the artwork of one of user u's channels (cached like
// album covers). Other users' channels are not found, before any cache lookup.
func (s *Server) ServePodcastCover(w http.ResponseWriter, r *http.Request, u, id int64, size int) {
	var img string
	s.S.DB.QueryRowContext(r.Context(), `SELECT image_url FROM podcast_channels WHERE id=? AND user_id=?`, id, u).Scan(&img)
	if img == "" {
		httpErr(w, 404, "no cover")
		return
	}
	h := sha1.Sum([]byte(img))
	key := fmt.Sprintf("podcast%d_%s", id, hex.EncodeToString(h[:4]))
	p, err := s.Art.Get(r.Context(), key, size, "", func(ctx context.Context) ([]byte, error) {
		b, err := s.Net.Get(ctx, img, 15<<20)
		if err != nil && (strings.HasPrefix(err.Error(), "HTTP 404") || strings.HasPrefix(err.Error(), "HTTP 410")) {
			return nil, art.ErrNoArt
		}
		return b, err
	}, false)
	if err != nil {
		httpErr(w, 404, "no cover")
		return
	}
	s.serveArt(w, r, p)
}

func (s *Server) podcasts(w http.ResponseWriter, r *http.Request) {
	out, err := s.PodcastChannels(r.Context(), uid(r), 0, false)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) podcastOne(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	out, err := s.PodcastChannels(r.Context(), uid(r), id, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(out) == 0 {
		s.fail(w, errNotFound)
		return
	}
	writeJSON(w, out[0])
}

func (s *Server) addPodcast(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &b); err != nil {
		httpErr(w, 400, "bad json")
		return
	}
	id, err := s.AddPodcast(r.Context(), uid(r), b.URL)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}

func (s *Server) deletePodcast(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if err := s.DeletePodcast(r.Context(), uid(r), id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) refreshPodcasts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	if id, ok := pathID(r); ok {
		var owner int64
		if s.S.DB.QueryRowContext(ctx, `SELECT user_id FROM podcast_channels WHERE id=?`, id).Scan(&owner); owner != uid(r) {
			s.fail(w, errNotFound)
			return
		}
		if err := s.RefreshPodcast(ctx, id); err != nil {
			httpErr(w, 502, "更新失败："+err.Error())
			return
		}
	} else if r.PathValue("id") == "" {
		s.RefreshPodcasts(ctx, uid(r))
	} else {
		httpErr(w, 400, "bad id")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) newestEpisodes(w http.ResponseWriter, r *http.Request) {
	out, err := s.NewestEpisodes(r.Context(), uid(r), qInt(r, "n", 20))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) episodeStream(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	raw, err := s.EpisodeURL(r.Context(), uid(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Net.Relay(w, r, raw)
}

func (s *Server) podcastCover(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	w.Header().Add("Vary", "Cookie")
	s.ServePodcastCover(w, r, uid(r), id, qInt(r, "s", 300))
}
