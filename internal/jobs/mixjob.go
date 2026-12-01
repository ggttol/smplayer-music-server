package jobs

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"smplayer/internal/artistimg"
	"smplayer/internal/catalog"
	"smplayer/internal/mixes"
	"smplayer/internal/store"
	"smplayer/internal/t2s"
)

// MixJob builds the curated playlists (mixes.All) once a week from public
// NetEase playlists: the most played ones of its NetEase category and its
// keyword searches, every song in them matched to the library by artist
// (name or alias) and title, a point for each playlist a song is in;
// accompaniment and karaoke versions are left out unless the mix is about
// instrumental music. Only small JSON requests, one a second, and no audio
// is read: the server has no CPU to spare.
type MixJob struct {
	S      *store.Store
	Finder *artistimg.Finder
	// per step: normalized artist name or alias → artist ids, and each
	// looked-up artist's songs by title key
	artists map[string][]int64
	songs   map[int64]map[string]int64
	// the mix being built keeps accompaniment / karaoke versions
	instrumental bool
}

const (
	mixEvery         = 7 * 24 * time.Hour
	mixPlaylists     = 36 // public playlists per mix, the most played
	songsPerPlaylist = 400
	mixSize          = 200
	mixSources       = 30 // source playlists kept for display
)

func (j *MixJob) Name() string  { return "mixes" }
func (j *MixJob) Title() string { return "精选歌单" }

func (j *MixJob) due(ctx context.Context) []mixes.Mix {
	cutoff := time.Now().Add(-mixEvery).UTC().Format(time.RFC3339)
	var out []mixes.Mix
	for _, l := range mixes.All {
		var at string
		j.S.DB.QueryRowContext(ctx, `SELECT updated_at FROM mixes WHERE id=?`, l.ID).Scan(&at)
		if at == "" || at < cutoff {
			out = append(out, l)
		}
	}
	return out
}

func (j *MixJob) Pending(ctx context.Context) int {
	if j.Finder == nil {
		return 0
	}
	return len(j.due(ctx))
}

func (j *MixJob) Step(ctx context.Context, st *Status) (bool, error) {
	if j.Finder == nil {
		return false, nil
	}
	due := j.due(ctx)
	if len(due) == 0 {
		return false, nil
	}
	l := due[0]
	st.setItem(l.Category + " · " + l.Name)
	if err := j.loadArtists(ctx); err != nil {
		return false, err
	}
	j.songs = map[int64]map[string]int64{}
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			return nil
		}
	}
	// candidates: the category's hot playlists and each keyword's search
	// results; the most played of them count
	seen := map[int64]bool{}
	var pls []artistimg.NeteasePlaylist
	add := func(found []artistimg.NeteasePlaylist) {
		for _, p := range found {
			if !seen[p.ID] && p.Tracks > 0 {
				seen[p.ID] = true
				pls = append(pls, p)
			}
		}
	}
	if l.Tag != "" {
		if err := wait(); err != nil {
			return false, err
		}
		found, err := j.Finder.NeteaseCategoryPlaylists(ctx, l.Tag, 100)
		if err != nil {
			st.addFailed(err)
			return true, err
		}
		add(found)
	}
	for _, kw := range l.Keywords {
		if err := wait(); err != nil {
			return false, err
		}
		found, err := j.Finder.NeteasePlaylists(ctx, kw, 30)
		if err != nil {
			st.addFailed(err)
			return true, err
		}
		add(found)
	}
	sort.SliceStable(pls, func(a, b int) bool { return pls[a].Plays > pls[b].Plays })
	if len(pls) > mixPlaylists {
		pls = pls[:mixPlaylists]
	}
	j.instrumental = l.Instrumental
	score := map[int64]float64{}
	var read []artistimg.NeteasePlaylist
	for _, p := range pls {
		if err := wait(); err != nil {
			return false, err
		}
		ids, err := j.Finder.NeteasePlaylistTrackIDs(ctx, p.ID)
		if err != nil {
			st.addFailed(err)
			st.LastErr = trim(err.Error(), 300)
			continue
		}
		if len(ids) > songsPerPlaylist {
			ids = ids[:songsPerPlaylist]
		}
		inList := map[int64]bool{}
		for i := 0; i < len(ids); i += 200 {
			if err := wait(); err != nil {
				return false, err
			}
			songs, err := j.Finder.NeteaseSongs(ctx, ids[i:min(i+200, len(ids))])
			if err != nil {
				st.addFailed(err)
				st.LastErr = trim(err.Error(), 300)
				break
			}
			for _, s := range songs {
				if id := j.match(ctx, s); id > 0 && !inList[id] {
					inList[id] = true
					score[id]++
				}
			}
		}
		read = append(read, p)
	}
	if len(read) == 0 && len(pls) > 0 {
		return true, errNetease // NetEase failing: retry after the runner's backoff
	}
	type scored struct {
		id    int64
		score float64
	}
	list := make([]scored, 0, len(score))
	for id, s := range score {
		list = append(list, scored{id, s})
	}
	sort.Slice(list, func(a, b int) bool {
		if list[a].score != list[b].score {
			return list[a].score > list[b].score
		}
		return list[a].id < list[b].id
	})
	if len(list) > mixSize {
		list = list[:mixSize]
	}
	tx, err := j.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `DELETE FROM mix_tracks WHERE mix=?`, l.ID)
	tx.ExecContext(ctx, `DELETE FROM mix_sources WHERE mix=?`, l.ID)
	for _, s := range list {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mix_tracks(mix, track_id, score) VALUES(?,?,?)`, l.ID, s.id, s.score); err != nil {
			return false, err
		}
	}
	for i, p := range read {
		if i == mixSources {
			break
		}
		tx.ExecContext(ctx, `INSERT OR IGNORE INTO mix_sources(mix, playlist_id, name, plays) VALUES(?,?,?,?)`, l.ID, p.ID, p.Name, p.Plays)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO mixes(id, updated_at, playlists) VALUES(?,?,?)`, l.ID, store.Now(), len(read)); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	st.addDone()
	return len(due) > 1, nil
}

