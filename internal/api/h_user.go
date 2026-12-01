package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"smplayer/internal/library"
	"smplayer/internal/store"
)

// --- favorites ---

func validKind(k string) bool { return k == "track" || k == "album" || k == "artist" }

func (s *Server) favorites(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !validKind(kind) {
		httpErr(w, 404, "not found")
		return
	}
	ctx, u := r.Context(), uid(r)
	off, lim := qOffset(r), qLimit(r, 500)
	var v any
	var err error
	switch kind {
	case "track":
		v, err = s.Lib.QueryTracks(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='track' AND fv2.ref_id=t.id
			WHERE t.present=1 ORDER BY fv2.created_at DESC LIMIT ? OFFSET ?`, u, lim, off)
	case "album":
		v, err = s.Lib.AlbumList(ctx, u, "starred", "", off, lim)
	case "artist":
		v, err = s.Lib.QueryArtists(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='artist' AND fv2.ref_id=a.id
			ORDER BY fv2.created_at DESC LIMIT ? OFFSET ?`, u, lim, off)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) addFavorite(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	id, ok := pathID(r)
	if !validKind(kind) || !ok {
		httpErr(w, 400, "bad request")
		return
	}
	if _, err := s.S.DB.ExecContext(r.Context(), `INSERT OR IGNORE INTO favorites(user_id, kind, ref_id, created_at) VALUES(?,?,?,?)`,
		uid(r), kind, id, store.Now()); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"starred": true})
}

func (s *Server) delFavorite(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	id, ok := pathID(r)
	if !validKind(kind) || !ok {
		httpErr(w, 400, "bad request")
		return
	}
	if _, err := s.S.DB.ExecContext(r.Context(), `DELETE FROM favorites WHERE user_id=? AND kind=? AND ref_id=?`, uid(r), kind, id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"starred": false})
}

// --- playlists ---

type Playlist struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Comment    string `json:"comment"`
	Public     bool   `json:"public"`
	Owner      string `json:"owner"`
	OwnerID    int64  `json:"owner_id"`
	NTracks    int    `json:"n_tracks"`
	DurationMs int64  `json:"duration_ms"`
	CoverTrack int64  `json:"cover_track,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// PlaylistsFor lists a user's own playlists plus other users' public ones.
func PlaylistsFor(ctx context.Context, db *sql.DB, u int64, where string, args ...any) ([]Playlist, error) {
	q := `SELECT p.id, p.name, p.comment, p.public, us.username, p.user_id,
		(SELECT count(*) FROM playlist_tracks pt JOIN tracks t ON t.id=pt.track_id WHERE pt.playlist_id=p.id),
		COALESCE((SELECT sum(t.duration_ms) FROM playlist_tracks pt JOIN tracks t ON t.id=pt.track_id WHERE pt.playlist_id=p.id),0),
		COALESCE((SELECT pt.track_id FROM playlist_tracks pt WHERE pt.playlist_id=p.id ORDER BY pt.pos LIMIT 1),0),
		p.created_at, p.updated_at
		FROM playlists p JOIN users us ON us.id=p.user_id WHERE (p.user_id=? OR p.public=1) ` + where + ` ORDER BY p.user_id<>?, p.updated_at DESC`
	rows, err := db.QueryContext(ctx, q, append(append([]any{u}, args...), u)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Playlist{}
	for rows.Next() {
		var p Playlist
		if err := rows.Scan(&p.ID, &p.Name, &p.Comment, &p.Public, &p.Owner, &p.OwnerID, &p.NTracks, &p.DurationMs, &p.CoverTrack, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func PlaylistTrackIDs(ctx context.Context, db *sql.DB, id int64) ([]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT track_id FROM playlist_tracks WHERE playlist_id=? ORDER BY pos`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var t int64
		rows.Scan(&t)
		ids = append(ids, t)
	}
	return ids, rows.Err()
}

func (s *Server) playlists(w http.ResponseWriter, r *http.Request) {
	v, err := PlaylistsFor(r.Context(), s.S.DB, uid(r), "")
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) ownPlaylist(r *http.Request) (int64, bool) {
	id, ok := pathID(r)
	if !ok {
		return 0, false
	}
	var owner int64
	if s.S.DB.QueryRowContext(r.Context(), `SELECT user_id FROM playlists WHERE id=?`, id).Scan(&owner) != nil || owner != uid(r) {
		return 0, false
	}
	return id, true
}

