// Package library is the read model shared by the web API and the Subsonic
// API: artists, albums, tracks, search and per-user stars.
package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"smplayer/internal/catalog"
	"smplayer/internal/store"
	"smplayer/internal/stream"
)

type Lib struct {
	S *store.Store

	idxMu sync.Mutex
	idx   []shortRow
	idxAt time.Time

	cntMu   sync.Mutex
	cnt     map[string]int64
	cntAt   time.Time
	cntBusy bool
}

type Artist struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Initial      string `json:"initial"`
	Region       string `json:"region"`
	Kind         string `json:"kind,omitempty"` // 男 / 女 / 组合
	NAlbums      int    `json:"n_albums"`
	NTracks      int    `json:"n_tracks"`
	NVideos      int    `json:"n_videos"`
	CoverAlbumID int64  `json:"cover_album_id,omitempty"`
	HasImage     bool   `json:"has_image"`
	ImageV       string `json:"image_v,omitempty"` // changes when the photo changes (cache busting)
	Starred      bool   `json:"starred"`
}

type Album struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	ArtistID   int64  `json:"artist_id,omitempty"`
	Artist     string `json:"artist"`
	Year       int    `json:"year,omitempty"`
	Edition    string `json:"edition,omitempty"`
	Format     string `json:"format,omitempty"`
	Kind       string `json:"kind"`
	NTracks    int    `json:"n_tracks"`
	DurationMs int64  `json:"duration_ms"`
	Lossless   bool   `json:"lossless"`
	Hires      bool   `json:"hires"`
	HasCover   bool   `json:"has_cover"`
	AddedAt    string `json:"added_at"`
	Starred    bool   `json:"starred"`
}

type Track struct {
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	Artist     string   `json:"artist"`
	Artists    []string `json:"artists"`
	ArtistID   int64    `json:"artist_id,omitempty"`
	AlbumID    int64    `json:"album_id,omitempty"`
	Album      string   `json:"album,omitempty"`
	Year       int      `json:"year,omitempty"`
	Disc       int      `json:"disc,omitempty"`
	TrackNo    int      `json:"track_no,omitempty"`
	DurationMs int64    `json:"duration_ms"`
	Ext        string   `json:"ext"`
	Size       int64    `json:"size"`
	Lossless   bool     `json:"lossless"`
	Cue        bool     `json:"cue,omitempty"`
	Role       string   `json:"role"`
	Starred    bool     `json:"starred"`
	SampleRate int      `json:"sample_rate,omitempty"`
	Bits       int      `json:"bits,omitempty"`
	CreatedAt  string   `json:"created_at"`
	// ReplayGain 2.0 (-18 LUFS) once measured, see jobs.LoudnessJob
	GainDb *float64 `json:"gain_db,omitempty"`
	Peak   *float64 `json:"peak,omitempty"`
	// tempo once measured with a steady beat, see jobs.LoudnessJob
	BPM *float64 `json:"bpm,omitempty"`
	// in the daily list: why this song ("常听 张学友", "好久没听")
	Why string `json:"why,omitempty"`
}

type Video struct {
	FID      string `json:"fid"`
	Title    string `json:"title"`
	ArtistID int64  `json:"artist_id,omitempty"`
	Artist   string `json:"artist"`
	Ext      string `json:"ext"`
	Size     int64  `json:"size"`
}

// --- tracks ---

const trackCols = `t.id, t.title, t.artist, t.artists, COALESCE(t.artist_id,0), COALESCE(t.album_id,0), COALESCE(al.title,''),
	COALESCE(al.year,0), t.disc, t.track_no, t.duration_ms, f.ext, f.size, t.cue_index IS NOT NULL, t.role,
	COALESCE(f.sample_rate,0), COALESCE(f.bits,0), t.added_at, t.gain_db, t.peak,
	CASE WHEN t.bpm_state=1 THEN t.bpm END`

