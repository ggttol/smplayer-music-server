// Package recommend picks songs for a listener: the daily list (每日推荐), the
// endless radio (随心听) and the songs the Subsonic apps ask for when they
// build the same on the phone (similar songs, top songs, random songs).
//
// The library is a collector's: every edition of an album, live cuts,
// accompaniment tracks, 150 000 tracks of which a listener knows a few
// thousand. A random pick, even from a favourite singer, is mostly an
// unknown album track or the fourth copy of a song. So everything here is
// drawn from the songs known to be songs people listen to (track_pop), one
// version each, and from what the listener plays.
package recommend

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"smplayer/internal/catalog"
	"smplayer/internal/store"
	"smplayer/internal/t2s"
)

// Ver is the version of the rules of Rebuild: raising it rebuilds at once.
const Ver = "3"

// rebuildEvery: the hits, the curated playlists and what people play change slowly.
const rebuildEvery = 12 * time.Hour

var (
	reBracketed = regexp.MustCompile(`\s*[(（\[【][^)）\]】]*[)）\]】]`)
	// accompaniment, karaoke and instrumental cuts: never recommended
	reKaraoke = regexp.MustCompile(`(?i)伴奏|伴唱|卡拉\s*ok|karaoke|instrumental|\binst\b|纯音乐版|消音|off\s*vocal|音乐版\)|backing\s*track`)
	// another take of a song: recommended only when there is no plain one
	reVersion = regexp.MustCompile(`(?i)live|现场|現場|演唱会|演唱會|remix|\bmix\b|混音|demo|dj|串烧|串燒|medley|重录|重錄|翻唱|unplugged|acoustic|不插电|合唱版|对唱版|radio edit|extended|舞曲版|慢版|快版|试听|試聽`)
)

// a title that ends in the take, without brackets: "风继续吹live"
var reTakeTail = regexp.MustCompile(`(?i)(live|remix|demo|现场版?|演唱会版?)\s*$`)

// SongKey names a song whatever the version: the title without bracketed
// notes, in simplified characters, without case, width, spaces and
// punctuation. full is the same with the notes kept.
func SongKey(title string) (base, full string) {
	title = t2s.Convert(title)
	full = catalog.DupKey(title)
	base = catalog.DupKey(reBracketed.ReplaceAllString(title, ""))
	if base == "" {
		base = full
	}
	return base, full
}

// Stale reports whether track_pop should be built (again).
func Stale(ctx context.Context, s *store.Store) bool {
	if s.Meta(ctx, "pop_ver") != Ver {
		return true
	}
	at, err := time.Parse(time.RFC3339, s.Meta(ctx, "pop_at"))
	return err != nil || time.Since(at) > rebuildEvery
}

type songAgg struct {
	artist  int64
	key     string
	rank    int     // best NetEase rank of the artist's top songs, 0 none
	fame    float64 // NetEase's popularity of that top song, 0 … 1
	mix     float64 // points in the curated playlists, all versions
	mixes   int
	users   int // listeners here (a minute or more), all versions
	favs    int
	best    int64 // the version to play
	bestFit int
	take    bool // that version is another take (live, remix): there is no plain one
}

