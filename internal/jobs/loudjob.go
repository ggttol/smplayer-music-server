package jobs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// LoudnessJob measures tracks people have played, starred or put in a
// playlist with ffmpeg's EBU R128 filter, so players can even out the volume:
// ReplayGain 2.0 track gain against -18 LUFS plus the sample peak. Only what
// is listened to gets measured. On remote storage it waits while anyone listens.
type LoudnessJob struct {
	S      *store.Store
	Src    storage.Source
	FFmpeg string
	tries  retries
}

func (j *LoudnessJob) Name() string  { return "loudness" }
func (j *LoudnessJob) Title() string { return "音量均衡" }

const loudWanted = `t.present=1 AND t.gain_state=0 AND (EXISTS(SELECT 1 FROM plays p WHERE p.track_id=t.id)
	OR EXISTS(SELECT 1 FROM favorites fv WHERE fv.kind='track' AND fv.ref_id=t.id)
	OR EXISTS(SELECT 1 FROM playlist_tracks pt WHERE pt.track_id=t.id))`

func (j *LoudnessJob) Pending(ctx context.Context) int {
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM tracks t WHERE `+loudWanted).Scan(&n)
	return n
}

func (j *LoudnessJob) Step(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT t.id, f.path, t.start_ms, t.end_ms FROM tracks t JOIN files f ON f.fid=t.fid
		WHERE f.present=1 AND `+loudWanted+`
		ORDER BY (SELECT max(p.played_at) FROM plays p WHERE p.track_id=t.id) DESC, t.id LIMIT 20`)
	if err != nil {
		return false, err
	}
	type item struct {
		id         int64
		path       string
		start, end int64
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.path, &it.start, &it.end)
		items = append(items, it)
	}
	rows.Close()
	for _, it := range items {
		// listening first: wait until nobody has played for 90 seconds (no-op for local)
		for j.Src.Playing(90*time.Second) && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
		if err := j.Src.Pace(ctx); err != nil {
			return false, err
		}
		st.setItem(it.path)
		gain, peak, err := j.measure(ctx, it.path, it.start, it.end)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return false, err
			}
			st.addFailed(err)
			st.LastErr = trim(err.Error(), 300)
			if !j.tries.fail(strconv.FormatInt(it.id, 10)) {
				return false, err // maybe passing: retry after the runner's backoff
			}
			j.S.DB.ExecContext(ctx, `UPDATE tracks SET gain_state=2 WHERE id=?`, it.id)
			continue
		}
		j.tries.ok(strconv.FormatInt(it.id, 10))
		if _, err := j.S.DB.ExecContext(ctx, `UPDATE tracks SET gain_db=?, peak=?, gain_state=1 WHERE id=?`, gain, peak, it.id); err != nil {
			return false, err
		}
		st.addDone()
	}
	return len(items) > 0, nil
}

var (
	reLoudI    = regexp.MustCompile(`(?m)^\s*I:\s*(-?[\d.]+|-inf) LUFS`)
	reLoudPeak = regexp.MustCompile(`(?m)^\s*Peak:\s*(-?[\d.]+|-inf) dBFS`)
)

// measure returns the ReplayGain 2.0 gain (dB) and the linear sample peak of
// path, or of the CUE segment [startMs, endMs) when startMs/endMs are set.
func (j *LoudnessJob) measure(ctx context.Context, path string, startMs, endMs int64) (float64, float64, error) {
	u, err := j.Src.Input(path)
	if err != nil {
		return 0, 0, err
	}
	args := []string{"-nostdin", "-hide_banner", "-nostats"}
	if startMs > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", float64(startMs)/1000))
	}
	if endMs > startMs {
		args = append(args, "-t", fmt.Sprintf("%.3f", float64(endMs-startMs)/1000))
	}
	args = append(args, "-i", u, "-map", "0:a:0", "-af", "ebur128=peak=sample:framelog=verbose", "-f", "null", "-")
	cctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(cctx, j.FFmpeg, args...).CombinedOutput()
	if ctx.Err() != nil {
		return 0, 0, ctx.Err()
	}
	if err != nil {
		return 0, 0, fmt.Errorf("ffmpeg: %v: %s", err, tail(out, 300))
	}
	return parseLoudness(out)
}

func parseLoudness(out []byte) (float64, float64, error) {
	is, ps := reLoudI.FindAllSubmatch(out, -1), reLoudPeak.FindAllSubmatch(out, -1)
	if len(is) == 0 || len(ps) == 0 {
		return 0, 0, fmt.Errorf("no ebur128 summary: %s", tail(out, 300))
	}
	lufs, err := strconv.ParseFloat(string(is[len(is)-1][1]), 64)
	if err != nil || lufs < -70 {
		return 0, 0, fmt.Errorf("silent or unmeasurable (%s LUFS)", is[len(is)-1][1])
	}
	peak := 0.0
	if db, err := strconv.ParseFloat(string(ps[len(ps)-1][1]), 64); err == nil {
		peak = math.Pow(10, db/20)
	}
	gain := math.Max(-24, math.Min(24, -18-lufs))
	return math.Round(gain*100) / 100, math.Round(peak*10000) / 10000, nil
}

func tail(b []byte, n int) string {
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return string(b)
}