func (s *Server) createPlaylist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string  `json:"name"`
		Comment  string  `json:"comment"`
		TrackIDs []int64 `json:"track_ids"`
	}
	if readJSON(r, &in) != nil || strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 100 {
		httpErr(w, 400, "歌单名称不能为空")
		return
	}
	if len(in.TrackIDs) > 10000 {
		httpErr(w, 400, "一次最多添加 10000 首")
		return
	}
	now := store.Now()
	tx, err := s.S.DB.BeginTx(r.Context(), nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), `INSERT INTO playlists(user_id, name, comment, created_at, updated_at) VALUES(?,?,?,?,?)`,
		uid(r), strings.TrimSpace(in.Name), in.Comment, now, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if len(in.TrackIDs) > 0 {
		if err := writeTracks(r.Context(), tx, id, in.TrackIDs, true); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	ps, _ := PlaylistsFor(r.Context(), s.S.DB, uid(r), "AND p.id=?", id)
	if len(ps) == 1 {
		writeJSON(w, ps[0])
		return
	}
	writeJSON(w, map[string]int64{"id": id})
}

func (s *Server) playlist(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	ps, err := PlaylistsFor(r.Context(), s.S.DB, uid(r), "AND p.id=?", id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(ps) == 0 {
		httpErr(w, 404, "歌单不存在")
		return
	}
	ts, err := s.Lib.QueryTracks(r.Context(), uid(r), `JOIN playlist_tracks pt ON pt.track_id=t.id JOIN playlists p ON p.id=pt.playlist_id
		WHERE t.present=1 AND p.id=? AND (p.user_id=? OR p.public=1) ORDER BY pt.pos`, id, uid(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"playlist": ps[0], "tracks": ts})
}

func (s *Server) updatePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ownPlaylist(r)
	if !ok {
		httpErr(w, 404, "歌单不存在")
		return
	}
	var in struct {
		Name    *string `json:"name"`
		Comment *string `json:"comment"`
		Public  *bool   `json:"public"`
	}
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || len([]rune(*in.Name)) > 100 {
			httpErr(w, 400, "歌单名称需要 1 到 100 个字")
			return
		}
	}
	if _, err := s.S.DB.ExecContext(r.Context(), `UPDATE playlists SET name=COALESCE(?, name), comment=COALESCE(?, comment),
		public=COALESCE(?, public), updated_at=? WHERE id=? AND user_id=?`, in.Name, in.Comment, in.Public, store.Now(), id, uid(r)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) deletePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ownPlaylist(r)
	if !ok {
		httpErr(w, 404, "歌单不存在")
		return
	}
	if _, err := s.S.DB.ExecContext(r.Context(), `DELETE FROM playlists WHERE id=? AND user_id=?`, id, uid(r)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// SetPlaylistTracks replaces (or appends to) a playlist's track list.
func SetPlaylistTracks(ctx context.Context, db *sql.DB, id int64, ids []int64, appendMode bool) error {
	return setPlaylistTracks(ctx, db, id, ids, appendMode, 0)
}

func setPlaylistTracks(ctx context.Context, db *sql.DB, id int64, ids []int64, appendMode bool, owner int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if owner != 0 {
		var found int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM playlists WHERE id=? AND user_id=?`, id, owner).Scan(&found); err != nil {
			return err
		}
	}
	if err := writeTracks(ctx, tx, id, ids, appendMode); err != nil {
		return err
	}
	return tx.Commit()
}

func writeTracks(ctx context.Context, tx *sql.Tx, id int64, ids []int64, appendMode bool) error {
	start := 0
	if appendMode {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(pos)+1,0) FROM playlist_tracks WHERE playlist_id=?`, id).Scan(&start); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `DELETE FROM playlist_tracks WHERE playlist_id=?`, id); err != nil {
		return err
	}
	now := store.Now()
	pos := start
	for _, t := range ids {
		// only tracks that exist (radio stations / podcast episodes use negative ids in the web player)
		res, err := tx.ExecContext(ctx, `INSERT INTO playlist_tracks(playlist_id, pos, track_id, added_at)
			SELECT ?,?,?,? WHERE ? > 0 AND EXISTS (SELECT 1 FROM tracks WHERE id=?)`, id, pos, t, now, t, t)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			pos++
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE playlists SET updated_at=? WHERE id=?`, now, id); err != nil {
		return err
	}
	return nil
}

func (s *Server) addPlaylistTracks(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ownPlaylist(r)
	if !ok {
		httpErr(w, 404, "歌单不存在")
		return
	}
	var in struct {
		TrackIDs []int64 `json:"track_ids"`
	}
	if readJSON(r, &in) != nil || len(in.TrackIDs) == 0 || len(in.TrackIDs) > 5000 {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if err := setPlaylistTracks(r.Context(), s.S.DB, id, in.TrackIDs, true, uid(r)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) setPlaylistTracks(w http.ResponseWriter, r *http.Request) {
	id, ok := s.ownPlaylist(r)
	if !ok {
		httpErr(w, 404, "歌单不存在")
		return
	}
	var in struct {
		TrackIDs []int64 `json:"track_ids"`
	}
	if readJSON(r, &in) != nil || len(in.TrackIDs) > 10000 {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if err := setPlaylistTracks(r.Context(), s.S.DB, id, in.TrackIDs, false, uid(r)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// --- plays / history / stats ---

func (s *Server) recordPlay(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TrackID  int64 `json:"track_id"`
		MsPlayed int64 `json:"ms_played"`
	}
	if readJSON(r, &in) != nil || in.TrackID <= 0 {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if err := RecordPlay(r.Context(), s.S.DB, uid(r), in.TrackID, in.MsPlayed, "web"); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// RecordPlay stores one listen (shared with Subsonic scrobble).
func RecordPlay(ctx context.Context, db *sql.DB, u, track, ms int64, client string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO plays(user_id, track_id, played_at, ms_played, client) VALUES(?,?,?,?,?)`,
		u, track, store.Now(), ms, client)
	return err
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), uid(r)
	lim, off := qLimit(r, 200), qOffset(r)
	rows, err := s.S.DB.QueryContext(ctx, `SELECT track_id, max(played_at) m FROM plays WHERE user_id=? GROUP BY track_id ORDER BY m DESC LIMIT ? OFFSET ?`, u, lim, off)
	if err != nil {
		s.fail(w, err)
		return
	}
	var ids []int64
	when := map[int64]string{}
	for rows.Next() {
		var id int64
		var m string
		rows.Scan(&id, &m)
		ids = append(ids, id)
		when[id] = m
	}
	rows.Close()
	ts, err := s.Lib.TracksByID(ctx, u, ids)
	if err != nil {
		s.fail(w, err)
		return
	}
	type item struct {
		library.Track
		PlayedAt string `json:"played_at"`
	}
	out := make([]item, 0, len(ts))
	for _, t := range ts {
		out = append(out, item{t, when[t.ID]})
	}
	writeJSON(w, out)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	from, to := StatsRange(qInt(r, "year", 0), qInt(r, "days", 365))
	writeJSON(w, s.PlayStats(r.Context(), uid(r), from, to))
}