type neteaseErr struct{}

func (neteaseErr) Error() string { return "NetEase playlists unreachable" }

var errNetease error = neteaseErr{}

func (j *MixJob) loadArtists(ctx context.Context) error {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT id, name, aliases FROM artists WHERE present=1`)
	if err != nil {
		return err
	}
	defer rows.Close()
	j.artists = map[string][]int64{}
	for rows.Next() {
		var id int64
		var name, aliases string
		rows.Scan(&id, &name, &aliases)
		for _, n := range append([]string{name}, strings.Split(aliases, "\n")...) {
			if k := artistimg.Normalize(t2s.Convert(n)); k != "" {
				j.artists[k] = append(j.artists[k], id)
			}
		}
	}
	return rows.Err()
}

// match finds the library track of a NetEase song: one of its artists by
// name or alias, then the title (with or without bracketed version notes).
func (j *MixJob) match(ctx context.Context, s artistimg.NeteaseSong) int64 {
	keys := titleKeys(t2s.Convert(s.Name))
	for _, a := range s.Artists {
		for _, aid := range j.artists[artistimg.Normalize(t2s.Convert(a))] {
			m := j.artistSongs(ctx, aid)
			for _, k := range keys {
				if id := m[k]; id > 0 {
					return id
				}
			}
		}
	}
	return 0
}

// artistSongs maps the artist's title keys to a track, a loose single
// before an album track, a file of its own before a CUE segment.
func (j *MixJob) artistSongs(ctx context.Context, aid int64) map[string]int64 {
	if m, ok := j.songs[aid]; ok {
		return m
	}
	m := map[string]int64{}
	rows, err := j.S.DB.QueryContext(ctx, `SELECT id, title FROM tracks WHERE artist_id=? AND present=1
		ORDER BY album_id IS NOT NULL, cue_index IS NOT NULL, id`, aid)
	if err == nil {
		for rows.Next() {
			var id int64
			var title string
			rows.Scan(&id, &title)
			if !j.instrumental && reKaraoke.MatchString(title) {
				continue
			}
			for _, k := range titleKeys(title) {
				if _, ok := m[k]; !ok {
					m[k] = id
				}
			}
		}
		rows.Close()
	}
	j.songs[aid] = m
	return m
}

// reKaraoke spots accompaniment, karaoke and instrumental versions.
var reKaraoke = regexp.MustCompile(`(?i)伴奏|伴唱|卡拉\s*ok|karaoke|instrumental|\binst\b|纯音乐版|消音|off\s*vocal`)

var reBracketNote = regexp.MustCompile(`\s*[(（\[【][^)）\]】]*[)）\]】]`)

func titleKeys(t string) []string {
	ks := []string{catalog.DupKey(t)}
	if s := catalog.DupKey(reBracketNote.ReplaceAllString(t, "")); s != "" && s != ks[0] {
		ks = append(ks, s)
	}
	if ks[0] == "" {
		return ks[1:]
	}
	return ks
}
