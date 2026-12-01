package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Local serves music files read-only from one or more configured local
// directories. Relative paths in the database are encoded as "<rootIndex>/<slash-rel>".
type Local struct {
	roots []localRoot
}

type localRoot struct {
	abs  string // cleaned absolute path as configured
	real string // symlink-resolved canonical root (refreshed if needed)
}

// NewLocal creates a Local storage source for musicDirs.
func NewLocal(musicDirs []string) (*Local, error) {
	if len(musicDirs) == 0 {
		return nil, errors.New("storage: at least one music_dir is required")
	}
	roots := make([]localRoot, 0, len(musicDirs))
	for _, d := range musicDirs {
		d = strings.TrimSpace(d)
		if d == "" {
			return nil, errors.New("storage: empty music_dir")
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			return nil, fmt.Errorf("storage: music_dir %q: %w", d, err)
		}
		abs = filepath.Clean(abs)
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			// Directory may be temporarily unmounted at startup; keep abs until accessible.
			real = abs
		}
		roots = append(roots, localRoot{abs: abs, real: filepath.Clean(real)})
	}
	return &Local{roots: roots}, nil
}

// Roots returns the cleaned absolute paths of configured music_dirs.
func (l *Local) Roots() []string {
	out := make([]string, len(l.roots))
	for i, r := range l.roots {
		out[i] = r.abs
	}
	return out
}

func (l *Local) Mode() string               { return "local" }
func (l *Local) Ready() bool                { return len(l.roots) > 0 }
func (l *Local) Pace(context.Context) error { return nil }
func (l *Local) Hold() func()               { return func() {} }
func (l *Local) Playing(time.Duration) bool { return false }

// Resolve validates rel ("<idx>/<subpath>") and returns the canonical local
// filesystem path, guaranteeing the target (after following any symlinks)
// remains strictly inside its configured music directory and is a regular file.
func (l *Local) Resolve(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) || strings.ContainsRune(rel, '\\') {
		return "", ErrPathEscape
	}
	idxStr, sub, ok := strings.Cut(rel, "/")
	if !ok || sub == "" {
		return "", ErrPathEscape
	}
	idx, err := strconv.Atoi(idxStr)
	if err != nil || idx < 0 || idx >= len(l.roots) {
		return "", ErrPathEscape
	}
	if strings.HasPrefix(sub, "/") {
		return "", ErrPathEscape
	}
	segs := strings.Split(sub, "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsRune(seg, '\\') {
			return "", ErrPathEscape
		}
	}
	root := l.roots[idx]
	realRoot, err := filepath.EvalSymlinks(root.abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", os.ErrNotExist
		}
		return "", err
	}
	realRoot = filepath.Clean(realRoot)

	cand := filepath.Join(root.abs, filepath.FromSlash(sub))
	if !WithinDir(root.abs, cand) {
		return "", ErrPathEscape
	}
	realPath, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return "", err
	}
	realPath = filepath.Clean(realPath)
	if !WithinDir(realRoot, realPath) {
		return "", ErrPathEscape
	}
	fi, err := os.Stat(realPath)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", ErrPathEscape
	}
	return realPath, nil
}

// WithinDir reports whether target is strictly inside dir (not dir itself and not escaping via ..).
func WithinDir(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// WithinOrEqualDir reports whether target is dir itself or strictly inside dir.
func WithinOrEqualDir(dir, target string) bool {
	if filepath.Clean(dir) == filepath.Clean(target) {
		return true
	}
	return WithinDir(dir, target)
}

func (l *Local) Input(rel string) (string, error) {
	return l.Resolve(rel)
}

func (l *Local) Read(ctx context.Context, rel string, limit int64, _ bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := l.Resolve(rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if limit <= 0 {
		limit = 40 << 20
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

func (l *Local) OpenLocal(rel string) (LocalFile, error) {
	p, err := l.Resolve(rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrPathEscape
	}
	return f, nil
}

func (l *Local) FetchRange(context.Context, string, string, string, string) (*http.Response, error) {
	return nil, errors.ErrUnsupported
}
