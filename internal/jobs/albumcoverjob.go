package jobs

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/artistimg"
	"smplayer/internal/gencover"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// AlbumCoverJob finds covers for albums without a usable picture file (none,
// or albums.cover_bad): when online metadata is enabled, searches online first,
// else extracts the picture embedded in the first track, else renders a cover.
// albums.cover_state: 0 pending, 1 found, 2 none.
type AlbumCoverJob struct {
	S      *store.Store
	Art    *art.Art
	Finder *artistimg.Finder // nil when online_metadata is disabled
	Src    storage.Source
	FFmpeg string
}

func (j *AlbumCoverJob) Name() string  { return "cover" }
func (j *AlbumCoverJob) Title() string { return "专辑封面" }

// AlbumKey is the artwork cache key of a cover found by this job.
func AlbumKey(id int64) string { return fmt.Sprintf("al%d", id) }

const coverPending = `FROM albums a LEFT JOIN artists ar ON ar.id=a.artist_id
	WHERE a.present=1 AND (a.cover_fid IS NULL OR a.cover_bad=1) AND a.cover_state=0`

func (j *AlbumCoverJob) Pending(ctx context.Context) int {
	var n int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) `+coverPending).Scan(&n)
	return n
}

func (j *AlbumCoverJob) Step(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT a.id, a.title, a.kind, COALESCE(ar.name,''), COALESCE(a.year,0), a.format, a.hires,
		COALESCE((SELECT f.path FROM files f WHERE f.album_id=a.id AND f.present=1 AND f.kind='audio'
		          AND f.ext IN ('flac','mp3','m4a','dsf','wv','ape','ogg') ORDER BY f.has_pic DESC, f.path LIMIT 1),'')
		`+coverPending+` ORDER BY a.id LIMIT 10`)
	if err != nil {
		return false, err
	}
	type item struct {
		id                        int64
		title, kind, artist, path string
		year                      int
		format                    string
		hires                     bool
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.title, &it.kind, &it.artist, &it.year, &it.format, &it.hires, &it.path)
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
		st.setItem(it.title)
		state := 2
		raw, src, err := j.find(ctx, it.title, it.kind, it.artist, it.path)
		if err != nil && !errors.Is(err, context.Canceled) {
			// provider or network failure: leave pending, back off
			st.LastErr = it.title + ": " + err.Error()
			st.addFailed(err)
			select {
			case <-ctx.Done():
			case <-time.After(30 * time.Second):
			}
			continue
		}
		if raw == nil {
			// nothing online or embedded: draw one
			badge := ""
			if strings.Contains(strings.ToUpper(it.format), "DSD") {
				badge = "DSD"
			} else if it.hires {
				badge = "Hi-Res"
			}
			raw, _ = gencover.Render(gencover.Album{Title: it.title, Artist: it.artist, Kind: it.kind, Format: badge, Year: it.year})
			src = "drawn"
		}
		if raw != nil {
			if err := j.Art.Put(AlbumKey(it.id), raw); err == nil {
				state = 1
				st.addDone()
			} else if !errors.Is(err, art.ErrNoArt) {
				return false, err // could not write the cover (disk): stay pending
			}
		}
		if _, err := j.S.DB.ExecContext(ctx, `UPDATE albums SET cover_state=?, cover_src=? WHERE id=?`, state, src, it.id); err != nil {
			return false, err
		}
		if state == 1 && it.artist != "" {
			j.S.DB.ExecContext(ctx, `UPDATE artists SET cover_album_id=? WHERE cover_album_id IS NULL AND name=?`, it.id, it.artist)
		}
	}
	return true, nil
}

// find returns cover bytes and where they came from, nil when there is
// none, or an error worth retrying.
func (j *AlbumCoverJob) find(ctx context.Context, title, kind, artist, path string) ([]byte, string, error) {
	type guess struct{ title, artist string }
	var tries []guess
	if kind == "album" && artist != "" {
		tries = append(tries, guess{title, artist})
	} else {
		// a folder without an artist often names one. NetEase must list the
		// album under that singer, so a wrong guess finds nothing.
		// "华星40经典金唱片 - 吕方 - 求妳讲清楚", "辛晓琪 - 辛晓琪精选集":
		if p := strings.Split(title, " - "); len(p) >= 2 && strings.TrimSpace(p[len(p)-2]) != "" {
			tries = append(tries, guess{strings.TrimSpace(p[len(p)-1]), strings.TrimSpace(p[len(p)-2])})
		}
		// "燃亮的火炬 蔡国权", "李克勤 Remix": a singer of this library in the title
		var name string
		if j.S.DB.QueryRowContext(ctx, `SELECT name FROM artists WHERE present=1 AND length(name)>=2 AND instr(?, name)>0
			AND name NOT IN ('群星','合辑','Various','Various Artists') ORDER BY length(name) DESC LIMIT 1`, title).Scan(&name) == nil {
			tries = append(tries, guess{title, name})
		}
	}
	if j.Finder != nil {
		for _, g := range tries {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			r, err := j.Finder.NeteaseAlbum(cctx, g.title, g.artist)
			if r != nil {
				raw, derr := j.Finder.Download(cctx, r.URL)
				err = derr
				if derr == nil {
					cancel()
					return raw, "netease", nil
				}
			}
			cancel()
			if err != nil {
				return nil, "", err
			}
		}
	}
	if path == "" || j.Src == nil {
		return nil, "", nil
	}
	if err := j.Src.Pace(ctx); err != nil {
		return nil, "", err
	}
	u, err := j.Src.Input(path)
	if err != nil {
		return nil, "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, j.FFmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-i", u, "-map", "0:v:0", "-c:v", "copy", "-frames:v", "1", "-f", "image2pipe", "pipe:1").Output()
	if err != nil || len(out) < 1024 {
		return nil, "", nil // no attached picture
	}
	return out, "embedded", nil
}
