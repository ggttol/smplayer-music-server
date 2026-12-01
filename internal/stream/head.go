package stream

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Head cache: the player prefetches the next song, and for files proxied
// untouched that means downloading their first few MB here. When the song
// starts, the head is sent at once while the rest is requested from CD2 in
// parallel, so the 1-3 s that 115 takes to open a file is hidden behind
// playback. Small probes inside the head (Safari's "bytes=0-1") never reach
// CD2 at all.

const (
	headBytes = 3 << 20 // ~25 s of CD-quality FLAC
	headKeep  = 72 * time.Hour
)

var (
	headMu       sync.Mutex
	headInflight = map[string]bool{}
	headSwept    time.Time
)

// head file: 8-byte big-endian total file size, then the first bytes.
func (s *Streamer) headPath(key string) string {
	h := sha1.Sum([]byte(key))
	name := hex.EncodeToString(h[:])
	return filepath.Join(s.Dir, "head", name[:2], name+".bin")
}

// FetchHead stores the first headBytes of a directly served file.
func (s *Streamer) FetchHead(src Source) {
	path := s.headPath(src.Key)
	if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) < headKeep/2 {
		return
	}
	headMu.Lock()
	if headInflight[src.Key] {
		headMu.Unlock()
		return
	}
	headInflight[src.Key] = true
	sweep := time.Since(headSwept) > time.Hour
	if sweep {
		headSwept = time.Now()
	}
	headMu.Unlock()
	defer func() {
		headMu.Lock()
		delete(headInflight, src.Key)
		headMu.Unlock()
	}()
	if sweep {
		s.sweepHeads()
	}
	if err := s.fetchHead(src, path); err != nil && s.Log != nil {
		s.Log.Debug("head prefetch failed", "path", src.Path, "err", err)
	}
}

func (s *Streamer) fetchHead(src Source, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	resp, err := s.Src.FetchRange(ctx, http.MethodGet, src.Path, fmt.Sprintf("bytes=0-%d", headBytes-1), "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var total int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var a, b int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total); err != nil || a != 0 {
			return fmt.Errorf("content-range %q", resp.Header.Get("Content-Range"))
		}
	case http.StatusOK:
		total = resp.ContentLength
	default:
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if total <= 0 {
		return errors.New("unknown size")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, headBytes))
	if err != nil {
		return err
	}
	if int64(len(data)) < min(total, headBytes) {
		return errors.New("short read")
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".part"
	buf := make([]byte, 8, 8+len(data))
	binary.BigEndian.PutUint64(buf, uint64(total))
	if err := os.WriteFile(tmp, append(buf, data...), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Streamer) sweepHeads() {
	filepath.WalkDir(filepath.Join(s.Dir, "head"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil && time.Since(fi.ModTime()) > headKeep {
				os.Remove(p)
			}
		}
		return nil
	})
}

// parseRange reads "bytes=a-" or "bytes=a-b" (no suffix or multi ranges).
func parseRange(h string, total int64) (start, end int64, ok bool) {
	if h == "" {
		return 0, total - 1, true
	}
	spec, found := strings.CutPrefix(h, "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, _ := strings.Cut(spec, "-")
	start, err := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	end = total - 1
	if b = strings.TrimSpace(b); b != "" {
		if end, err = strconv.ParseInt(b, 10, 64); err != nil || end < start {
			return 0, 0, false
		}
		end = min(end, total-1)
	}
	return start, end, true
}

// serveHead answers from the head cache when the request starts inside it.
// It reports false when the request has to go to CD2 as usual.
func (s *Streamer) serveHead(w http.ResponseWriter, r *http.Request, src Source, mime string) bool {
	if r.Method != http.MethodGet || src.Video || r.Header.Get("If-Range") != "" {
		return false
	}
	raw, err := os.ReadFile(s.headPath(src.Key))
	if err != nil || len(raw) < 9 {
		return false
	}
	total := int64(binary.BigEndian.Uint64(raw[:8]))
	head := raw[8:]
	hn := int64(len(head))
	start, end, ok := parseRange(r.Header.Get("Range"), total)
	if !ok || start >= hn {
		return false
	}
	release := s.Src.Hold()
	defer release()
	var rest io.Reader
	if end >= hn {
		up := &upstream{ready: make(chan struct{})}
		go up.open(r.Context(), s, src, hn, end)
		defer up.close()
		rest = up
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	status := http.StatusOK
	if r.Header.Get("Range") != "" {
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	}
	w.WriteHeader(status)
	var body io.Reader = bytes.NewReader(head[start:min(end+1, hn)])
	if rest != nil {
		body = io.MultiReader(body, rest)
	}
	if strings.EqualFold(src.Ext, "flac") {
		body = newFlacFix(body, src.Key, start)
	}
	buf := make([]byte, 128<<10)
	io.CopyBuffer(w, body, buf)
	return true
}

// upstream is the rest of a file after the cached head, requested as soon as
// the response starts and read once the head has been sent.
type upstream struct {
	ready chan struct{}
	body  io.ReadCloser
	err   error
}

func (u *upstream) open(ctx context.Context, s *Streamer, src Source, from, to int64) {
	defer close(u.ready)
	if !s.Src.Ready() {
		u.err = errors.New("storage unavailable")
		return
	}
	rng := fmt.Sprintf("bytes=%d-%d", from, to)
	for try := 0; try < 2; try++ {
		resp, err := s.Src.FetchRange(ctx, http.MethodGet, src.Path, rng, "")
		if err != nil {
			u.err = err
			return
		}
		var a int64
		if resp.StatusCode == http.StatusPartialContent {
			fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-", &a)
			if a == from {
				u.body = resp.Body
				return
			}
		}
		resp.Body.Close()
		u.err = fmt.Errorf("storage status %d", resp.StatusCode)
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode < 500 {
			return
		}
		select { // upstream refuses a connection now and then: try once more
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (u *upstream) Read(p []byte) (int, error) {
	<-u.ready
	if u.body == nil {
		if u.err == nil {
			u.err = io.ErrUnexpectedEOF
		}
		return 0, u.err
	}
	return u.body.Read(p)
}

func (u *upstream) close() {
	go func() {
		<-u.ready
		if u.body != nil {
			u.body.Close()
		}
	}()
}
