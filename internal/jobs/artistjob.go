package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/artistimg"
	"smplayer/internal/store"
)

// ArtistImageJob fetches artist photos from online providers (no 115
// traffic), most-listened artists first, about one artist per 1.5 seconds.
//
// image_state: 0 pending, 1 found, 2 none, 3 refresh from NetEase only
// (keeps the current photo when NetEase has none).
type ArtistImageJob struct {
	S      *store.Store
	Art    *art.Art
	Finder *artistimg.Finder
}

func (j *ArtistImageJob) Name() string  { return "artist" }
func (j *ArtistImageJob) Title() string { return "歌手照片" }

func (j *ArtistImageJob) Pending(ctx context.Context) int {
	if j.Finder == nil {
		return 0
	}
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM artists WHERE present=1 AND image_state IN (0,3)`).Scan(&n)
	return n
}

// ArtistKey is the artwork cache key of an artist photo.
func ArtistKey(id int64) string { return fmt.Sprintf("ar%d", id) }

func (j *ArtistImageJob) Step(ctx context.Context, st *Status) (bool, error) {
	if j.Finder == nil {
		return false, nil
	}
	rows, err := j.S.DB.QueryContext(ctx, `SELECT id, name, region, COALESCE(netease_id,0), image_state, COALESCE(image_source,'') FROM artists WHERE present=1 AND image_state IN (0,3)
		ORDER BY n_tracks DESC, id LIMIT 20`)
	if err != nil {
		return false, err
	}
	type item struct {
		id, neteaseID  int64
		name, region   string
		state          int
		previousSource string
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.name, &it.region, &it.neteaseID, &it.state, &it.previousSource)
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		return false, nil
	}
	// photos come from NetEase / QQ / Deezer, not 115: no shared pacing,
	// a few artists at a time (Wikipedia keeps its own 3s spacing)
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(it item) {
			defer func() { <-sem; wg.Done() }()
			if err := j.one(ctx, st, &mu, it.id, it.neteaseID, it.name, it.region, it.state, it.previousSource); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(it)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if firstErr != nil {
		return false, firstErr
	}
	return true, nil
}

// one fetches and stores the photo of a single artist.
func (j *ArtistImageJob) one(ctx context.Context, st *Status, mu *sync.Mutex, id, neteaseID int64, name, region string, istate int, previousSource string) error {
	it := struct {
		id, neteaseID  int64
		name, region   string
		state          int
		previousSource string
	}{id, neteaseID, name, region, istate, previousSource}
	mu.Lock()
	st.setItem(it.name)
	mu.Unlock()
	state, source := 2, ""
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	var r *artistimg.Result
	var err error
	if it.neteaseID > 0 {
		r, err = j.Finder.ByNeteaseID(cctx, it.neteaseID)
	}
	if r == nil && it.state == 3 {
		r, err = j.Finder.NeteaseByName(cctx, it.name)
	} else if r == nil {
		r, err = j.Finder.Find(cctx, it.name, it.region)
	}
	transient := r == nil && err != nil
	var foundID int64 // NetEase id, kept even when NetEase has no real photo
	stock := false    // the provider only had a stock avatar
	if r != nil {
		foundID = r.ID
	}
	if r != nil {
		raw, derr := j.Finder.Download(cctx, r.URL)
		if derr == nil && artistimg.IsPlaceholder(raw) {
			// stock avatar, not a photo: try the other providers
			src := r.Source
			r, stock = nil, true
			if r2, _ := j.Finder.FindExcept(cctx, it.name, it.region, src); r2 != nil {
				r = r2
				if raw, derr = j.Finder.Download(cctx, r.URL); derr == nil && artistimg.IsPlaceholder(raw) {
					r = nil
				}
			}
		}
		if r == nil {
			// no usable photo
		} else if derr != nil && (strings.Contains(derr.Error(), "http 404") || strings.Contains(derr.Error(), "http 403")) {
			// the provider listed a photo that no longer exists: treat as none
			r = nil
		} else if derr != nil {
			// download failure (network, 429): retry later
			err, transient = derr, true
		} else if perr := j.Art.Put(ArtistKey(it.id), raw); perr == nil {
			state, source = 1, r.Source
		}
	}
	cancel()
	if transient && !errors.Is(err, context.Canceled) {
		// provider failure (network, rate limit): leave pending and back off
		mu.Lock()
		st.LastErr = it.name + ": " + err.Error()
		st.addFailed(err)
		mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(30 * time.Second):
		}
		return nil
	}
	if state == 1 {
		mu.Lock()
		st.addDone()
		mu.Unlock()
	} else if it.state == 3 && it.previousSource != "" && !(stock && j.storedIsStock(it.id)) {
		// NetEase has no photo: keep the one we already have
		state, source = 1, it.previousSource
	}
	if _, err := j.S.DB.ExecContext(ctx, `UPDATE artists SET image_state=?, image_source=?, image_at=? WHERE id=?`,
		state, source, store.Now(), it.id); err != nil {
		return err
	}
	if foundID > 0 && it.neteaseID == 0 {
		// remember the NetEase id: the hits job needs it
		if _, err := j.S.DB.ExecContext(ctx, `UPDATE artists SET netease_id=?, hits_at=NULL, aliases_at=NULL WHERE id=?`, foundID, it.id); err != nil {
			return err
		}
	}
	return nil
}

// storedIsStock reports whether the photo already stored for an artist is
// a stock avatar (or missing).
func (j *ArtistImageJob) storedIsStock(id int64) bool {
	p, ok := j.Art.Cached(ArtistKey(id), 600)
	if !ok {
		return true
	}
	raw, err := os.ReadFile(p)
	return err != nil || artistimg.IsPlaceholder(raw)
}