// Rebuild fills track_pop (one row per known song: its best version and how
// well known it is) and artist_pop. It reads the tracks table once and
// writes a few ten thousand rows: seconds, no audio, no network.
func Rebuild(ctx context.Context, s *store.Store) (int, error) {
	db := s.DB
	// each artist's NetEase top songs
	type hit struct {
		rank int
		fame float64
	}
	hits := map[int64]map[string]hit{}
	hitYears := map[int64][]int{}
	rows, err := db.QueryContext(ctx, `SELECT artist_id, rank, title, COALESCE(pop,-1), COALESCE(year,0) FROM artist_hits`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var a int64
		var rank, year int
		var title string
		var pop float64
		rows.Scan(&a, &rank, &title, &pop, &year)
		m := hits[a]
		if m == nil {
			m = map[string]hit{}
			hits[a] = m
		}
		// NetEase's popularity tells a star's fiftieth song (100) from an
		// unknown's first (40): squared, the unknown's hits count for little.
		// Not fetched yet (rows from before it was kept): somewhere between
		fame := 0.5
		if pop >= 0 {
			fame = pop / 100 * pop / 100
		}
		if year > 0 {
			hitYears[a] = append(hitYears[a], year)
		}
		base, full := SongKey(title)
		for _, k := range []string{base, full} {
			if k != "" && (m[k].rank == 0 || rank < m[k].rank) {
				m[k] = hit{rank, fame}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	perTrack := func(q string) (map[int64]float64, error) {
		out := map[int64]float64{}
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var v float64
			rows.Scan(&id, &v)
			out[id] = v
		}
		return out, rows.Err()
	}
	mixScore, err := perTrack(`SELECT track_id, sum(score) FROM mix_tracks GROUP BY 1`)
	if err != nil {
		return 0, err
	}
	mixCount, err := perTrack(`SELECT track_id, count(*) FROM mix_tracks GROUP BY 1`)
	if err != nil {
		return 0, err
	}
	users, err := perTrack(`SELECT track_id, count(DISTINCT user_id) FROM plays WHERE ms_played >= 60000 GROUP BY 1`)
	if err != nil {
		return 0, err
	}
	favs, err := perTrack(`SELECT ref_id, count(*) FROM favorites WHERE kind='track' GROUP BY 1`)
	if err != nil {
		return 0, err
	}
	inLists, err := perTrack(`SELECT track_id, count(DISTINCT playlist_id) FROM playlist_tracks GROUP BY 1`)
	if err != nil {
		return 0, err
	}

	songs := map[int64]map[string]*songAgg{}
	rows, err = db.QueryContext(ctx, `SELECT t.id, t.artist_id, t.title, COALESCE(t.duration_ms,0), t.role, t.album_id IS NULL,
		t.cue_index IS NOT NULL, COALESCE(f.ext,'') FROM tracks t LEFT JOIN files f ON f.fid=t.fid
		WHERE t.present=1 AND t.artist_id IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id, artist, dur int64
		var title, role, ext string
		var single, cue bool
		if rows.Scan(&id, &artist, &title, &dur, &role, &single, &cue, &ext) != nil {
			continue
		}
		// intros, skits and half-hour medleys are not songs to recommend
		if role == "dj" || reKaraoke.MatchString(title) || (dur > 0 && (dur < 70_000 || dur > 9*60_000)) {
			continue
		}
		base, full := SongKey(title)
		if base == "" {
			continue
		}
		m := songs[artist]
		if m == nil {
			m = map[string]*songAgg{}
			songs[artist] = m
		}
		a := m[base]
		if a == nil {
			a = &songAgg{artist: artist, key: base, bestFit: -1}
			m[base] = a
		}
		if h := hits[artist]; h != nil {
			for _, k := range []string{full, base} {
				if r := h[k]; r.rank > 0 && (a.rank == 0 || r.rank < a.rank) {
					a.rank, a.fame = r.rank, r.fame
				}
			}
		}
		a.mix += mixScore[id]
		a.mixes += int(mixCount[id])
		a.users += int(users[id])
		a.favs += int(favs[id] + inLists[id])
		// the version to play: the plain take, a title without notes, the
		// curated single, a file of its own, lossless
		fit := 0
		take := reVersion.MatchString(title) && (full != base || reTakeTail.MatchString(title))
		if !take {
			fit += 1000
		}
		if full == base {
			fit += 200
		}
		if single {
			fit += 100
		}
		if !cue {
			fit += 50
		}
		if catalog.IsLossless(ext) {
			fit += 20
		}
		if fit > a.bestFit {
			a.best, a.bestFit, a.take = id, fit, take
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	type row struct {
		*songAgg
		pop float64
	}
	var out []row
	artistTop := map[int64][]float64{}
	for _, m := range songs {
		for _, a := range m {
			pop := 0.0
			if a.rank > 0 {
				pop += a.fame * (1 + 5*float64(51-min(a.rank, 50))/50) // a star's: 1.1 … 6
			}
			pop += 2 * math.Log1p(a.mix)
			pop += 3*math.Log1p(float64(a.users)) + 1.5*math.Log1p(float64(a.favs))
			if pop <= 0 || a.best == 0 {
				continue
			}
			if a.take {
				pop *= 0.6 // only a live cut or a remix of it here
			}
			out = append(out, row{a, pop})
			artistTop[a.artist] = append(artistTop[a.artist], pop)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM track_pop`); err != nil {
		return 0, err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO track_pop(track_id, artist_id, song, pop, hit, mixes) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	for _, r := range out {
		if _, err := ins.ExecContext(ctx, r.best, r.artist, r.key, r.pop, r.rank, r.mixes); err != nil {
			return 0, err
		}
	}
	ins.Close()
	// an artist is as well known as the ten best known songs here; era is
	// the middle year of the NetEase top songs, else of the dated albums
	// (0 unknown)
	eras := map[int64][]int{}
	rows, err = tx.QueryContext(ctx, `SELECT artist_id, year FROM albums WHERE present=1 AND artist_id IS NOT NULL AND year BETWEEN 1930 AND 2100`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var a int64
		var y int
		rows.Scan(&a, &y)
		eras[a] = append(eras[a], y)
	}
	rows.Close()
	if _, err := tx.ExecContext(ctx, `DELETE FROM artist_pop`); err != nil {
		return 0, err
	}
	for a, pops := range artistTop {
		sort.Sort(sort.Reverse(sort.Float64Slice(pops)))
		sum := 0.0
		for i, p := range pops {
			if i == 10 {
				break
			}
			sum += p
		}
		// the earlier years tell more: reissues and compilations are dated late
		era := 0
		if ys := eras[a]; len(ys) >= 2 {
			sort.Ints(ys)
			era = ys[len(ys)/3]
		} else if ys := hitYears[a]; len(ys) >= 5 {
			sort.Ints(ys)
			era = ys[len(ys)/4]
		} else if len(ys) > 0 {
			era = ys[0]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO artist_pop(artist_id, pop, era, songs) VALUES(?,?,?,?)`, a, sum, era, len(pops)); err != nil {
			return 0, err
		}
	}
	for k, v := range map[string]string{"pop_ver": Ver, "pop_at": store.Now()} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO meta(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v); err != nil {
			return 0, err
		}
	}
	return len(out), tx.Commit()
}

// trimWhy keeps a reason short enough for a line under the title.
func trimWhy(s string) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return strings.TrimSpace(s)
}
