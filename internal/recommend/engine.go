package recommend

import (
	"context"
	"database/sql"
	"hash/fnv"
	"math"
	"math/rand"
	"sort"
	"sync"
	"time"

	"smplayer/internal/store"
)

// Engine picks songs for listeners.
type Engine struct {
	S *store.Store

	mu     sync.Mutex
	served map[int64][]int64 // per listener: what the radio gave lately
}

func New(s *store.Store) *Engine { return &Engine{S: s, served: map[int64][]int64{}} }

// Pick is a recommended track and, for the daily list, why.
type Pick struct {
	ID  int64
	Why string
}

var cst = time.FixedZone("CST", 8*3600)

// song is a row of track_pop.
type song struct {
	id, artist int64
	key        string
	pop        float64
	hit        int
}

type sk struct {
	artist int64
	key    string
}

// profile is what a listener's plays, stars and playlists say.
type profile struct {
	affinity map[int64]float64   // artist → weight
	top      []int64             // artists by affinity, best first
	heard    map[sk]time.Time    // song → last heard
	played   map[int64]time.Time // track → last played
	loved    []loved             // played through more than once, or starred
	names    map[int64]string
	regions  map[string]float64 // share of the listening by artist region
	first    time.Time          // first play on record
}

type loved struct {
	id, artist int64
	key        string
	weight     float64
	last       time.Time
}