// StatsRange turns ?year= (a calendar year in China time) or ?days= into a
// [from, to) range of RFC3339 UTC timestamps.
func StatsRange(year, days int) (string, string) {
	if year > 1900 {
		cn := time.FixedZone("CST", 8*3600)
		return time.Date(year, 1, 1, 0, 0, 0, 0, cn).UTC().Format(time.RFC3339), time.Date(year+1, 1, 1, 0, 0, 0, 0, cn).UTC().Format(time.RFC3339)
	}
	if days <= 0 {
		days = 365
	}
	return time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339), "9999"
}

type TrackCount struct {
	library.Track
	Count int `json:"count"`
}

type NameCount struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Artist string `json:"artist,omitempty"`
	Count  int    `json:"count"`
}

type Stats struct {
	Plays      int64          `json:"plays"`
	MsPlayed   int64          `json:"ms_played"`
	Tracks     int64          `json:"tracks"`
	Artists    int64          `json:"artists"`
	TopTracks  []TrackCount   `json:"top_tracks"`
	TopArtists []NameCount    `json:"top_artists"`
	TopAlbums  []NameCount    `json:"top_albums"`
	Hours      []int          `json:"hours"`  // 0–23, China time
	Months     []int          `json:"months"` // Jan–Dec
	BusiestDay string         `json:"busiest_day,omitempty"`
	BusiestN   int            `json:"busiest_day_plays,omitempty"`
	First      *library.Track `json:"first_track,omitempty"`
	FirstAt    string         `json:"first_at,omitempty"`
}

