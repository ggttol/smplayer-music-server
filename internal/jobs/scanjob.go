package jobs

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/catalog"
	"smplayer/internal/probe"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// ScanJob probes each audio file once with ffprobe for duration, format
// details, tags, embedded pictures and lyrics.
type ScanJob struct {
	S       *store.Store
	Src     storage.Source
	FFprobe string
	Workers int // files probed at once
	// IgnorePlayback: do not wait for listeners (config scan_ignore_playback)
	IgnorePlayback bool

	batches int
	live    atomic.Pointer[scanSettings] // set from the admin console while running
}

type scanSettings struct {
	workers int
	ignore  bool
}

// Configure changes how many files are probed at once and whether the scan
// goes on while someone listens; the next batch (and the wait in the current
// one) picks it up.
func (j *ScanJob) Configure(workers int, ignorePlayback bool) {
	j.live.Store(&scanSettings{workers: workers, ignore: ignorePlayback})
}

func (j *ScanJob) workers() int {
	if l := j.live.Load(); l != nil {
		return l.workers
	}
	return j.Workers
}

func (j *ScanJob) ignorePlayback() bool {
	if l := j.live.Load(); l != nil {
		return l.ignore
	}
	return j.IgnorePlayback
}

func (j *ScanJob) Name() string  { return "scan" }
func (j *ScanJob) Title() string { return "音频信息扫描" }

