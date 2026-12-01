// Package stream serves audio/video from local directories or CloudDrive2:
// browser-playable whole files are served with Range support; everything else
// (APE, DSD, DTS, CUE segments, lower bitrates) is transcoded by ffmpeg into
// an on-disk cache that is streamed while it grows and served with Range once
// complete.
package stream

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"smplayer/internal/catalog"
	"smplayer/internal/storage"
)

// Source describes what to play.
type Source struct {
	Key      string // track key, cache identity
	Path     string // path relative to the CD2 music root
	Ext      string
	StartMs  int64
	EndMs    int64 // 0 = to end of file
	Duration int64 // ms, 0 if unknown
	Video    bool
}

// Quality levels exposed to clients.
const (
	QOrig     = "orig"     // untouched when the browser can play it
	QLossless = "lossless" // FLAC (or the original lossy file)
	QHigh     = "high"     // MP3 320k
	QLow      = "low"      // MP3 128k
)

type plan struct {
	direct bool
	mime   string
	ext    string
	args   []string // ffmpeg output codec args
}

func (s Source) whole() bool { return s.StartMs == 0 && s.EndMs == 0 }

// OrigOutput is what Serve sends for q=orig (Subsonic format=raw / download):
// the file's own extension when it is passed through untouched, otherwise
// the transcoder's output format. segment marks a CUE track.
func OrigOutput(ext string, segment bool) (out string, direct bool) {
	src := Source{Ext: ext}
	if segment {
		src.EndMs = 1
	}
	p := choose(src, QOrig)
	if p.direct {
		return strings.ToLower(ext), true
	}
	return p.ext, false
}

func choose(src Source, q string) plan {
	ext := strings.ToLower(src.Ext)
	if src.Video {
		if m, ok := catalog.DirectMIME(ext); ok && src.whole() && (ext == "mp4" || ext == "m4v" || ext == "webm") {
			return plan{direct: true, mime: m}
		}
		return plan{mime: "video/mp4", ext: "mp4", args: []string{
			"-map", "0:v:0?", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
			"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "192k", "-ac", "2",
			"-movflags", "frag_keyframe+empty_moov+default_base_moof", "-f", "mp4"}}
	}
	// DTS is decoded to PCM anyway; keep it lossless as FLAC
	lossless := catalog.IsLossless(ext) || ext == "dts"
	mp3 := func(br string) plan {
		return plan{mime: "audio/mpeg", ext: "mp3", args: []string{"-map", "0:a:0", "-vn", "-ac", "2",
			"-c:a", "libmp3lame", "-b:a", br, "-f", "mp3"}}
	}
	flac := func() plan {
		a := []string{"-map", "0:a:0", "-vn", "-c:a", "flac", "-compression_level", "5"}
		switch ext {
		case "dsf", "dff":
			a = append(a, "-ar", "88200", "-sample_fmt", "s32", "-bits_per_raw_sample", "24")
		case "dts":
			a = append(a, "-ac", "2")
		}
		return plan{mime: "audio/flac", ext: "flac", args: append(a, "-f", "flac")}
	}
	m, playable := catalog.DirectMIME(ext)
	if ext == "wav" && q != QOrig {
		playable = false // WAV is only worth its size when explicitly asked for
	}
	switch q {
	case QLow:
		if ext == "mp3" && src.whole() {
			return plan{direct: true, mime: m} // never upsample a lossy file into a bigger one
		}
		return mp3("128k")
	case QHigh:
		if !lossless && playable && src.whole() {
			return plan{direct: true, mime: m}
		}
		return mp3("320k")
	default: // orig, lossless
		if playable && src.whole() {
			return plan{direct: true, mime: m}
		}
		if lossless {
			return flac()
		}
		return mp3("320k")
	}
}

type Streamer struct {
	evictMu  sync.Mutex // one cache eviction at a time
	Src      storage.Source
	FFmpeg   string
	Dir      string
	MaxBytes int64
	Log      *slog.Logger

	mu   sync.Mutex
	jobs map[string]*job
	sem  chan struct{} // concurrent transcodes
}

