package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/auth"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/lyrics"
	"smplayer/internal/stream"
)

func uid(r *http.Request) int64 { return UserFrom(r.Context()).ID }

type homeCache struct {
	at  time.Time
	out map[string]any
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := uid(r)
	if v, ok := s.homes.Load(u); ok && time.Since(v.(homeCache).at) < time.Minute && r.URL.Query().Get("fresh") == "" {
		writeJSON(w, v.(homeCache).out)
		return
	}
	out := map[string]any{}
	if v, err := s.DailyTracks(ctx, u, 12); err == nil {
		out["daily"] = v
	}
	if v, err := s.Lib.AlbumList(ctx, u, "recent", "", 0, 12); err == nil {
		out["recent_albums"] = v
	}
	if v, err := s.Lib.AlbumList(ctx, u, "random", "", 0, 12); err == nil {
		out["random_albums"] = v
	}
	if v, err := s.Lib.AlbumList(ctx, u, "hires", "", 0, 12); err == nil {
		out["hires_albums"] = v
	}
	if v, err := s.Lib.AlbumList(ctx, u, "newest", "", 0, 12); err == nil {
		out["new_albums"] = v
	}
	if v, err := s.Lib.QueryArtists(ctx, u, "WHERE a.present=1 AND a.n_tracks >= 10 AND (a.image_state=1 OR a.cover_album_id IS NOT NULL) ORDER BY a.image_state=1 DESC, random() LIMIT 12"); err == nil {
		out["artists"] = v
	}
	regions := []map[string]any{}
	rows, err := s.S.DB.QueryContext(ctx, `SELECT region, count(*), sum(n_tracks) FROM artists WHERE present=1 GROUP BY region ORDER BY 3 DESC`)
	if err == nil {
		for rows.Next() {
			var name string
			var n, t int
			rows.Scan(&name, &n, &t)
			regions = append(regions, map[string]any{"name": name, "artists": n, "tracks": t})
		}
		rows.Close()
	}
	out["regions"] = regions
	out["counts"] = s.Lib.Counts(ctx)
	s.homes.Store(u, homeCache{at: time.Now(), out: out})
	writeJSON(w, out)
}

