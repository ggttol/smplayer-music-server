package library

import (
	"context"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"time"

	"smplayer/internal/beat"
	"smplayer/internal/mixes"
)

// MinMixSongs: a curated playlist with fewer songs in the library is not
// worth showing.
const MinMixSongs = 15

// MixInfo is a curated playlist (jobs.MixJob) as listed to users.
type MixInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Running  bool   `json:"running"`
	NTracks  int    `json:"n_tracks"`
	// public NetEase playlists it was gathered from
	Playlists int    `json:"playlists"`
	Updated   string `json:"updated"`
	// the top song, whose cover stands for the list
	CoverTrack int64 `json:"cover_track,omitempty"`
}

// Mixes lists the curated playlists that have enough songs, in category
// order.
func (l *Lib) Mixes(ctx context.Context) ([]MixInfo, error) {
	got := map[string]MixInfo{}
	rows, err := l.S.DB.QueryContext(ctx, `SELECT m.id, m.updated_at, m.playlists,
		(SELECT count(*) FROM mix_tracks mt JOIN tracks t ON t.id=mt.track_id AND t.present=1 WHERE mt.mix=m.id),
		COALESCE((SELECT mt.track_id FROM mix_tracks mt JOIN tracks t ON t.id=mt.track_id AND t.present=1
			WHERE mt.mix=m.id ORDER BY mt.score DESC, mt.track_id LIMIT 1), 0)
		FROM mixes m`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i MixInfo
		rows.Scan(&i.ID, &i.Updated, &i.Playlists, &i.NTracks, &i.CoverTrack)
		got[i.ID] = i
	}
	rows.Close()
	out := []MixInfo{}
	for _, c := range mixes.Categories {
		for _, m := range mixes.All {
			i, ok := got[m.ID]
			if m.Category != c || !ok || i.NTracks < MinMixSongs {
				continue
			}
			i.Name, i.Category, i.Running = m.Name, m.Category, m.Running
			out = append(out, i)
		}
	}
	return out, rows.Err()
}

// MixTrackIDs picks songs from a curated playlist: by default the most shared
// songs first, among equally shared ones the better known (track_pop) and
// the user's own, in an order that drifts from day to day and lets no
// artist fill the top; shuffle mixes them, the more shared and the user's own
// (played, starred, in a playlist) more likely early. For a running mix and
// a cadence, songs whose tempo (measured on the phones) cannot be stretched
// onto it within beat.MaxStretch are left out and songs that fit come
// earlier; songs not measured yet stay in. One version per artist and title.
func (l *Lib) MixTrackIDs(ctx context.Context, uid int64, m *mixes.Mix, cadence float64, shuffle bool, n int) ([]int64, error) {
	if !m.Running {
		cadence = 0
	}
	shuffle = shuffle || cadence > 0
	rows, err := l.S.DB.QueryContext(ctx, `SELECT t.id, rt.score, t.bpm_state, COALESCE(t.bpm,0), COALESCE(t.artist_id,0), t.title,
		COALESCE((SELECT max(tp.pop) FROM track_pop tp WHERE tp.track_id=t.id), 0),
		EXISTS(SELECT 1 FROM plays p WHERE p.track_id=t.id AND p.user_id=?1)
		OR EXISTS(SELECT 1 FROM favorites fv WHERE fv.kind='track' AND fv.ref_id=t.id AND fv.user_id=?1)
		OR EXISTS(SELECT 1 FROM playlist_tracks pt JOIN playlists pl ON pl.id=pt.playlist_id WHERE pt.track_id=t.id AND pl.user_id=?1)
		FROM mix_tracks rt JOIN tracks t ON t.id=rt.track_id
		WHERE rt.mix=?2 AND t.present=1`, uid, m.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type cand struct {
		id, artist int64
		key        float64
	}
	day := time.Now().In(time.FixedZone("CST", 8*3600)).YearDay()
	best := map[string]cand{}
	for rows.Next() {
		var id, artist int64
		var score, bpm, pop float64
		var state int
		var title string
		var own bool
		if rows.Scan(&id, &score, &state, &bpm, &artist, &title, &pop, &own) != nil {
			continue
		}
		w := score
		if own {
			w *= 3
		}
		if cadence > 0 {
			switch {
			case state == 3:
				continue // no steady beat
			case state == 1:
				if _, ok := beat.Fit(bpm, cadence); !ok {
					continue
				}
				w *= 2
			}
		}
		// weighted shuffle (Efraimidis–Spirakis): larger key comes first;
		// without shuffling the most shared songs come first
		// without shuffling: by how many playlists share the song, then how
		// well known it is, the user's own a little ahead, and a nudge that
		// changes with the day so the list does not open the same for weeks
		nudge := float64((uint64(id)*2654435761+uint64(day)*40503)%1000) / 1000 // 0 … 1
		key := score*(1+math.Min(pop, 12)/20)*(0.85+0.3*nudge) + 1/float64(id+1)
		if own {
			key *= 1.15
		}
		if shuffle {
			key = math.Pow(rand.Float64(), 1/w)
		}
		c := cand{id, artist, key}
		k := strconv.FormatInt(artist, 10) + "\x00" + title
		if old, ok := best[k]; !ok || c.key > old.key {
			best[k] = c
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	list := make([]cand, 0, len(best))
	for _, c := range best {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].key > list[j].key })
	// no more than three songs of an artist before everyone else has had a turn
	if !shuffle {
		per := map[int64]int{}
		var first, later []cand
		for _, c := range list {
			if per[c.artist]++; per[c.artist] <= 3 || c.artist == 0 {
				first = append(first, c)
			} else {
				later = append(later, c)
			}
		}
		list = append(first, later...)
	}
	if len(list) > n {
		list = list[:n]
	}
	ids := make([]int64, len(list))
	for i, c := range list {
		ids[i] = c.id
	}
	return ids, nil
}

// MixSource is a public NetEase playlist a curated playlist was gathered from.
type MixSource struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Plays int64  `json:"plays"`
}

// MixSources lists where a curated playlist was gathered from, most played
// first.
func (l *Lib) MixSources(ctx context.Context, id string) ([]MixSource, error) {
	rows, err := l.S.DB.QueryContext(ctx, `SELECT playlist_id, name, plays FROM mix_sources WHERE mix=? ORDER BY plays DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MixSource{}
	for rows.Next() {
		var s MixSource
		rows.Scan(&s.ID, &s.Name, &s.Plays)
		out = append(out, s)
	}
	return out, rows.Err()
}