func New(src storage.Source, ffmpeg, dir string, maxGB int, log *slog.Logger) *Streamer {
	return &Streamer{Src: src, FFmpeg: ffmpeg, Dir: dir, MaxBytes: int64(maxGB) << 30, Log: log,
		jobs: map[string]*job{}, sem: make(chan struct{}, 6)}
}

type job struct {
	part, final string
	done        chan struct{}
	err         error
	mu          sync.Mutex
	size        int64
}

func (s *Streamer) cachePath(key, q, ext string) string {
	h := sha1.Sum([]byte(key + "|" + q))
	name := hex.EncodeToString(h[:])
	return filepath.Join(s.Dir, name[:2], name+"."+ext)
}

// Serve writes the stream for src at quality q. Query t (seconds) starts the
// stream at an offset (seeking before the full transcode is cached); every
// variant is cached under its own key.
//
// While a transcode is still running, open-ended requests ("Range: bytes=0-"
// or none, as Chrome and Firefox send) get the growing file progressively.
// Bounded ranges ("bytes=0-1", Safari's first probe) cannot be answered
// without the final size, so those wait for the transcode to finish and are
// then served with full Range support.
func (s *Streamer) Serve(w http.ResponseWriter, r *http.Request, src Source, q string) {
	// Parse the offset before choosing: a stream that starts mid-song is no longer
	// the whole file, so it is transcoded from there (-ss) instead of passed through
	// from 0:00 while the page shows the offset.
	key := src.Key
	if t, _ := strconv.ParseFloat(r.URL.Query().Get("t"), 64); t > 0.5 {
		src.StartMs += int64(t * 1000)
		if src.EndMs > 0 && src.StartMs >= src.EndMs {
			http.Error(w, "offset beyond end", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		key = fmt.Sprintf("%s@%d", key, int64(t*10))
	}
	p := choose(src, q)
	if p.direct {
		f, err := s.Src.OpenLocal(src.Path)
		if err == nil {
			defer f.Close()
			if r.URL.Query().Get("prefetch") == "1" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			s.serveLocal(w, r, f, src, p.mime, true)
			return
		}
		if !errors.Is(err, storage.ErrRemote) {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, storage.ErrPathEscape) {
				http.Error(w, "not found", http.StatusNotFound)
			} else {
				http.Error(w, "storage error", http.StatusBadGateway)
			}
			return
		}
		if r.URL.Query().Get("prefetch") == "1" {
			if !src.Video {
				go s.FetchHead(src)
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if s.serveHead(w, r, src, p.mime) {
			return
		}
		s.proxy(w, r, src, p.mime)
		return
	}
	cacheKey := s.localCacheKey(key, src.Path)
	final := s.cachePath(cacheKey, q, p.ext)
	if s.serveFile(w, r, final, p.mime) {
		return
	}
	j := s.start(cacheKey, src, p, final)
	if r.URL.Query().Get("prefetch") == "1" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if boundedRange(r) {
		select {
		case <-j.done:
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Minute):
			http.Error(w, "transcode timeout", http.StatusGatewayTimeout)
			return
		}
		if j.err != nil || !s.serveFile(w, r, final, p.mime) {
			http.Error(w, "transcode failed", http.StatusBadGateway)
		}
		return
	}
	s.tail(w, r, j, p.mime)
}

func boundedRange(r *http.Request) bool {
	h := strings.TrimSpace(r.Header.Get("Range"))
	return strings.HasPrefix(h, "bytes=") && !strings.HasSuffix(h, "-")
}

func (s *Streamer) serveFile(w http.ResponseWriter, r *http.Request, path, mime string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() == 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	now := time.Now()
	os.Chtimes(path, now, now)
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", fi.ModTime(), f)
	return true
}

// Prefetch fills the cache for src without a client attached.
func (s *Streamer) Prefetch(src Source, q string) {
	p := choose(src, q)
	if p.direct {
		return
	}
	cacheKey := s.localCacheKey(src.Key, src.Path)
	final := s.cachePath(cacheKey, q, p.ext)
	if _, err := os.Stat(final); err == nil {
		return
	}
	s.start(cacheKey, src, p, final)
}

// localCacheKey includes the local file's size and mtime so replacing a local
// file in place (same track key) immediately invalidates stale transcode caches.
// In CD2 mode it returns key unchanged.
func (s *Streamer) localCacheKey(key, relPath string) string {
	if s.Src == nil || s.Src.Mode() != "local" {
		return key
	}
	f, err := s.Src.OpenLocal(relPath)
	if err != nil {
		return key
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return key
	}
	return fmt.Sprintf("%s#%d:%d", key, fi.Size(), fi.ModTime().UnixNano())
}

func (s *Streamer) serveLocal(w http.ResponseWriter, r *http.Request, f storage.LocalFile, src Source, mime string, patchFlac bool) {
	fi, err := f.Stat()
	if err != nil {
		http.Error(w, "storage error", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Accept-Ranges", "bytes")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	var rs io.ReadSeeker = f
	if patchFlac && strings.EqualFold(src.Ext, "flac") {
		rs = newFlacFixSeeker(f, src.Key, fi.Size(), fi.ModTime())
	}
	http.ServeContent(w, r, "", fi.ModTime(), rs)
}

func (s *Streamer) inputArgs(src Source) ([]string, error) {
	u, err := s.Src.Input(src.Path)
	if err != nil {
		return nil, err
	}
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if storage.IsHTTP(u) {
		a = append(a, "-reconnect", "1", "-reconnect_on_network_error", "1", "-reconnect_delay_max", "4")
	}
	if src.StartMs > 0 {
		a = append(a, "-ss", ms(src.StartMs))
	}
	a = append(a, "-i", u)
	if src.EndMs > 0 {
		a = append(a, "-t", ms(src.EndMs-src.StartMs))
	}
	return a, nil
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Size() > 0
}

func ms(v int64) string { return strconv.FormatFloat(float64(v)/1000, 'f', 3, 64) }

func (s *Streamer) start(key string, src Source, p plan, final string) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jobs[final]; ok {
		return j
	}
	j := &job{part: final + ".part", final: final, done: make(chan struct{})}
	s.jobs[final] = j
	go func() {
		s.sem <- struct{}{}
		defer func() { <-s.sem }()
		j.err = s.run(src, p, j)
		if j.err != nil && s.Log != nil {
			s.Log.Warn("transcode failed", "key", key, "err", j.err)
		}
		close(j.done)
		s.mu.Lock()
		delete(s.jobs, final)
		s.mu.Unlock()
	}()
	return j
}

func (s *Streamer) run(src Source, p plan, j *job) error {
	in, err := s.inputArgs(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(j.final), 0o750); err != nil {
		return err
	}
	os.Remove(j.part)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if storage.IsHTTP(in[len(in)-1]) || (len(in) > 2 && storage.IsHTTP(in[len(in)-3])) {
		defer s.Src.Hold()()
	}
	args := append(append(in, p.args...), "-y", j.part)
	cmd := exec.CommandContext(ctx, s.FFmpeg, args...)
	var stderr strings.Builder
	cmd.Stderr = &limitWriter{w: &stderr, n: 4096}
	if err := cmd.Run(); err != nil {
		os.Remove(j.part)
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if fi, err := os.Stat(j.part); err != nil || fi.Size() == 0 {
		os.Remove(j.part)
		return errors.New("ffmpeg produced no output")
	}
	if err := os.Rename(j.part, j.final); err != nil {
		return err
	}
	go s.evict()
	return nil
}

// tail streams a growing .part file until the job finishes.
func (s *Streamer) tail(w http.ResponseWriter, r *http.Request, j *job, mime string) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-store")
	var f *os.File
	deadline := time.Now().Add(60 * time.Second)
	for f == nil {
		var err error
		if f, err = os.Open(j.part); err == nil {
			break
		}
		select {
		case <-j.done:
			if j.err != nil {
				http.Error(w, "transcode failed", http.StatusBadGateway)
				return
			}
			// finished before we attached: serve the complete file
			if ff, err := os.Open(j.final); err == nil {
				defer ff.Close()
				fi, _ := ff.Stat()
				http.ServeContent(w, r, "", fi.ModTime(), ff)
				return
			}
			http.Error(w, "missing output", http.StatusBadGateway)
			return
		case <-r.Context().Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			http.Error(w, "transcode timeout", http.StatusGatewayTimeout)
			return
		}
	}
	defer f.Close()
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 64<<10)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			continue
		}
		if err != nil && err != io.EOF {
			return
		}
		select {
		case <-j.done:
			// drain anything written after our last read (file was renamed, fd still valid)
			for {
				n, _ := f.Read(buf)
				if n == 0 {
					return
				}
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
			}
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var hopHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"}

// proxy forwards a whole file from remote storage, passing Range through.
func (s *Streamer) proxy(w http.ResponseWriter, r *http.Request, src Source, mime string) {
	if !s.Src.Ready() {
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return
	}
	release := s.Src.Hold()
	defer release()
	rng, ifRng := r.Header.Get("Range"), r.Header.Get("If-Range")
	resp, err := s.Src.FetchRange(r.Context(), r.Method, src.Path, rng, ifRng)
	if err == nil && r.Method == http.MethodGet && (resp.StatusCode == http.StatusForbidden || resp.StatusCode >= 500) {
		// Upstream refuses a connection now and then (per-account limit): try once more.
		resp.Body.Close()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		resp, err = s.Src.FetchRange(r.Context(), r.Method, src.Path, rng, ifRng)
	}
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, "storage error", http.StatusBadGateway)
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		http.Error(w, fmt.Sprintf("storage status %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	for _, h := range hopHeaders {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	var body io.Reader = resp.Body
	if strings.EqualFold(src.Ext, "flac") {
		if start, ok := bodyStart(resp); ok {
			body = newFlacFix(resp.Body, src.Key, start)
		}
	}
	buf := make([]byte, 128<<10)
	io.CopyBuffer(w, body, buf)
}

// bodyStart is the file offset a storage response body begins at.
func bodyStart(resp *http.Response) (int64, bool) {
	switch resp.StatusCode {
	case http.StatusOK:
		return 0, true
	case http.StatusPartialContent:
		var a, b, n int64
		cr := resp.Header.Get("Content-Range")
		if _, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &a, &b, &n); err == nil {
			return a, true
		}
		if _, err := fmt.Sscanf(cr, "bytes %d-%d/*", &a, &b); err == nil {
			return a, true
		}
	}
	return 0, false
}

// evict trims the cache to MaxBytes, oldest (by mtime, refreshed on hit) first.
func (s *Streamer) evict() {
	type ent struct {
		path string
		size int64
		mod  time.Time
	}
	var all []ent
	var total int64
	if !s.evictMu.TryLock() {
		return // another eviction is already running
	}
	defer s.evictMu.Unlock()
	filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "dl" && p != s.Dir {
			return filepath.SkipDir // downloads being tagged right now
		}
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".part") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			all = append(all, ent{p, fi.Size(), fi.ModTime()})
			total += fi.Size()
		}
		return nil
	})
	limit := s.Max()
	if total <= limit {
		return
	}
	sort.Slice(all, func(i, k int) bool { return all[i].mod.Before(all[k].mod) })
	for _, e := range all {
		if total <= limit*9/10 {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}

// Max is the cache limit in bytes.
func (s *Streamer) Max() int64 { return atomic.LoadInt64(&s.MaxBytes) }

// SetMaxGB changes the cache limit and trims to it.
func (s *Streamer) SetMaxGB(gb int) {
	atomic.StoreInt64(&s.MaxBytes, int64(gb)<<30)
	go s.evict()
}

// Clear deletes every finished file in the cache (transcodes and the heads
// kept for the next song); files still being written are left alone. It
// returns how much was freed.
func (s *Streamer) Clear() (int64, int) {
	s.evictMu.Lock()
	defer s.evictMu.Unlock()
	var freed int64
	var n int
	filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "dl" && p != s.Dir {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || strings.HasSuffix(p, ".part") {
			return nil
		}
		if fi, err := d.Info(); err == nil && os.Remove(p) == nil {
			freed += fi.Size()
			n++
		}
		return nil
	})
	return freed, n
}

// Usage returns the cache size in bytes.
func (s *Streamer) Usage() (int64, int) {
	var total int64
	var n int
	filepath.WalkDir(s.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
				n++
			}
		}
		return nil
	})
	return total, n
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}
	q := p
	if len(q) > l.n {
		q = q[:l.n]
	}
	l.n -= len(q)
	l.w.Write(q)
	return len(p), nil
}