func (s *Server) artists(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.Lib.Artists(r.Context(), uid(r), q.Get("initial"), q.Get("region"), q.Get("kind"), q.Get("sort"), qOffset(r), qLimit(r, 200))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) artist(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	ctx, u := r.Context(), uid(r)
	a, err := s.Lib.Artist(ctx, u, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	albums, err := s.Lib.ArtistAlbums(ctx, u, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	top, err := s.Lib.TopTracks(ctx, u, id, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	videos, _ := s.Lib.Videos(ctx, id, 0, 200)
	songs, _ := s.Lib.ArtistSongs(ctx, u, id)
	writeJSON(w, map[string]any{"artist": a, "albums": albums, "top": top, "videos": videos, "n_singles": len(songs)})
}

func (s *Server) artistTracks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	v, err := s.Lib.ArtistTracks(r.Context(), uid(r), id, r.URL.Query().Get("scope"), qOffset(r), qLimit(r, 200))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) albums(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.Lib.AlbumList(r.Context(), uid(r), q.Get("type"), q.Get("region"), qOffset(r), qLimit(r, 60))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) album(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	a, ts, err := s.Lib.Album(r.Context(), uid(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"album": a, "tracks": ts})
}

func (s *Server) track(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	t, err := s.Lib.Track(r.Context(), uid(r), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, t)
}

func (s *Server) tracksBatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) > 2000 {
		httpErr(w, 400, "请求格式错误")
		return
	}
	v, err := s.Lib.TracksByID(r.Context(), uid(r), in.IDs)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	n := min(max(qInt(r, "n", 30), 1), 200)
	na, nb := n, n
	if r.URL.Query().Get("suggest") == "1" {
		na, nb, n = 3, 3, 6
	}
	res, err := s.Lib.Search(r.Context(), uid(r), q, na, nb, n, qOffset(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("split") == "1" {
		singles := res.Tracks[:0:0]
		for _, t := range res.Tracks {
			if t.AlbumID == 0 {
				singles = append(singles, t)
			} else {
				res.AlbumTracks = append(res.AlbumTracks, t)
			}
		}
		res.Tracks = singles
	}
	writeJSON(w, res)
}

func (s *Server) random(w http.ResponseWriter, r *http.Request) {
	v, err := s.Lib.RandomTracks(r.Context(), uid(r), qInt(r, "n", 50), r.URL.Query().Get("region"), qInt64(r, "artist"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

// radio is an endless "随心听" stream: favored artists, the seed artist and
// fresh picks from the listener's favourite regions.
func (s *Server) radio(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), uid(r)
	seedArtist := qInt64(r, "artist")
	if s.Rec != nil {
		// songs people know, by the listener's artists and ones like them
		// (package recommend); the random picks below only before its list
		// of known songs is built
		if ids, err := s.Rec.Radio(ctx, u, seedArtist, qInt64(r, "track"), qInt(r, "n", 10)); err == nil && len(ids) >= 5 {
			if v, err := s.Lib.TracksByID(ctx, u, ids); err == nil {
				writeJSON(w, v)
				return
			}
		}
	}
	if t := qInt64(r, "track"); t > 0 && seedArtist == 0 {
		s.S.DB.QueryRowContext(ctx, `SELECT COALESCE(artist_id,0) FROM tracks WHERE id=?`, t).Scan(&seedArtist)
	}
	var ids []int64
	pick := func(q string, args ...any) {
		rows, err := s.S.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
	}
	recent := `t.id NOT IN (SELECT track_id FROM plays WHERE user_id=? AND played_at > ?)`
	since := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	if seedArtist > 0 {
		pick(`SELECT t.id FROM tracks t WHERE t.present=1 AND t.artist_id=? AND `+recent+` ORDER BY random() LIMIT 4`, seedArtist, u, since)
	}
	pick(`SELECT t.id FROM tracks t WHERE t.present=1 AND `+recent+` AND t.artist_id IN (
		SELECT ref_id FROM favorites WHERE user_id=? AND kind='artist'
		UNION SELECT t2.artist_id FROM plays p JOIN tracks t2 ON t2.id=p.track_id WHERE p.user_id=? GROUP BY t2.artist_id ORDER BY count(*) DESC LIMIT 30)
		ORDER BY random() LIMIT 4`, u, since, u, u)
	pick(`SELECT t.id FROM tracks t JOIN favorites f ON f.user_id=? AND f.kind='track' AND f.ref_id=t.id WHERE t.present=1 AND `+recent+` ORDER BY random() LIMIT 2`, u, u, since)
	need := 10 - len(ids)
	if need > 0 {
		pick(`SELECT t.id FROM tracks t WHERE t.present=1 AND t.artist_id IN (SELECT id FROM artists WHERE region=COALESCE(
			(SELECT a.region FROM plays p JOIN tracks t2 ON t2.id=p.track_id JOIN artists a ON a.id=t2.artist_id WHERE p.user_id=? GROUP BY a.region ORDER BY count(*) DESC LIMIT 1), '华语'))
			ORDER BY random() LIMIT ?`, u, need)
	}
	// shuffle while keeping distinct
	seen := map[int64]bool{}
	var uniq []int64
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	rand.Shuffle(len(uniq), func(i, j int) { uniq[i], uniq[j] = uniq[j], uniq[i] })
	v, err := s.Lib.TracksByID(ctx, u, uniq)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

// DailyTracks is a per-user, per-day stable list: tracks by the listener's
// top artists plus discoveries, ordered by a hash seeded with the date.
func (s *Server) DailyTracks(ctx context.Context, u int64, n int) ([]library.Track, error) {
	if s.Rec != nil {
		// the list of the day from package recommend; the hashed picks below
		// only before its list of known songs is built
		if picks, err := s.Rec.Daily(ctx, u, n); err == nil && len(picks) >= min(n, 10) {
			ids := make([]int64, len(picks))
			why := map[int64]string{}
			for i, p := range picks {
				ids[i] = p.ID
				why[p.ID] = p.Why
			}
			ts, err := s.Lib.TracksByID(ctx, u, ids)
			if err == nil {
				for i := range ts {
					ts[i].Why = why[ts[i].ID]
				}
				return ts, nil
			}
		}
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d|%s", u, time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"))
	seed := int64(h.Sum64() % 1000003)
	since := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	order := fmt.Sprintf("((t.id * %d + %d) %% 1000003)", seed|1, seed)
	var ids []int64
	collect := func(q string, args ...any) {
		rows, err := s.S.DB.QueryContext(ctx, q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
	}
	collect(`SELECT t.id FROM tracks t WHERE t.present=1 AND t.artist_id IN (
		SELECT ref_id FROM favorites WHERE user_id=? AND kind='artist'
		UNION SELECT t2.artist_id FROM plays p JOIN tracks t2 ON t2.id=p.track_id WHERE p.user_id=? GROUP BY t2.artist_id ORDER BY count(*) DESC LIMIT 20)
		AND t.id NOT IN (SELECT track_id FROM plays WHERE user_id=? AND played_at > ?)
		ORDER BY `+order+` LIMIT ?`, u, u, u, since, n*2/3)
	collect(`SELECT t.id FROM tracks t JOIN artists a ON a.id=t.artist_id WHERE t.present=1 AND a.n_tracks >= 20
		AND t.album_id IS NULL ORDER BY `+order+` LIMIT ?`, n-len(ids))
	return s.Lib.TracksByID(ctx, u, ids)
}

func (s *Server) daily(w http.ResponseWriter, r *http.Request) {
	v, err := s.DailyTracks(r.Context(), uid(r), 30)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) videos(w http.ResponseWriter, r *http.Request) {
	v, err := s.Lib.Videos(r.Context(), qInt64(r, "artist"), qOffset(r), qLimit(r, 100))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

// --- media ---

func (s *Server) quality(r *http.Request) string {
	switch q := r.URL.Query().Get("q"); q {
	case stream.QOrig, stream.QLossless, stream.QHigh, stream.QLow:
		return q
	}
	var st struct {
		Quality string `json:"quality"`
	}
	json.Unmarshal([]byte(UserFrom(r.Context()).Settings), &st)
	switch st.Quality {
	case stream.QOrig, stream.QLossless, stream.QHigh, stream.QLow:
		return st.Quality
	}
	return stream.QLossless
}

// downloadTrack sends a track as a file to keep (see DownloadTrack).
func (s *Server) downloadTrack(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	s.DownloadTrack(w, r, id)
}

// DownloadTrack sends a track as a file: the original when it is a whole
// playable file, otherwise (CUE tracks, APE, WMA...) cut / converted on the
// spot with title, artist, album, track number and cover written in.
func (s *Server) DownloadTrack(w http.ResponseWriter, r *http.Request, id int64) {
	ctx := r.Context()
	src, err := s.Lib.Source(ctx, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	var t stream.Tags
	if err := s.S.DB.QueryRowContext(ctx, `SELECT t.title, t.artist, COALESCE(a.title,''), COALESCE(ar.name,''),
		COALESCE(a.year,0), t.disc, t.track_no
		FROM tracks t LEFT JOIN albums a ON a.id=t.album_id LEFT JOIN artists ar ON ar.id=a.artist_id WHERE t.id=?`, id).
		Scan(&t.Title, &t.Artist, &t.Album, &t.AlbumArtist, &t.Year, &t.Disc, &t.Track); err != nil {
		s.fail(w, err)
		return
	}
	// the album cover only: an artist photo is no song cover
	var albumID int64
	s.S.DB.QueryRowContext(ctx, `SELECT COALESCE(album_id,0) FROM tracks WHERE id=?`, id).Scan(&albumID)
	cover := ""
	if albumID > 0 {
		cover, _ = s.coverFile(ctx, "album", albumID, 600)
	}
	s.Stream.Download(w, r, *src, t, cover)
}

func (s *Server) streamTrack(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	src, err := s.Lib.Source(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("prefetch") != "1" {
		s.ProbeOnPlay(r.Context(), id, src)
		s.NotePlaying(uid(r), "网页", id, true)
	}
	s.Stream.Serve(w, r, *src, s.quality(r))
}

// ProbeOnPlay measures a track's duration in the background when it is
// played without one, so the client can fetch it a few seconds later.
func (s *Server) ProbeOnPlay(ctx context.Context, id int64, src *stream.Source) {
	if src.Duration != 0 || s.Probe == nil {
		return
	}
	var fid string
	s.S.DB.QueryRowContext(ctx, `SELECT fid FROM tracks WHERE id=?`, id).Scan(&fid)
	if _, busy := s.probing.LoadOrStore(fid, true); !busy && fid != "" {
		go func() {
			defer s.probing.Delete(fid)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := s.Probe(ctx, fid); err != nil {
				s.Log.Warn("probe on play", "fid", fid, "err", err)
			}
		}()
	}
}

func (s *Server) streamVideo(w http.ResponseWriter, r *http.Request) {
	src, err := s.Lib.VideoSource(r.Context(), r.PathValue("fid"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Stream.Serve(w, r, *src, stream.QOrig)
}

func (s *Server) serveArt(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, p)
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	s.ServeCover(w, r, r.PathValue("kind"), id, qInt(r, "s", 300))
}

// ServeCover writes the best cover for an album, artist or track.
func (s *Server) ServeCover(w http.ResponseWriter, r *http.Request, kind string, id int64, size int) {
	if p, ok := s.coverFile(r.Context(), kind, id, size); ok {
		s.serveArt(w, r, p)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	httpErr(w, 404, "no cover")
}

// coverFile returns the cached image of the best cover for an album, artist
// or track: album art, then the file's embedded picture, then the artist's
// newest album.
func (s *Server) coverFile(ctx context.Context, kind string, id int64, size int) (string, bool) {
	var albumID, artistID int64
	var fid, ext, fpath string
	var hasPic bool
	switch kind {
	case "album":
		albumID = id
	case "artist":
		if p, ok := s.Art.Cached(jobs.ArtistKey(id), size); ok {
			return p, true
		}
		s.S.DB.QueryRowContext(ctx, `SELECT COALESCE(cover_album_id,0) FROM artists WHERE id=?`, id).Scan(&albumID)
	case "video":
		if p, ok := s.Art.Cached(jobs.VideoKey(strconv.FormatInt(id, 10)), size); ok {
			return p, true
		}
		return "", false
	case "track":
		s.S.DB.QueryRowContext(ctx, `SELECT COALESCE(t.album_id,0), COALESCE(t.artist_id,0), f.fid, f.ext, f.path, f.has_pic
			FROM tracks t JOIN files f ON f.fid=t.fid WHERE t.id=?`, id).Scan(&albumID, &artistID, &fid, &ext, &fpath, &hasPic)
	default:
		return "", false
	}
	tryAlbum := func(aid int64) (string, bool) {
		if aid == 0 {
			return "", false
		}
		var cfid, cpath string
		if s.S.DB.QueryRowContext(ctx, `SELECT f.fid, f.path FROM albums a JOIN files f ON f.fid=a.cover_fid WHERE a.id=? AND a.cover_bad=0`, aid).Scan(&cfid, &cpath) != nil {
			// no picture file: a cover found online or in the audio
			if p, ok := s.Art.Cached(jobs.AlbumKey(aid), size); ok {
				return p, true
			}
			return "", false
		}
		p, err := s.Art.Get(ctx, cfid, size, cpath, nil, false)
		if err != nil {
			return "", false
		}
		return p, true
	}
	if p, ok := tryAlbum(albumID); ok {
		return p, true
	}
	if kind == "track" {
		if hasPic && fid != "" {
			if p, err := s.Art.Get(ctx, "e"+fid, size, fpath, s.embeddedLoader(fpath), false); err == nil {
				return p, true
			}
		}
		if artistID > 0 {
			if p, ok := s.Art.Cached(jobs.ArtistKey(artistID), size); ok {
				return p, true
			}
		}
		var aAlbum int64
		if artistID > 0 && s.S.DB.QueryRowContext(ctx, `SELECT COALESCE(cover_album_id,0) FROM artists WHERE id=?`, artistID).Scan(&aAlbum) == nil {
			if p, ok := tryAlbum(aAlbum); ok {
				return p, true
			}
		}
	}
	return "", false
}

// embeddedLoader extracts an attached picture with ffmpeg (reads the file head).
func (s *Server) embeddedLoader(rel string) func(context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		if s.Src == nil {
			return nil, art.ErrNoArt
		}
		u, err := s.Src.Input(rel)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, s.Stream.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
			"-i", u, "-map", "0:v:0", "-c:v", "copy", "-frames:v", "1", "-f", "image2pipe", "pipe:1").Output()
		var ee *exec.ExitError
		if errors.As(err, &ee) && strings.Contains(string(ee.Stderr), "matches no streams") {
			return nil, art.ErrNoArt // the file has no embedded picture: remember that
		}
		if err != nil {
			return nil, err
		}
		return out, nil
	}
}

// --- lyrics ---

func (s *Server) lyrics(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	src, lrc, err := s.LyricsFor(r.Context(), UserFrom(r.Context()), id, r.URL.Query().Get("refresh") == "1")
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"source": src, "lrc": lrc, "synced": lyrics.IsSynced(lrc)})
}

// LyricsFor returns the lyrics the background job stored for everyone, or
// looks them up now (jobs.LyricsJob.Lookup). "none" results are retried
// after a week. Cantonese lyrics get a Jyutping line under each line.
func (s *Server) LyricsFor(ctx context.Context, u *auth.User, id int64, refresh bool) (string, string, error) {
	src, lrc, err := s.lookupLyrics(ctx, u, id, refresh)
	return src, lyrics.AddJyutping(lyrics.Simplified(lrc)), err
}

func (s *Server) lookupLyrics(ctx context.Context, u *auth.User, id int64, refresh bool) (string, string, error) {
	online := s.OnlineMetadata && onlineLyricsAllowed(u)
	var src, lrc, fetched, note string
	var ver int
	err := s.S.DB.QueryRowContext(ctx, `SELECT source, lrc, fetched_at, ver, note FROM lyrics_cache WHERE track_id=?`, id).Scan(&src, &lrc, &fetched, &ver, &note)
	if err == nil && note == jobs.NoteRemoved {
		return "none", "", nil
	}
	if err == nil && !refresh && ver >= jobs.LyricsVer && (online || src == "file" || src == "tag" || src == "none") {
		t, _ := time.Parse(time.RFC3339, fetched)
		if src != "none" || time.Since(t) < 7*24*time.Hour {
			return src, lrc, nil
		}
	}
	quick := func(ctx context.Context, rel string) ([]byte, error) {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		raw, err := fetchQuick(cctx, s, rel)
		if err != nil {
			return nil, nil // go on with the tag and online
		}
		return raw, nil
	}
	l, err := s.Lyr.Lookup(ctx, id, online, quick)
	if err != nil {
		return "", "", err
	}
	if online || l.Grade == lyrics.Synced {
		// without online lookup a miss says nothing for other listeners
		s.Lyr.Save(context.WithoutCancel(ctx), id, l)
	}
	return l.Source, l.LRC, nil
}

func onlineLyricsAllowed(u *auth.User) bool {
	var st struct {
		OnlineLyrics *bool `json:"online_lyrics"`
	}
	json.Unmarshal([]byte(u.Settings), &st)
	return st.OnlineLyrics == nil || *st.OnlineLyrics
}

// fetchQuick reads a small file for an interactive request (unpaced).
func fetchQuick(ctx context.Context, s *Server, rel string) ([]byte, error) {
	if s.Src == nil {
		return nil, os.ErrNotExist
	}
	return s.Src.Read(ctx, rel, 1<<20, false)
}

var (
	_ = errors.New
	_ = os.Stat
	_ = art.Snap
)
