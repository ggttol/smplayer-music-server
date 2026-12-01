// Package storage abstracts where music files are stored (local read-only
// music directories or CloudDrive2) behind a small interface so playback,
// artwork and background jobs stay storage-agnostic.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ErrRemote is returned by OpenLocal when the storage backend is remote (HTTP)
// rather than local files on disk.
var ErrRemote = errors.New("storage: remote backend")

// ErrPathEscape is returned when a relative path tries to escape music_dirs
// (via "..", absolute paths, symlinks, or invalid root indexes).
var ErrPathEscape = errors.New("storage: path outside music directories")

// HTTPStatusError is returned by remote Read calls on non-200 HTTP responses,
// preserving the exact HTTP status code for callers (e.g. 404 cover miss).
type HTTPStatusError struct {
	Code int
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("http %d", e.Code)
}

// LocalFile is a read-only local file opened for direct HTTP Range serving.
type LocalFile interface {
	io.ReadSeekCloser
	Stat() (os.FileInfo, error)
}

// Source abstracts a read-only music storage backend.
type Source interface {
	// Mode returns "local" or "cd2".
	Mode() string
	// Ready reports whether media files can currently be accessed.
	Ready() bool
	// Pace waits for the shared batch rate-limit clock (no-op for local).
	Pace(ctx context.Context) error
	// Hold marks an active foreground playback connection; returns a release func.
	Hold() func()
	// Playing reports whether a foreground playback connection is active or recently closed.
	Playing(grace time.Duration) bool
	// Input resolves rel to an ffmpeg/ffprobe input target (local absolute path or HTTP URL).
	Input(rel string) (string, error)
	// Read reads up to limit bytes of a small file (cover, .cue, .lrc).
	// When paced is true, honours Pace() before reading.
	// Returns os.ErrNotExist when the file definitely does not exist.
	Read(ctx context.Context, rel string, limit int64, paced bool) ([]byte, error)
	// OpenLocal opens rel directly on disk when backed by local storage.
	// Remote backends return ErrRemote.
	OpenLocal(rel string) (LocalFile, error)
	// FetchRange fetches a byte range (or whole file) from a remote backend.
	// Local backends return errors.ErrUnsupported.
	FetchRange(ctx context.Context, method, rel, rangeHdr, ifRange string) (*http.Response, error)
}

// IsHTTP reports whether an Input() target is an HTTP(S) URL.
func IsHTTP(target string) bool {
	return strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
}
