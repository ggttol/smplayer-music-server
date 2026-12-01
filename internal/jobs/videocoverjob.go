package jobs

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/artistimg"
	"smplayer/internal/gencover"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// VideoCoverJob gives every MV a 16:9 thumbnail: online MV cover when enabled,
// else a frame from the video, else a designed cover. files.thumb_state: 0 pending, 1 done.
type VideoCoverJob struct {
	S      *store.Store
	Art    *art.Art
	Finder *artistimg.Finder // nil when online_metadata is disabled
	Src    storage.Source
	FFmpeg string
}

func (j *VideoCoverJob) Name() string  { return "mvcover" }
func (j *VideoCoverJob) Title() string { return "MV 封面" }

// VideoKey is the artwork cache key of an MV thumbnail.
func VideoKey(fid string) string { return "mv" + fid }

func (j *VideoCoverJob) Pending(ctx context.Context) int {
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM files WHERE kind='video' AND present=1 AND thumb_state=0`).Scan(&n)
	return n
}

var reMVTitle = regexp.MustCompile(`\s+-\s+[^-]+$`)

func (j *VideoCoverJob) Step(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT f.fid, f.path, COALESCE(NULLIF(f.cat_title,''), f.name), COALESCE(ar.name,'')
		FROM files f LEFT JOIN artists ar ON ar.id=f.artist_id WHERE f.kind='video' AND f.present=1 AND f.thumb_state=0 ORDER BY f.fid LIMIT 10`)
	if err != nil {
		return false, err
	}
	type item struct{ fid, path, title, artist string }
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.fid, &it.path, &it.title, &it.artist)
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
		title := it.title
		if i := strings.LastIndex(title, "."); i > 0 && len(title)-i <= 5 {
			title = title[:i]
		}
		if it.artist != "" {
			title = strings.TrimSpace(reMVTitle.ReplaceAllString(title, ""))
		}
		st.setItem(title)
		raw, err := j.find(ctx, title, it.artist, it.path)
		if err != nil && !errors.Is(err, context.Canceled) {
			st.LastErr = title + ": " + err.Error()
			st.addFailed(err)
			select {
			case <-ctx.Done():
			case <-time.After(30 * time.Second):
			}
			continue
		}
		if raw == nil {
			raw, _ = gencover.Render(gencover.Album{Title: title, Artist: it.artist, Kind: "mv"})
		}
		if raw != nil {
			if err := j.Art.PutWide(VideoKey(it.fid), raw); err == nil {
				st.addDone()
			} else if !errors.Is(err, art.ErrNoArt) {
				return false, err // could not write the thumbnail (disk): stay pending
			}
		}
		if _, err := j.S.DB.ExecContext(ctx, `UPDATE files SET thumb_state=1 WHERE fid=?`, it.fid); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (j *VideoCoverJob) find(ctx context.Context, title, artist, path string) ([]byte, error) {
	if artist != "" && j.Finder != nil {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		r, err := j.Finder.NeteaseMV(cctx, title, artist)
		if r != nil {
			raw, derr := j.Finder.Download(cctx, r.URL)
			cancel()
			if derr == nil {
				return raw, nil
			}
		} else {
			cancel()
			if err != nil {
				return nil, err
			}
		}
	}
	if j.Src == nil {
		return nil, nil
	}
	// a frame 15 s in (or the first one for short clips)
	if err := j.Src.Pace(ctx); err != nil {
		return nil, err
	}
	u, err := j.Src.Input(path)
	if err != nil {
		return nil, err
	}
	for _, at := range []string{"15", "0"} {
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
		if storage.IsHTTP(u) {
			args = append(args, "-rw_timeout", "30000000")
		}
		args = append(args, "-ss", at, "-i", u, "-frames:v", "1", "-vf", "scale=1280:-2", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
		out, err := exec.CommandContext(cctx, j.FFmpeg, args...).Output()
		cancel()
		if err == nil && len(out) > 4096 {
			return out, nil
		}
	}
	return nil, nil
}

var _ = fmt.Sprintf