const trackFrom = ` FROM tracks t JOIN files f ON f.fid=t.fid LEFT JOIN albums al ON al.id=t.album_id `

func starredExpr(uid int64, kind, col string) string {
	return fmt.Sprintf(`EXISTS(SELECT 1 FROM favorites fv WHERE fv.user_id=%d AND fv.kind='%s' AND fv.ref_id=%s)`, uid, kind, col)
}

func (l *Lib) scanTracks(rows *sql.Rows) ([]Track, error) {
	defer rows.Close()
	out := []Track{}
	for rows.Next() {
		var t Track
		var artists string
		if err := rows.Scan(&t.ID, &t.Title, &t.Artist, &artists, &t.ArtistID, &t.AlbumID, &t.Album, &t.Year, &t.Disc, &t.TrackNo,
			&t.DurationMs, &t.Ext, &t.Size, &t.Cue, &t.Role, &t.SampleRate, &t.Bits, &t.CreatedAt, &t.GainDb, &t.Peak, &t.BPM, &t.Starred); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(artists), &t.Artists)
		if t.Artists == nil {
			t.Artists = []string{}
		}
		t.Lossless = catalog.IsLossless(t.Ext)
		if t.Cue {
			t.Size = 0
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// QueryTracks runs a track query; where/order/limit are appended verbatim.
func (l *Lib) QueryTracks(ctx context.Context, uid int64, tail string, args ...any) ([]Track, error) {
	q := "SELECT " + trackCols + ", " + starredExpr(uid, "track", "t.id") + trackFrom + tail
	rows, err := l.S.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return l.scanTracks(rows)
}

func (l *Lib) Track(ctx context.Context, uid, id int64) (*Track, error) {
	ts, err := l.QueryTracks(ctx, uid, "WHERE t.id=? AND t.present=1", id)
	if err != nil {
		return nil, err
	}
	if len(ts) == 0 {
		return nil, sql.ErrNoRows
	}
	return &ts[0], nil
}

// TracksByID returns tracks in the given order, skipping missing ones.
func (l *Lib) TracksByID(ctx context.Context, uid int64, ids []int64) ([]Track, error) {
	if len(ids) == 0 {
		return []Track{}, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	ts, err := l.QueryTracks(ctx, uid, "WHERE t.present=1 AND t.id IN ("+ph+")", args...)
	if err != nil {
		return nil, err
	}
	byID := map[int64]Track{}
	for _, t := range ts {
		byID[t.ID] = t
	}
	out := make([]Track, 0, len(ids))
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

// Source resolves the stream source of a track.
func (l *Lib) Source(ctx context.Context, id int64) (*stream.Source, error) {
	var s stream.Source
	err := l.S.DB.QueryRowContext(ctx, `SELECT t.key, f.path, f.ext, t.start_ms, t.end_ms, t.duration_ms
		FROM tracks t JOIN files f ON f.fid=t.fid WHERE t.id=? AND t.present=1`, id).
		Scan(&s.Key, &s.Path, &s.Ext, &s.StartMs, &s.EndMs, &s.Duration)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// VideoSource resolves an MV by file id.
func (l *Lib) VideoSource(ctx context.Context, fid string) (*stream.Source, error) {
	s := stream.Source{Video: true}
	err := l.S.DB.QueryRowContext(ctx, `SELECT fid, path, ext FROM files WHERE fid=? AND kind='video' AND present=1`, fid).
		Scan(&s.Key, &s.Path, &s.Ext)
	if err != nil {
		return nil, err
	}
	s.Key = "v:" + s.Key
	return &s, nil
}

// --- albums ---

const albumCols = `a.id, a.title, COALESCE(a.artist_id,0), COALESCE(ar.name, '群星'), COALESCE(a.year,0), a.edition, a.format,
	a.kind, a.n_tracks, a.duration_ms, a.lossless, a.hires, (a.cover_fid IS NOT NULL OR a.cover_state=1), a.added_at`

const albumFrom = ` FROM albums a LEFT JOIN artists ar ON ar.id=a.artist_id `

func (l *Lib) QueryAlbums(ctx context.Context, uid int64, tail string, args ...any) ([]Album, error) {
	q := "SELECT " + albumCols + ", " + starredExpr(uid, "album", "a.id") + albumFrom + tail
	rows, err := l.S.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Album{}
	for rows.Next() {
		var a Album
		if err := rows.Scan(&a.ID, &a.Title, &a.ArtistID, &a.Artist, &a.Year, &a.Edition, &a.Format, &a.Kind, &a.NTracks,
			&a.DurationMs, &a.Lossless, &a.Hires, &a.HasCover, &a.AddedAt, &a.Starred); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (l *Lib) Album(ctx context.Context, uid, id int64) (*Album, []Track, error) {
	as, err := l.QueryAlbums(ctx, uid, "WHERE a.id=? AND a.present=1", id)
	if err != nil {
		return nil, nil, err
	}
	if len(as) == 0 {
		return nil, nil, sql.ErrNoRows
	}
	ts, err := l.QueryTracks(ctx, uid, "WHERE t.album_id=? AND t.present=1 ORDER BY t.disc, CASE WHEN t.track_no=0 THEN 9999 ELSE t.track_no END, f.name, t.cue_index", id)
	return &as[0], ts, err
}

// AlbumList implements the common list types (newest, random, year, title,
// starred, frequent, recent) shared with Subsonic getAlbumList2.
func (l *Lib) AlbumList(ctx context.Context, uid int64, typ, region string, offset, limit int) ([]Album, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	where := "WHERE a.present=1"
	args := []any{}
	if region != "" {
		where += " AND ar.region=?"
		args = append(args, region)
	}
	var order string
	switch typ {
	case "random":
		order = "ORDER BY random()"
	case "year", "byYear":
		order = "ORDER BY COALESCE(a.year,0) DESC, a.id DESC"
	case "title", "alphabeticalByName":
		order = "ORDER BY a.title"
	case "artist", "alphabeticalByArtist":
		order = "ORDER BY ar.sort, a.year"
	case "starred":
		where += " AND " + starredExpr(uid, "album", "a.id")
		order = "ORDER BY (SELECT created_at FROM favorites fv WHERE fv.user_id=" + fmt.Sprint(uid) + " AND fv.kind='album' AND fv.ref_id=a.id) DESC"
	case "frequent":
		where += " AND a.id IN (SELECT t.album_id FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=" + fmt.Sprint(uid) + ")"
		order = "ORDER BY (SELECT count(*) FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=" + fmt.Sprint(uid) + " AND t.album_id=a.id) DESC"
	case "recent":
		where += " AND a.id IN (SELECT t.album_id FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=" + fmt.Sprint(uid) + ")"
		order = "ORDER BY (SELECT max(played_at) FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=" + fmt.Sprint(uid) + " AND t.album_id=a.id) DESC"
	case "highest":
		where += " AND a.id IN (SELECT ref_id FROM ratings WHERE user_id=" + fmt.Sprint(uid) + " AND kind='album')"
		order = "ORDER BY (SELECT rating FROM ratings rt WHERE rt.user_id=" + fmt.Sprint(uid) + " AND rt.kind='album' AND rt.ref_id=a.id) DESC, a.id DESC"
	case "hires":
		where += " AND a.hires=1"
		order = "ORDER BY COALESCE(a.year,0) DESC"
	default: // newest
		order = "ORDER BY a.added_at DESC, a.id DESC"
	}
	args = append(args, limit, offset)
	return l.QueryAlbums(ctx, uid, where+" "+order+" LIMIT ? OFFSET ?", args...)
}

// --- artists ---

func (l *Lib) QueryArtists(ctx context.Context, uid int64, tail string, args ...any) ([]Artist, error) {
	q := `SELECT a.id, a.name, a.initial, a.region, a.kind, a.n_albums, a.n_tracks, a.n_videos, COALESCE(a.cover_album_id,0), a.image_state=1, COALESCE(a.image_at,''), ` +
		starredExpr(uid, "artist", "a.id") + ` FROM artists a ` + tail
	rows, err := l.S.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Artist{}
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name, &a.Initial, &a.Region, &a.Kind, &a.NAlbums, &a.NTracks, &a.NVideos, &a.CoverAlbumID, &a.HasImage, &a.ImageV, &a.Starred); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (l *Lib) Artists(ctx context.Context, uid int64, initial, region, kind, sort string, offset, limit int) ([]Artist, error) {
	if limit <= 0 || limit > 5000 {
		limit = 100
	}
	where := "WHERE a.present=1"
	args := []any{}
	if initial != "" {
		where += " AND a.initial=?"
		args = append(args, initial)
	}
	if region != "" {
		where += " AND a.region=?"
		args = append(args, region)
	}
	if kind != "" {
		where += " AND a.kind=?"
		args = append(args, kind)
	}
	order := "ORDER BY a.initial='#', a.initial, a.sort" // "#" last, like NetEase
	if sort == "popular" {
		order = "ORDER BY a.n_tracks DESC"
	}
	args = append(args, limit, offset)
	return l.QueryArtists(ctx, uid, where+" "+order+" LIMIT ? OFFSET ?", args...)
}

func (l *Lib) Artist(ctx context.Context, uid, id int64) (*Artist, error) {
	as, err := l.QueryArtists(ctx, uid, "WHERE a.id=?", id)
	if err != nil {
		return nil, err
	}
	if len(as) == 0 {
		return nil, sql.ErrNoRows
	}
	return &as[0], nil
}

func (l *Lib) ArtistAlbums(ctx context.Context, uid, id int64) ([]Album, error) {
	return l.QueryAlbums(ctx, uid, "WHERE a.artist_id=? AND a.present=1 ORDER BY COALESCE(a.year,0) DESC, a.title", id)
}

// ArtistTracks lists an artist's tracks: singles first, then album tracks.
// Scope "singles" is the artist's song list (ArtistSongs).
func (l *Lib) ArtistTracks(ctx context.Context, uid, id int64, scope string, offset, limit int) ([]Track, error) {
	if limit <= 0 || limit > 5000 {
		limit = 100
	}
	if scope == "singles" {
		ts, err := l.ArtistSongs(ctx, uid, id)
		if err != nil {
			return nil, err
		}
		if offset >= len(ts) {
			return []Track{}, nil
		}
		return ts[offset:min(len(ts), offset+limit)], nil
	}
	return l.QueryTracks(ctx, uid, `WHERE t.artist_id=? AND t.present=1 ORDER BY t.album_id IS NOT NULL, COALESCE(al.year,0) DESC, t.album_id, t.disc, t.track_no, t.title LIMIT ? OFFSET ?`,
		id, limit, offset)
}

// ArtistSongs is the artist's song list, sorted by title: the loose singles
// plus the album songs that are among the artist's NetEase top songs, one
// version per title. The loose single wins (the curated pick), then a
// standalone file over a CUE split, then lossless, then hi-res, then the
// earliest album.
func (l *Lib) ArtistSongs(ctx context.Context, uid, id int64) ([]Track, error) {
	hits := map[string]bool{}
	rows, err := l.S.DB.QueryContext(ctx, `SELECT title FROM artist_hits WHERE artist_id=?`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t string
		rows.Scan(&t)
		for _, k := range songKeys(t) {
			hits[k] = true
		}
	}
	rows.Close()
	all, err := l.QueryTracks(ctx, uid, `WHERE t.artist_id=? AND t.present=1 AND (t.album_id IS NULL OR ?) ORDER BY t.id LIMIT 20000`, id, len(hits) > 0)
	if err != nil {
		return nil, err
	}
	better := func(a, b *Track) bool {
		if (a.AlbumID == 0) != (b.AlbumID == 0) {
			return a.AlbumID == 0
		}
		if a.Cue != b.Cue {
			return !a.Cue
		}
		if a.Lossless != b.Lossless {
			return a.Lossless
		}
		ah, bh := a.Bits > 16 || a.SampleRate > 48000, b.Bits > 16 || b.SampleRate > 48000
		if ah != bh {
			return ah
		}
		if a.Year != b.Year && a.Year > 0 && b.Year > 0 {
			return a.Year < b.Year
		}
		return a.ID < b.ID
	}
	pick := map[string]int{}
	out := []Track{}
	for _, t := range all {
		k := catalog.DupKey(t.Title)
		if k == "" {
			continue
		}
		if t.AlbumID != 0 && !isHit(hits, t.Title) {
			continue
		}
		if i, ok := pick[k]; ok {
			if better(&t, &out[i]) {
				out[i] = t
			}
			continue
		}
		pick[k] = len(out)
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

var reBracketed = regexp.MustCompile(`\s*[(（\[【][^)）\]】]*[)）\]】]`)

// songKeys are the match keys of a title: as is, and without bracketed
// notes ("(Live)", "【国语】") so "倦" matches "倦 (Remastered)".
func songKeys(t string) []string {
	ks := []string{catalog.DupKey(t)}
	if s := catalog.DupKey(reBracketed.ReplaceAllString(t, "")); s != "" && s != ks[0] {
		ks = append(ks, s)
	}
	return ks
}

func isHit(hits map[string]bool, title string) bool {
	for _, k := range songKeys(title) {
		if hits[k] {
			return true
		}
	}
	return false
}

// TopTracks ranks an artist's tracks by plays across all users, then favors
// singles (the curated "hits" folder) and lossless files.
func (l *Lib) TopTracks(ctx context.Context, uid, id int64, limit int) ([]Track, error) {
	return l.QueryTracks(ctx, uid, `WHERE t.artist_id=? AND t.present=1
		ORDER BY (SELECT count(*) FROM plays p WHERE p.track_id=t.id) DESC,
		         (SELECT count(*) FROM favorites fv WHERE fv.kind='track' AND fv.ref_id=t.id) DESC,
		         t.album_id IS NOT NULL, t.id LIMIT ?`, id, limit)
}

func (l *Lib) Videos(ctx context.Context, artistID int64, offset, limit int) ([]Video, error) {
	if limit <= 0 {
		limit = 100
	}
	where, args := "WHERE f.kind='video' AND f.present=1", []any{}
	if artistID > 0 {
		where += " AND f.artist_id=?"
		args = append(args, artistID)
	}
	// one artist's MVs by name; the full wall in a stable mixed order (file
	// ids are random), so pages don't open on a run of digit-named files
	order := "f.fid"
	if artistID > 0 {
		order = "f.name"
	}
	args = append(args, limit, offset)
	rows, err := l.S.DB.QueryContext(ctx, `SELECT f.fid, COALESCE(f.cat_title, f.name), COALESCE(f.artist_id,0), COALESCE(ar.name,''), f.ext, f.size
		FROM files f LEFT JOIN artists ar ON ar.id=f.artist_id `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Video{}
	for rows.Next() {
		var v Video
		if err := rows.Scan(&v.FID, &v.Title, &v.ArtistID, &v.Artist, &v.Ext, &v.Size); err != nil {
			return nil, err
		}
		v.Title = cleanVideoTitle(v.Title, v.Artist)
		out = append(out, v)
	}
	return out, rows.Err()
}

var (
	videoJunk = []*regexp.Regexp{
		regexp.MustCompile(`^AVS[EQ]{2}\d+\s*`),                     // VCD track codes
		regexp.MustCompile(`\s*(\(1\)|\(VEVO\)|\(无损FLAC\)\.\d+p)$`), // copy/rip suffixes
		regexp.MustCompile(`\s*GANG\.COM\].*$`),                     // site tags
		regexp.MustCompile(`\]$`),
	}
)

// cleanVideoTitle trims rip leftovers from MV titles for display and drops a
// leading "artist - " the artist line already shows.
func cleanVideoTitle(title, artist string) string {
	t := title
	for _, re := range videoJunk {
		t = re.ReplaceAllString(t, "")
	}
	if artist != "" {
		t = strings.TrimPrefix(t, artist+" - ")
	}
	if t = strings.TrimSpace(t); t == "" {
		return title
	}
	return t
}

// --- search ---

type SearchResult struct {
	Artists []Artist `json:"artists"`
	Albums  []Album  `json:"albums"`
	Tracks  []Track  `json:"tracks"`
	// AlbumTracks is filled by the web search page: Tracks then holds only
	// songs outside any album ("singles"), and the album songs go here.
	AlbumTracks []Track `json:"album_tracks,omitempty"`
}

func ftsQuote(q string) string {
	return `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
}

func likeEscape(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}

// popExpr ranks equally good matches: well-stocked artists (and their albums
// and songs) first, so "张" finds 张学友 before an artist with one song.
func popExpr(kind string) string {
	switch kind {
	case "artist":
		return "COALESCE((SELECT n_tracks FROM artists WHERE id=search.ref),0)"
	case "album":
		return "COALESCE((SELECT ar.n_tracks FROM albums al JOIN artists ar ON ar.id=al.artist_id WHERE al.id=search.ref),0)"
	case "track":
		return "COALESCE((SELECT ar.n_tracks FROM tracks t JOIN artists ar ON ar.id=t.artist_id WHERE t.id=search.ref),0)"
	}
	return "0"
}

// searchIDs returns matching refs of one kind. Queries of 3+ characters use
// the trigram index; shorter ones fall back to LIKE (prefix matches first).
func (l *Lib) searchIDs(ctx context.Context, kind, q string, limit, offset int) ([]int64, error) {
	var rows *sql.Rows
	var err error
	if utf8.RuneCountInString(q) >= 3 {
		rows, err = l.S.DB.QueryContext(ctx, `SELECT ref FROM search WHERE search MATCH ? AND kind=?
			ORDER BY (name = ?) DESC, (name LIKE ? ESCAPE '\') DESC, `+popExpr(kind)+` DESC, rank LIMIT ? OFFSET ?`,
			"{name sub py} : "+ftsQuote(q), kind, q, likeEscape(q)+"%", limit, offset)
	} else {
		like := "%" + likeEscape(q) + "%"
		rows, err = l.S.DB.QueryContext(ctx, `SELECT ref FROM search WHERE kind=? AND (name LIKE ? ESCAPE '\' OR sub LIKE ? ESCAPE '\' OR py LIKE ? ESCAPE '\')
			ORDER BY (name = ?) DESC, (name LIKE ? ESCAPE '\') DESC, `+popExpr(kind)+` DESC, length(name) LIMIT ? OFFSET ?`,
			kind, like, like, likeEscape(q)+"%", q, likeEscape(q)+"%", limit, offset)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (l *Lib) Search(ctx context.Context, uid int64, q string, nArtists, nAlbums, nTracks, offset int) (*SearchResult, error) {
	q = strings.TrimSpace(q)
	res := &SearchResult{Artists: []Artist{}, Albums: []Album{}, Tracks: []Track{}}
	if q == "" {
		return res, nil
	}
	// one or two characters cannot use the trigram index: scan once for all kinds
	var short map[string][]int64
	if utf8.RuneCountInString(q) < 3 {
		var err error
		if short, err = l.searchShort(ctx, q, map[string]int{"artist": nArtists, "album": nAlbums, "track": nTracks}, offset); err != nil {
			return nil, err
		}
	}
	ids := func(kind string, n int) ([]int64, error) {
		if short != nil {
			return short[kind], nil
		}
		return l.searchIDs(ctx, kind, q, n, offset)
	}
	if nArtists > 0 {
		ids, err := ids("artist", nArtists)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if a, err := l.Artist(ctx, uid, id); err == nil {
				res.Artists = append(res.Artists, *a)
			}
		}
	}
	if nAlbums > 0 {
		ids, err := ids("album", nAlbums)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if as, err := l.QueryAlbums(ctx, uid, "WHERE a.id=?", id); err == nil && len(as) == 1 {
				res.Albums = append(res.Albums, as[0])
			}
		}
	}
	if nTracks > 0 {
		ids, err := ids("track", nTracks)
		if err != nil {
			return nil, err
		}
		ts, err := l.TracksByID(ctx, uid, ids)
		if err != nil {
			return nil, err
		}
		res.Tracks = ts
	}
	return res, nil
}

// RandomTracks picks n present tracks, optionally narrowed.
func (l *Lib) RandomTracks(ctx context.Context, uid int64, n int, region string, artistID int64) ([]Track, error) {
	if n <= 0 || n > 500 {
		n = 50
	}
	where, args := "WHERE t.present=1", []any{}
	if region != "" {
		where += " AND t.artist_id IN (SELECT id FROM artists WHERE region=?)"
		args = append(args, region)
	}
	if artistID > 0 {
		where += " AND t.artist_id=?"
		args = append(args, artistID)
	}
	// Sample ids first so random() runs over a narrow index scan.
	all := append(append(append([]any{}, args...), args...), n)
	return l.QueryTracks(ctx, uid, where+" AND t.id IN (SELECT t.id FROM tracks t "+where+" ORDER BY random() LIMIT ?)", all...)
}

// countsFor is how long the totals are served before they are counted again.
const countsFor = 2 * time.Minute

// Counts returns library totals for the home page and the admin console.
// Counting reads the whole files table (can take seconds on large libraries,
// right after a start), so the totals are kept: an old set is returned at
// once while a new one is counted in the background.
func (l *Lib) Counts(ctx context.Context) map[string]int64 {
	l.cntMu.Lock()
	cur, fresh, busy := l.cnt, time.Since(l.cntAt) < countsFor, l.cntBusy
	if cur != nil && (fresh || busy) {
		l.cntMu.Unlock()
		return cur
	}
	l.cntBusy = true
	l.cntMu.Unlock()
	refresh := func() map[string]int64 {
		out := l.count(context.WithoutCancel(ctx))
		l.cntMu.Lock()
		l.cnt, l.cntAt, l.cntBusy = out, time.Now(), false
		l.cntMu.Unlock()
		return out
	}
	if cur != nil {
		go refresh()
		return cur
	}
	return refresh()
}

func (l *Lib) count(ctx context.Context) map[string]int64 {
	out := map[string]int64{}
	for k, q := range map[string]string{
		"artists":   `SELECT count(*) FROM artists WHERE present=1`,
		"albums":    `SELECT count(*) FROM albums WHERE present=1`,
		"tracks":    `SELECT count(*) FROM tracks WHERE present=1`,
		"videos":    `SELECT count(*) FROM files WHERE kind='video' AND present=1`,
		"scanned":   `SELECT count(*) FROM files WHERE kind='audio' AND present=1 AND scan_state=1`,
		"audio":     `SELECT count(*) FROM files WHERE kind='audio' AND present=1`,
		"cues":      `SELECT count(DISTINCT c.cue_fid) FROM cues c JOIN files f ON f.fid=c.cue_fid AND f.present=1 WHERE c.state=1`,
		"cue_files": `SELECT count(*) FROM files WHERE ext='cue' AND present=1`,
		// sheets that failed and left a whole-disc file unsplit (most failed sheets
		// sit beside tracks already cut, or their disc is not in the library)
		"cue_unsplit": `SELECT count(*) FROM cues c JOIN files f ON f.fid=c.cue_fid AND f.present=1 WHERE c.state=2
			AND EXISTS(SELECT 1 FROM files a WHERE a.parent_cid=f.parent_cid AND a.kind='audio' AND a.present=1 AND a.duration_ms>1200000
			  AND NOT EXISTS(SELECT 1 FROM cues c2 WHERE c2.audio_fid=a.fid AND c2.state=1))`,
	} {
		var v int64
		l.S.DB.QueryRowContext(ctx, q).Scan(&v)
		out[k] = v
	}
	return out
}

// searchShort answers one- and two-character queries (too short for the
// trigram index) from an in-memory copy of the search table: exact names
// first, then prefixes, then bigger artists, then shorter names.
func (l *Lib) searchShort(ctx context.Context, q string, want map[string]int, offset int) (map[string][]int64, error) {
	rows, err := l.shortIndex(ctx)
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(q)
	type hit struct {
		ref   int64
		score int
		pop   int
		n     int
	}
	hits := map[string][]hit{}
	for _, r := range rows {
		if !strings.Contains(r.name, q) && !strings.Contains(r.sub, q) && !strings.HasPrefix(r.py, q) {
			continue
		}
		sc := 2
		if r.name == q {
			sc = 0
		} else if strings.HasPrefix(r.name, q) {
			sc = 1
		}
		hits[r.kind] = append(hits[r.kind], hit{r.ref, sc, r.pop, len([]rune(r.name))})
	}
	out := map[string][]int64{}
	for kind, hs := range hits {
		n := want[kind]
		if n <= 0 {
			continue
		}
		sort.SliceStable(hs, func(i, j int) bool {
			if hs[i].score != hs[j].score {
				return hs[i].score < hs[j].score
			}
			if hs[i].pop != hs[j].pop {
				return hs[i].pop > hs[j].pop
			}
			return hs[i].n < hs[j].n
		})
		for i := offset; i < len(hs) && len(out[kind]) < n; i++ {
			out[kind] = append(out[kind], hs[i].ref)
		}
	}
	return out, nil
}

type shortRow struct {
	kind          string
	ref           int64
	name, sub, py string // lower case
	pop           int    // see popExpr
}

// shortIndex loads (and every ten minutes reloads) the search table.
func (l *Lib) shortIndex(ctx context.Context) ([]shortRow, error) {
	l.idxMu.Lock()
	defer l.idxMu.Unlock()
	if l.idx != nil && time.Since(l.idxAt) < 10*time.Minute {
		return l.idx, nil
	}
	rows, err := l.S.DB.QueryContext(ctx, `SELECT kind, ref, name, COALESCE(sub,''), COALESCE(py,''), CASE kind
		WHEN 'artist' THEN `+popExpr("artist")+` WHEN 'album' THEN `+popExpr("album")+`
		WHEN 'track' THEN `+popExpr("track")+` ELSE 0 END FROM search`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []shortRow
	for rows.Next() {
		var r shortRow
		if err := rows.Scan(&r.kind, &r.ref, &r.name, &r.sub, &r.py, &r.pop); err != nil {
			return nil, err
		}
		r.name, r.sub, r.py = strings.ToLower(r.name), strings.ToLower(r.sub), strings.ToLower(r.py)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	l.idx, l.idxAt = out, time.Now()
	return out, nil
}

// WarmSearch loads the in-memory search copy ahead of the first query.
func (l *Lib) WarmSearch(ctx context.Context) { l.shortIndex(ctx) }

// ResetSearch drops the in-memory search copy and cached counts (after an import or scan).
func (l *Lib) ResetSearch() {
	l.idxMu.Lock()
	l.idx = nil
	l.idxMu.Unlock()
	l.cntMu.Lock()
	l.cnt = nil
	l.cntAt = time.Time{} // counted again on the next request
	l.cntMu.Unlock()
}