// PlayStats summarizes a user's plays in [from, to).
func (s *Server) PlayStats(ctx context.Context, u int64, from, to string) Stats {
	db := s.S.DB
	st := Stats{TopTracks: []TrackCount{}, TopArtists: []NameCount{}, TopAlbums: []NameCount{}, Hours: make([]int, 24), Months: make([]int, 12)}
	const in = ` p.user_id=? AND p.played_at>=? AND p.played_at<? `
	db.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(ms_played),0), count(DISTINCT p.track_id), count(DISTINCT t.artist_id)
		FROM plays p JOIN tracks t ON t.id=p.track_id WHERE`+in, u, from, to).Scan(&st.Plays, &st.MsPlayed, &st.Tracks, &st.Artists)
	if st.Plays == 0 {
		return st
	}
	each := func(q string, fn func(*sql.Rows)) {
		rows, err := db.QueryContext(ctx, q, u, from, to)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			fn(rows)
		}
	}
	var ids []int64
	cnt := map[int64]int{}
	each(`SELECT track_id, count(*) c FROM plays p WHERE`+in+`GROUP BY track_id ORDER BY c DESC, max(played_at) DESC LIMIT 20`, func(r *sql.Rows) {
		var id int64
		var c int
		r.Scan(&id, &c)
		ids = append(ids, id)
		cnt[id] = c
	})
	ts, _ := s.Lib.TracksByID(ctx, u, ids)
	for _, t := range ts {
		st.TopTracks = append(st.TopTracks, TrackCount{t, cnt[t.ID]})
	}
	each(`SELECT a.id, a.name, count(*) c FROM plays p JOIN tracks t ON t.id=p.track_id JOIN artists a ON a.id=t.artist_id
		WHERE`+in+`GROUP BY a.id ORDER BY c DESC LIMIT 10`, func(r *sql.Rows) {
		var a NameCount
		r.Scan(&a.ID, &a.Name, &a.Count)
		st.TopArtists = append(st.TopArtists, a)
	})
	each(`SELECT al.id, al.title, COALESCE(ar.name,''), count(*) c FROM plays p JOIN tracks t ON t.id=p.track_id JOIN albums al ON al.id=t.album_id
		LEFT JOIN artists ar ON ar.id=al.artist_id WHERE`+in+`GROUP BY al.id ORDER BY c DESC LIMIT 10`, func(r *sql.Rows) {
		var a NameCount
		r.Scan(&a.ID, &a.Name, &a.Artist, &a.Count)
		st.TopAlbums = append(st.TopAlbums, a)
	})
	each(`SELECT CAST(strftime('%H', played_at, '+8 hours') AS INTEGER), count(*) FROM plays p WHERE`+in+`GROUP BY 1`, func(r *sql.Rows) {
		var h, c int
		r.Scan(&h, &c)
		if h >= 0 && h < 24 {
			st.Hours[h] = c
		}
	})
	each(`SELECT CAST(strftime('%m', played_at, '+8 hours') AS INTEGER), count(*) FROM plays p WHERE`+in+`GROUP BY 1`, func(r *sql.Rows) {
		var m, c int
		r.Scan(&m, &c)
		if m >= 1 && m <= 12 {
			st.Months[m-1] = c
		}
	})
	each(`SELECT date(played_at, '+8 hours') d, count(*) c FROM plays p WHERE`+in+`GROUP BY d ORDER BY c DESC LIMIT 1`, func(r *sql.Rows) {
		r.Scan(&st.BusiestDay, &st.BusiestN)
	})
	var first int64
	each(`SELECT track_id, played_at FROM plays p WHERE`+in+`ORDER BY played_at LIMIT 1`, func(r *sql.Rows) {
		r.Scan(&first, &st.FirstAt)
	})
	if ft, _ := s.Lib.TracksByID(ctx, u, []int64{first}); len(ft) == 1 {
		st.First = &ft[0]
	}
	return st
}

// --- player state (cross-device resume) ---

func (s *Server) getPlayer(w http.ResponseWriter, r *http.Request) {
	var st, at string
	err := s.S.DB.QueryRowContext(r.Context(), `SELECT state, updated_at FROM player_state WHERE user_id=?`, uid(r)).Scan(&st, &at)
	if err == sql.ErrNoRows {
		writeJSON(w, map[string]any{"state": nil})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"updated_at": at, "state": json.RawMessage(st)})
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *Server) putPlayer(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&raw); err != nil || !json.Valid(raw) {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if _, err := s.S.DB.ExecContext(r.Context(), `INSERT INTO player_state(user_id, state, updated_at) VALUES(?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET state=excluded.state, updated_at=excluded.updated_at`, uid(r), string(raw), store.Now()); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