func (e *Engine) profile(ctx context.Context, uid int64) (*profile, error) {
	p := &profile{affinity: map[int64]float64{}, heard: map[sk]time.Time{}, played: map[int64]time.Time{}, names: map[int64]string{}, regions: map[string]float64{}}
	now := time.Now()
	type stat struct {
		artist int64
		key    string
		long   int
		star   bool
		last   time.Time
	}
	tracks := map[int64]*stat{}
	rows, err := e.S.DB.QueryContext(ctx, `SELECT p.track_id, COALESCE(t.artist_id,0), t.title, p.played_at, p.ms_played, COALESCE(t.duration_ms,0)
		FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=? AND p.played_at > ?`, uid, now.AddDate(-1, 0, 0).UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, artist, ms, dur int64
		var title, at string
		if rows.Scan(&id, &artist, &title, &at, &ms, &dur) != nil {
			continue
		}
		when, _ := time.Parse(time.RFC3339, at)
		if p.first.IsZero() || when.Before(p.first) {
			p.first = when
		}
		st := tracks[id]
		if st == nil {
			base, _ := SongKey(title)
			st = &stat{artist: artist, key: base}
			tracks[id] = st
		}
		if when.After(st.last) {
			st.last = when
		}
		// listened to (a minute, or most of a short song), sampled, or skipped at once
		w := 0.2
		switch {
		case ms >= 60_000 || (dur > 0 && ms*2 >= dur):
			w = 1
			st.long++
		case ms < 20_000:
			w = -0.3
		}
		if artist > 0 {
			p.affinity[artist] += w * math.Pow(0.5, now.Sub(when).Hours()/24/45)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	add := func(q string, w float64, star bool) error {
		rows, err := e.S.DB.QueryContext(ctx, q, uid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, artist int64
			var title sql.NullString
			if rows.Scan(&id, &artist, &title) != nil {
				continue
			}
			if artist > 0 {
				p.affinity[artist] += w
			}
			if star && id > 0 {
				st := tracks[id]
				if st == nil {
					base, _ := SongKey(title.String)
					st = &stat{artist: artist, key: base}
					tracks[id] = st
				}
				st.star = true
			}
		}
		return rows.Err()
	}
	for _, q := range []struct {
		sql  string
		w    float64
		star bool
	}{
		{`SELECT t.id, COALESCE(t.artist_id,0), t.title FROM favorites f JOIN tracks t ON t.id=f.ref_id AND t.present=1 WHERE f.user_id=? AND f.kind='track'`, 4, true},
		{`SELECT 0, f.ref_id, NULL FROM favorites f WHERE f.user_id=? AND f.kind='artist'`, 10, false},
		{`SELECT 0, COALESCE(a.artist_id,0), NULL FROM favorites f JOIN albums a ON a.id=f.ref_id WHERE f.user_id=? AND f.kind='album'`, 5, false},
		{`SELECT 0, COALESCE(t.artist_id,0), NULL FROM playlist_tracks pt JOIN playlists pl ON pl.id=pt.playlist_id JOIN tracks t ON t.id=pt.track_id WHERE pl.user_id=?`, 1.5, false},
	} {
		if err := add(q.sql, q.w, q.star); err != nil {
			return nil, err
		}
	}
	for id, st := range tracks {
		if !st.last.IsZero() {
			p.played[id] = st.last
			k := sk{st.artist, st.key}
			if st.last.After(p.heard[k]) {
				p.heard[k] = st.last
			}
		}
		if st.long >= 2 || st.star {
			w := float64(st.long)
			if st.star {
				w += 3
			}
			p.loved = append(p.loved, loved{id, st.artist, st.key, w, st.last})
		}
	}
	for a, w := range p.affinity {
		if w > 0.5 {
			p.top = append(p.top, a)
		}
	}
	sort.Slice(p.top, func(i, j int) bool {
		if p.affinity[p.top[i]] != p.affinity[p.top[j]] {
			return p.affinity[p.top[i]] > p.affinity[p.top[j]]
		}
		return p.top[i] < p.top[j]
	})
	if len(p.top) > 40 {
		p.top = p.top[:40]
	}
	total := 0.0
	for _, a := range p.top {
		var name, region string
		e.S.DB.QueryRowContext(ctx, `SELECT name, region FROM artists WHERE id=?`, a).Scan(&name, &region)
		p.names[a] = name
		p.regions[region] += p.affinity[a]
		total += p.affinity[a]
	}
	for r := range p.regions {
		p.regions[r] /= total
	}
	if len(p.regions) == 0 {
		// nothing to go by: what most of the library, and most listeners, are
		p.regions = map[string]float64{"华语": 0.8, "欧美": 0.15, "日本": 0.03, "韩国": 0.02}
	}
	return p, nil
}

func (e *Engine) songs(ctx context.Context, q string, args ...any) []song {
	rows, err := e.S.DB.QueryContext(ctx, `SELECT p.track_id, p.artist_id, p.song, p.pop, p.hit FROM track_pop p JOIN tracks t ON t.id=p.track_id AND t.present=1 `+q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []song
	for rows.Next() {
		var s song
		rows.Scan(&s.id, &s.artist, &s.key, &s.pop, &s.hit)
		out = append(out, s)
	}
	return out
}

// artistSongs: the artist's known songs, best known first.
func (e *Engine) artistSongs(ctx context.Context, artist int64, n int) []song {
	return e.songs(ctx, `WHERE p.artist_id=? ORDER BY p.pop DESC, p.track_id LIMIT ?`, artist, n)
}

type related struct {
	id     int64
	name   string
	weight float64
}

// related lists artists a listener of artist may like: same region, close in
// time, the better known the likelier. With artist 0: the best known of the
// regions given.
func (e *Engine) related(ctx context.Context, artist int64, regions map[string]float64, n int) []related {
	var region, kind string
	var era int
	if artist > 0 {
		e.S.DB.QueryRowContext(ctx, `SELECT a.region, a.kind, COALESCE(p.era,0) FROM artists a LEFT JOIN artist_pop p ON p.artist_id=a.id WHERE a.id=?`, artist).Scan(&region, &kind, &era)
	}
	q, args := `SELECT a.id, a.name, a.region, a.kind, p.pop, p.era FROM artist_pop p JOIN artists a ON a.id=p.artist_id AND a.present=1 WHERE p.songs >= 3 AND a.id<>?`, []any{artist}
	if region != "" {
		q += ` AND a.region=?`
		args = append(args, region)
	}
	rows, err := e.S.DB.QueryContext(ctx, q+` ORDER BY p.pop DESC LIMIT 400`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []related
	for rows.Next() {
		var r related
		var reg, knd string
		var pop float64
		var y int
		rows.Scan(&r.id, &r.name, &reg, &knd, &pop, &y)
		r.weight = pop
		if artist > 0 && kind != "" && knd == kind {
			r.weight *= 1.4 // a woman's voice for a woman's, a band for a band
		}
		switch {
		case artist == 0:
			r.weight *= regions[reg]
		case era > 0 && y > 0:
			r.weight *= math.Exp(-math.Abs(float64(era-y)) / 6)
		default:
			r.weight *= 0.3 // one of the two is undated
		}
		if r.weight > 0 {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].weight != out[j].weight {
			return out[i].weight > out[j].weight
		}
		return out[i].id < out[j].id
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// sample draws up to n distinct indexes of weights, heavier ones likelier
// (Efraimidis–Spirakis).
func sample(rng *rand.Rand, weights []float64, n int) []int {
	type kv struct {
		i int
		k float64
	}
	ks := make([]kv, 0, len(weights))
	for i, w := range weights {
		if w > 0 {
			ks = append(ks, kv{i, math.Pow(rng.Float64(), 1/w)})
		}
	}
	sort.Slice(ks, func(a, b int) bool { return ks[a].k > ks[b].k })
	if len(ks) > n {
		ks = ks[:n]
	}
	out := make([]int, len(ks))
	for i, k := range ks {
		out[i] = k.i
	}
	return out
}

// picker gathers picks without repeating a song or leaning on one artist.
type picker struct {
	rng       *rand.Rand
	p         *profile
	skip      map[int64]bool // tracks not to give (served lately)
	seen      map[sk]bool
	perArtist map[int64]int
	maxArtist int
	quiet     time.Duration // songs heard within this are left alone
	out       []pick
}

type pick struct {
	song
	why  string
	part int
}

func (k *picker) ok(s song) bool {
	if k.skip[s.id] || k.seen[sk{s.artist, s.key}] || k.perArtist[s.artist] >= k.maxArtist {
		return false
	}
	if at, ok := k.p.heard[sk{s.artist, s.key}]; ok && time.Since(at) < k.quiet {
		return false
	}
	if at, ok := k.p.played[s.id]; ok && time.Since(at) < k.quiet {
		return false
	}
	return true
}

func (k *picker) take(s song, why string, part int) {
	k.seen[sk{s.artist, s.key}] = true
	k.perArtist[s.artist]++
	k.out = append(k.out, pick{s, why, part})
}

// fromArtist takes up to n of the artist's songs: the better known and the
// ones not heard yet likelier. depth is how far down the artist's list to go.
func (k *picker) fromArtist(list []song, n, depth int, flat float64, why string, part int) int {
	if len(list) > depth {
		list = list[:depth]
	}
	var cands []song
	var ws []float64
	for _, s := range list {
		if !k.ok(s) {
			continue
		}
		w := math.Pow(s.pop, flat)
		if _, heard := k.p.heard[sk{s.artist, s.key}]; !heard {
			w *= 1.5
		}
		cands, ws = append(cands, s), append(ws, w)
	}
	got := 0
	for _, i := range sample(k.rng, ws, n) {
		if k.ok(cands[i]) {
			k.take(cands[i], why, part)
			got++
		}
	}
	return got
}

// parts of a list, by where a pick came from
const (
	partFamiliar = iota
	partLoved
	partDiscover
	partTrending
)

// gather fills k with about n picks in the shares given (familiar, loved
// again, discoveries, what others play). seed > 0 centres the list on that
// artist: its songs and artists like it take the familiar and discovery
// shares. depth and flat set how adventurous the song choice is.
func (e *Engine) gather(ctx context.Context, k *picker, uid, seed int64, n int, shares [4]float64, depth int, flat float64) {
	p := k.p
	want := func(i int) int { return int(math.Round(float64(n) * shares[i])) }

	// familiar: songs of the artists the listener plays
	if seed > 0 {
		var name string
		e.S.DB.QueryRowContext(ctx, `SELECT name FROM artists WHERE id=?`, seed).Scan(&name)
		k.maxArtist = max(k.maxArtist, want(partFamiliar))
		k.fromArtist(e.artistSongs(ctx, seed, 80), want(partFamiliar), depth*2, flat, name, partFamiliar)
		k.maxArtist = 2
	} else if len(p.top) > 0 {
		top := p.top
		if len(top) > 15 {
			top = top[:15]
		}
		ws := make([]float64, len(top))
		for i, a := range top {
			ws[i] = math.Sqrt(p.affinity[a])
		}
		need := want(partFamiliar)
		for _, i := range sample(k.rng, ws, len(top)) {
			if need <= 0 {
				break
			}
			a := top[i]
			per := 1
			if i < 3 && need > 1 {
				per = 2 // the favourites may come twice
			}
			need -= k.fromArtist(e.artistSongs(ctx, a, 80), per, depth, flat, "常听 "+p.names[a], partFamiliar)
		}
	}

	// loved again: played through more than once or starred, not lately
	if w := want(partLoved); w > 0 && len(p.loved) > 0 {
		rest := 21 * 24 * time.Hour
		if time.Since(p.first) < 45*24*time.Hour {
			rest = 5 * 24 * time.Hour // a new listener has no old favourites yet
		}
		var cands []loved
		var ws []float64
		for _, l := range p.loved {
			if time.Since(l.last) > rest && !k.skip[l.id] {
				cands, ws = append(cands, l), append(ws, l.weight)
			}
		}
		for _, i := range sample(k.rng, ws, w*2) {
			l := cands[i]
			s := song{id: l.id, artist: l.artist, key: l.key}
			if w > 0 && !k.seen[sk{s.artist, s.key}] && k.perArtist[s.artist] < k.maxArtist {
				k.take(s, "好久没听", partLoved)
				w--
			}
		}
	}

	// discoveries: the best known songs of artists like the ones played, by
	// artists the listener has not gone into
	discover := func(want int) {
		if want <= 0 {
			return
		}
		type src struct {
			rel  related
			from string
		}
		var cands []src
		var ws []float64
		addRel := func(of int64, from string, share float64) {
			for _, r := range e.related(ctx, of, p.regions, 60) {
				if seed == 0 && p.affinity[r.id] > 2 {
					continue // not a discovery
				}
				cands, ws = append(cands, src{r, from}), append(ws, r.weight*share)
			}
		}
		switch {
		case seed > 0:
			addRel(seed, "", 1)
		case len(p.top) > 0:
			top := p.top
			if len(top) > 8 {
				top = top[:8]
			}
			for _, a := range top {
				addRel(a, p.names[a], math.Sqrt(p.affinity[a]))
			}
		default:
			addRel(0, "", 1)
		}
		for _, i := range sample(k.rng, ws, want*3) {
			if want <= 0 {
				break
			}
			c := cands[i]
			if k.perArtist[c.rel.id] > 0 {
				continue
			}
			why := "为你发现"
			if c.from != "" {
				why = "因为你听 " + c.from
			}
			// a first song by someone new should be one of their best known,
			// and known at all
			var known []song
			for _, s := range e.artistSongs(ctx, c.rel.id, 8) {
				if s.pop >= 5 {
					known = append(known, s)
				}
			}
			want -= k.fromArtist(known, 1, 8, 1.5, why, partDiscover)
		}
	}
	discover(want(partDiscover))

	// what others here play these weeks; else what the curated playlists share most
	if w := want(partTrending); w > 0 {
		since := time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339)
		list := e.songs(ctx, `JOIN (SELECT track_id, count(DISTINCT user_id) n FROM plays WHERE user_id<>? AND played_at>? AND ms_played>=60000
			GROUP BY 1 ORDER BY 2 DESC LIMIT 150) h ON h.track_id=p.track_id ORDER BY h.n DESC, p.pop DESC`, uid, since)
		got := k.fromArtist(list, w, 150, 0.5, "大家在听", partTrending)
		if got < w {
			list = e.songs(ctx, `JOIN artists a ON a.id=p.artist_id WHERE p.mixes >= 2 ORDER BY p.mixes DESC, p.pop DESC LIMIT 400`)
			k.fromArtist(list, w-got, 400, 1, "热门", partTrending)
		}
	}
	// short of n (a new listener, a small corner of the library): more discoveries
	if len(k.out) < n {
		discover(n - len(k.out))
	}
	if len(k.out) < n {
		list := e.songs(ctx, `ORDER BY p.pop DESC LIMIT 600`)
		k.fromArtist(list, n-len(k.out), 600, 0.7, "热门", partTrending)
	}
}

// arrange orders picks so the parts alternate and an artist does not come
// twice in a row.
func arrange(rng *rand.Rand, in []pick) []pick {
	byPart := map[int][]pick{}
	var parts []int
	for _, p := range in {
		if _, ok := byPart[p.part]; !ok {
			parts = append(parts, p.part)
		}
		byPart[p.part] = append(byPart[p.part], p)
	}
	sort.Ints(parts)
	out := make([]pick, 0, len(in))
	for len(out) < len(in) {
		// the part furthest behind its share goes next
		best, bestGap := -1, -1.0
		for _, part := range parts {
			left := len(byPart[part])
			if left == 0 {
				continue
			}
			gap := float64(left) + rng.Float64()*0.5
			if len(out) > 0 && out[len(out)-1].part == part {
				gap -= 1.5
			}
			if gap > bestGap {
				best, bestGap = part, gap
			}
		}
		list := byPart[best]
		i := 0
		if len(out) > 0 {
			for j, c := range list {
				if c.artist != out[len(out)-1].artist {
					i = j
					break
				}
			}
		}
		out = append(out, list[i])
		byPart[best] = append(list[:i], list[i+1:]...)
	}
	return out
}

func newPicker(rng *rand.Rand, p *profile, quiet time.Duration) *picker {
	return &picker{rng: rng, p: p, skip: map[int64]bool{}, seen: map[sk]bool{}, perArtist: map[int64]int{}, maxArtist: 2, quiet: quiet}
}

// Daily is the listener's list of the day (每日推荐): made on the first ask of
// the day (China time), the same till midnight.
func (e *Engine) Daily(ctx context.Context, uid int64, n int) ([]Pick, error) {
	const size = 30
	day := time.Now().In(cst).Format("2006-01-02")
	read := func() ([]Pick, error) {
		rows, err := e.S.DB.QueryContext(ctx, `SELECT d.track_id, d.why FROM daily_picks d JOIN tracks t ON t.id=d.track_id AND t.present=1
			WHERE d.user_id=? AND d.day=? ORDER BY d.pos`, uid, day)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []Pick
		for rows.Next() {
			var p Pick
			rows.Scan(&p.ID, &p.Why)
			out = append(out, p)
		}
		return out, rows.Err()
	}
	out, err := read()
	if err != nil {
		return nil, err
	}
	if len(out) < size/2 {
		p, err := e.profile(ctx, uid)
		if err != nil {
			return nil, err
		}
		h := fnv.New64a()
		h.Write([]byte(day))
		k := newPicker(rand.New(rand.NewSource(int64(h.Sum64())^uid*7919)), p, 21*24*time.Hour)
		// yesterday's list is not today's
		rows, err := e.S.DB.QueryContext(ctx, `SELECT track_id FROM daily_picks WHERE user_id=? AND day<>?`, uid, day)
		if err == nil {
			for rows.Next() {
				var id int64
				rows.Scan(&id)
				k.skip[id] = true
			}
			rows.Close()
		}
		e.gather(ctx, k, uid, 0, size, [4]float64{0.4, 0.15, 0.32, 0.13}, 25, 1)
		list := arrange(k.rng, k.out)
		tx, err := e.S.DB.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		// keep a week, so a song does not come back the next days
		tx.ExecContext(ctx, `DELETE FROM daily_picks WHERE user_id=? AND (day=? OR day<?)`, uid, day, time.Now().In(cst).AddDate(0, 0, -7).Format("2006-01-02"))
		out = out[:0]
		for i, c := range list {
			if _, err := tx.ExecContext(ctx, `INSERT INTO daily_picks(user_id, day, pos, track_id, why) VALUES(?,?,?,?,?)`, uid, day, i, c.id, trimWhy(c.why)); err != nil {
				return nil, err
			}
			out = append(out, Pick{c.id, trimWhy(c.why)})
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// Radio is the next stretch of the endless radio (随心听): the listener's
// artists, old favourites, discoveries and what others play, never what it
// gave in the last few hundred songs. With a seed artist (or track) it
// stays around that artist.
func (e *Engine) Radio(ctx context.Context, uid, seedArtist, seedTrack int64, n int) ([]int64, error) {
	if n <= 0 {
		n = 10
	}
	p, err := e.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	if seedTrack > 0 && seedArtist == 0 {
		e.S.DB.QueryRowContext(ctx, `SELECT COALESCE(artist_id,0) FROM tracks WHERE id=?`, seedTrack).Scan(&seedArtist)
	}
	k := newPicker(rand.New(rand.NewSource(time.Now().UnixNano())), p, 36*time.Hour)
	e.mu.Lock()
	for _, id := range e.served[uid] {
		k.skip[id] = true
	}
	e.mu.Unlock()
	if seedTrack > 0 {
		k.skip[seedTrack] = true
	}
	shares := [4]float64{0.42, 0.12, 0.34, 0.12}
	if seedArtist > 0 {
		shares = [4]float64{0.4, 0.08, 0.46, 0.06}
	}
	// deeper into each artist than the daily list, and less tied to the top hits
	e.gather(ctx, k, uid, seedArtist, n, shares, 60, 0.6)
	list := arrange(k.rng, k.out)
	ids := make([]int64, len(list))
	for i, c := range list {
		ids[i] = c.id
	}
	e.mu.Lock()
	s := append(e.served[uid], ids...)
	if len(s) > 400 {
		s = s[len(s)-400:]
	}
	e.served[uid] = s
	e.mu.Unlock()
	return ids, nil
}

// Top lists an artist's best known songs.
func (e *Engine) Top(ctx context.Context, artist int64, n int) []int64 {
	list := e.artistSongs(ctx, artist, n)
	ids := make([]int64, len(list))
	for i, s := range list {
		ids[i] = s.id
	}
	return ids
}

// Popular draws n known songs at random, the listener's kind of music and
// the better known likelier: what "play something" should give.
func (e *Engine) Popular(ctx context.Context, uid int64, n int) ([]int64, error) {
	p, err := e.profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	rows, err := e.S.DB.QueryContext(ctx, `SELECT p.track_id, p.artist_id, p.song, p.pop, a.region FROM track_pop p
		JOIN artists a ON a.id=p.artist_id JOIN tracks t ON t.id=p.track_id AND t.present=1 WHERE p.pop >= 5`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cands []song
	var ws []float64
	for rows.Next() {
		var s song
		var region string
		rows.Scan(&s.id, &s.artist, &s.key, &s.pop, &region)
		w := math.Pow(s.pop, 1.5) * (0.05 + p.regions[region])
		if a := p.affinity[s.artist]; a > 0 {
			w *= 1 + math.Min(a, 6)/2
		}
		cands, ws = append(cands, s), append(ws, w)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	k := newPicker(rng, p, 0)
	k.maxArtist = max(2, n/15)
	for _, i := range sample(rng, ws, n*2) {
		if len(k.out) >= n {
			break
		}
		if k.ok(cands[i]) {
			k.take(cands[i], "", partTrending)
		}
	}
	rng.Shuffle(len(k.out), func(i, j int) { k.out[i], k.out[j] = k.out[j], k.out[i] })
	ids := make([]int64, len(k.out))
	for i, c := range k.out {
		ids[i] = c.id
	}
	return ids, nil
}
