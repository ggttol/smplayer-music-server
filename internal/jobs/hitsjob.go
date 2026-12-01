package jobs

import (
	"context"
	"strings"
	"time"

	"smplayer/internal/artistimg"
	"smplayer/internal/catalog"
	"smplayer/internal/store"
)

// HitsJob fetches each artist's NetEase top songs and other names
// (translations, aliases; for search) — no 115 traffic, one request a
// second, most-listened artists first.
type HitsJob struct {
	S      *store.Store
	Finder *artistimg.Finder
}

func (j *HitsJob) Name() string  { return "hits" }
func (j *HitsJob) Title() string { return "热门歌曲" }

func (j *HitsJob) Pending(ctx context.Context) int {
	if j.Finder == nil {
		return 0
	}
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM artists WHERE present=1 AND netease_id IS NOT NULL AND (hits_at IS NULL OR aliases_at IS NULL)`).Scan(&n)
	return n
}

func (j *HitsJob) Step(ctx context.Context, st *Status) (bool, error) {
	if j.Finder == nil {
		return false, nil
	}
	rows, err := j.S.DB.QueryContext(ctx, `SELECT id, name, netease_id, hits_at IS NULL, aliases_at IS NULL FROM artists
		WHERE present=1 AND netease_id IS NOT NULL AND (hits_at IS NULL OR aliases_at IS NULL)
		ORDER BY n_tracks DESC, id LIMIT 20`)
	if err != nil {
		return false, err
	}
	type item struct {
		id, nid       int64
		name          string
		hits, aliases bool
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.name, &it.nid, &it.hits, &it.aliases)
		items = append(items, it)
	}
	rows.Close()
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
			return nil
		}
	}
	for _, it := range items {
		st.setItem(it.name)
		if it.hits {
			if err := wait(); err != nil {
				return false, err
			}
			titles, err := j.Finder.NeteaseTopSongs(ctx, it.nid)
			if err != nil {
				st.addFailed(err)
				return true, err
			}
			tx, err := j.S.DB.BeginTx(ctx, nil)
			if err != nil {
				return false, err
			}
			tx.ExecContext(ctx, `DELETE FROM artist_hits WHERE artist_id=?`, it.id)
			for i, t := range titles {
				tx.ExecContext(ctx, `INSERT INTO artist_hits(artist_id, rank, title, pop, year) VALUES(?,?,?,?,?)`, it.id, i+1, t.Name, t.Pop, t.Year)
			}
			tx.ExecContext(ctx, `UPDATE artists SET hits_at=? WHERE id=?`, store.Now(), it.id)
			if err := tx.Commit(); err != nil {
				return false, err
			}
		}
		if it.aliases {
			if err := wait(); err != nil {
				return false, err
			}
			names, err := j.Finder.NeteaseNames(ctx, it.nid)
			if err != nil {
				st.addFailed(err)
				return true, err
			}
			if err := j.setAliases(ctx, it.id, it.name, names); err != nil {
				return false, err
			}
		}
		st.addDone()
	}
	return len(items) > 0, nil
}

// setAliases stores the names and updates the artist's search row at once
// (album and song rows pick them up at the next import).
func (j *HitsJob) setAliases(ctx context.Context, id int64, name string, names []string) error {
	tx, err := j.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE artists SET aliases=?, aliases_at=? WHERE id=?`, strings.Join(names, "\n"), store.Now(), id); err != nil {
		return err
	}
	if err := catalog.UpdateArtistSearch(ctx, tx, id, name, names); err != nil {
		return err
	}
	return tx.Commit()
}