func (j *ScanJob) Pending(ctx context.Context) int {
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE present=1 AND kind='audio' AND (scan_state=0 OR (`+retryable+`))`, retryCutoff()).Scan(&n)
	return n
}

// retryable picks files whose probe failed (115 refusals, slow first reads)
// for another try: at most 3 attempts, 30 minutes apart.
const retryable = `scan_state=2 AND scan_tries<3 AND scanned_at < ?`

func retryCutoff() string {
	return time.Now().Add(-30 * time.Minute).UTC().Format(time.RFC3339)
}

func (j *ScanJob) Step(ctx context.Context, st *Status) (bool, error) {
	// albums first (they show up in grids), CUE images before others
	rows, err := j.S.DB.QueryContext(ctx, `SELECT fid, path, ext FROM files WHERE present=1 AND kind='audio' AND (scan_state=0 OR (`+retryable+`))
		ORDER BY scan_state, ext IN ('dsf','dff','ape','dts','wma','wv','tak') DESC, album_id IS NULL, EXISTS(SELECT 1 FROM cues c WHERE c.audio_fid=files.fid) DESC, album_id, fid LIMIT 600`, retryCutoff())
	if err != nil {
		return false, err
	}
	type item struct{ fid, path, ext string }
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.fid, &it.path, &it.ext)
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		return false, nil
	}
	work := make(chan item)
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	workers := j.workers()
	if workers <= 0 {
		workers = 6
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for it := range work {
				// playback first on remote storage: wait while anyone is listening
				for !j.ignorePlayback() && j.Src.Playing(90*time.Second) && ctx.Err() == nil {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
				p, err := j.probe(ctx, it.path, it.ext)
				mu.Lock()
				st.setItem(it.path)
				mu.Unlock()
				if err != nil {
					if errors.Is(err, context.Canceled) {
						continue
					}
					mu.Lock()
					st.addFailed(err)
					mu.Unlock()
					j.S.DB.ExecContext(ctx, `UPDATE files SET scan_state=2, scan_error=?, scanned_at=?, scan_tries=scan_tries+1 WHERE fid=?`, trim(err.Error(), 500), store.Now(), it.fid)
					continue
				}
				if err := j.save(ctx, it.fid, p); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					continue
				}
				mu.Lock()
				st.addDone()
				mu.Unlock()
			}
		}(w)
	}
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		work <- it
	}
	close(work)
	wg.Wait()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if firstErr != nil {
		return false, firstErr
	}
	j.batches++
	if err := j.syncDurations(ctx); err != nil {
		return false, err
	}
	if j.batches%25 == 0 || j.Pending(ctx) == 0 {
		tx, err := j.S.DB.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		if err := catalog.Refresh(ctx, tx); err != nil {
			tx.Rollback()
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
	}
	return true, nil
}

// ProbeNow scans one file immediately (unpaced: used when a user starts
// playing a track whose duration is still unknown).
func (j *ScanJob) ProbeNow(ctx context.Context, fid string) error {
	var path, ext string
	if err := j.S.DB.QueryRowContext(ctx, `SELECT path, ext FROM files WHERE fid=? AND scan_state IN (0,2)`, fid).Scan(&path, &ext); err != nil {
		return nil // already scanned or unknown
	}
	p, err := j.probe(ctx, path, ext)
	if err != nil {
		return err
	}
	if err := j.save(ctx, fid, p); err != nil {
		return err
	}
	return j.syncDurations(ctx)
}

func (j *ScanJob) probe(ctx context.Context, rel, ext string) (*probe.Info, error) {
	u, err := j.Src.Input(rel)
	if err != nil {
		return nil, err
	}
	return probe.Audio(ctx, j.FFprobe, u, ext, rel)
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (j *ScanJob) save(ctx context.Context, fid string, p *probe.Info) error {
	artist := p.Artist
	if artist == "" {
		artist = p.AlbumArtist
	}
	_, err := j.S.DB.ExecContext(ctx, `UPDATE files SET scan_state=1, scan_error=NULL, duration_ms=?, sample_rate=?, bits=?, channels=?,
		bitrate=?, codec=?, tag_title=COALESCE(NULLIF(?,''), tag_title), tag_artist=COALESCE(NULLIF(?,''), tag_artist),
		tag_album_artist=COALESCE(NULLIF(?,''), tag_album_artist),
		tag_album=COALESCE(NULLIF(?,''), tag_album), tag_track=?, tag_disc=?, tag_year=?, has_pic=?, lyrics=NULLIF(?,''), scanned_at=?
		WHERE fid=?`,
		p.DurationMs, p.SampleRate, p.Bits, p.Channels, p.Bitrate, p.Codec, p.Title, artist, p.AlbumArtist, p.Album,
		p.Track, p.Disc, p.Year, p.HasPic, p.Lyrics, store.Now(), fid)
	return err
}

// syncDurations copies probed durations into tracks without a full rebuild.
func (j *ScanJob) syncDurations(ctx context.Context) error {
	_, err := j.S.DB.ExecContext(ctx, `UPDATE tracks SET duration_ms=(SELECT f.duration_ms FROM files f WHERE f.fid=tracks.fid)
		WHERE cue_index IS NULL AND duration_ms=0 AND present=1
		AND EXISTS(SELECT 1 FROM files f WHERE f.fid=tracks.fid AND f.duration_ms>0)`)
	if err != nil {
		return err
	}
	_, err = j.S.DB.ExecContext(ctx, `UPDATE tracks SET duration_ms=(SELECT f.duration_ms FROM files f WHERE f.fid=tracks.fid)-start_ms
		WHERE cue_index IS NOT NULL AND end_ms=0 AND duration_ms=0 AND present=1
		AND EXISTS(SELECT 1 FROM files f WHERE f.fid=tracks.fid AND f.duration_ms>tracks.start_ms)`)
	if err != nil {
		return err
	}
	_, err = j.S.DB.ExecContext(ctx, catalog.BrokenCueSQL) // file lengths are known now
	return err
}

// ArtJob warms the album cover cache at the shared batch pace, so browsing
// album grids rarely needs a live 115 fetch.
type ArtJob struct {
	S   *store.Store
	Art *art.Art
}

func (j *ArtJob) Name() string  { return "art" }
func (j *ArtJob) Title() string { return "封面预取" }

func (j *ArtJob) last(ctx context.Context) int64 {
	n, _ := strconv.ParseInt(j.S.Meta(ctx, "art_warm_last_album"), 10, 64)
	return n
}

func (j *ArtJob) Pending(ctx context.Context) int {
	var n int
	// same rows as Step (a cover_fid whose file is gone is not pending: Step could never process it)
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM albums a JOIN files f ON f.fid=a.cover_fid WHERE a.present=1 AND a.id>?`, j.last(ctx)).Scan(&n)
	return n
}

func (j *ArtJob) Step(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT a.id, f.fid, f.path FROM albums a JOIN files f ON f.fid=a.cover_fid
		WHERE a.present=1 AND a.id>? ORDER BY a.id LIMIT 20`, j.last(ctx))
	if err != nil {
		return false, err
	}
	type item struct {
		id        int64
		fid, path string
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.fid, &it.path)
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		return false, nil
	}
	for _, it := range items {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		st.setItem(it.path)
		if _, ok := j.Art.Cached(it.fid, 300); !ok {
			if _, err := j.Art.Get(ctx, it.fid, 300, it.path, nil, true); err != nil {
				if !errors.Is(err, art.ErrNoArt) {
					// cancelled or a passing failure: stop here, the cursor stays on this album for the retry
					return false, err
				}
				st.addFailed(err)
			} else {
				st.addDone()
			}
		}
		j.S.SetMeta(ctx, "art_warm_last_album", strconv.FormatInt(it.id, 10))
	}
	return true, nil
}
