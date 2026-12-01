// Package art fetches cover images from the music storage backend, scales them
// and keeps a disk cache. Uncached remote fetches are rate limited so an album
// grid cannot burst dozens of upstream requests at once; a background job warms
// the cache at the shared batch pace.
package art

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"smplayer/internal/storage"
)

var Sizes = []int{120, 300, 600, 1200}

var ErrNoArt = errors.New("no artwork")

type Art struct {
	Src storage.Source
	Dir string

	mu      sync.Mutex
	pending map[string]*call
	tokens  chan struct{}
	localS  chan struct{}
}

type call struct {
	done chan struct{}
	err  error
}

func New(src storage.Source, dir string) *Art {
	a := &Art{Src: src, Dir: dir, pending: map[string]*call{}, tokens: make(chan struct{}, 4), localS: make(chan struct{}, 8)}
	// token bucket: 4 burst, refilled at 2/s (for remote storage)
	for i := 0; i < 4; i++ {
		a.tokens <- struct{}{}
	}
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		for range t.C {
			select {
			case a.tokens <- struct{}{}:
			default:
			}
		}
	}()
	return a
}

// Snap rounds a requested size to a cached variant.
func Snap(s int) int {
	for _, v := range Sizes {
		if s <= v {
			return v
		}
	}
	return Sizes[len(Sizes)-1]
}

// shard is the subdirectory for key (its last two characters); short keys share "_".
func shard(key string) string {
	if len(key) < 2 {
		return "_"
	}
	return key[len(key)-2:]
}

func (a *Art) path(key string, size int) string {
	return filepath.Join(a.Dir, shard(key), fmt.Sprintf("%s_%d.jpg", key, size))
}

func (a *Art) missPath(key string) string {
	return filepath.Join(a.Dir, shard(key), key+".miss")
}

func (a *Art) sigPath(key string) string {
	return filepath.Join(a.Dir, shard(key), key+".sig")
}

// Invalidate removes all cached variants, miss markers, and signatures for key.
func (a *Art) Invalidate(key string) {
	if a == nil || key == "" {
		return
	}
	for _, s := range Sizes {
		os.Remove(a.path(key, s))
	}
	os.Remove(a.missPath(key))
	os.Remove(a.sigPath(key))
}

func (a *Art) localSig(srcPath string) string {
	if a.Src == nil || a.Src.Mode() != "local" || srcPath == "" {
		return ""
	}
	f, err := a.Src.OpenLocal(srcPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())
}

func (a *Art) sigMatches(key, sig string) bool {
	if sig == "" {
		return true
	}
	raw, err := os.ReadFile(a.sigPath(key))
	return err == nil && strings.TrimSpace(string(raw)) == sig
}

// Cached reports whether the variant exists.
func (a *Art) Cached(key string, size int) (string, bool) {
	p := a.path(key, Snap(size))
	_, err := os.Stat(p)
	return p, err == nil
}

// Get returns the path of a cached JPEG for key (a file id) at size, fetching
// srcPath (relative to the music root) or using raw bytes from load when
// needed. paced=true waits on the shared CD2 clock (background jobs).
func (a *Art) Get(ctx context.Context, key string, size int, srcPath string, load func(context.Context) ([]byte, error), paced bool) (string, error) {
	size = Snap(size)
	p := a.path(key, size)
	sig := a.localSig(srcPath)
	if _, err := os.Stat(p); err == nil && a.sigMatches(key, sig) {
		return p, nil
	}
	if fi, err := os.Stat(a.missPath(key)); err == nil && time.Since(fi.ModTime()) < 7*24*time.Hour && a.sigMatches(key, sig) {
		return "", ErrNoArt
	}
	a.mu.Lock()
	c, ok := a.pending[key]
	if !ok {
		c = &call{done: make(chan struct{})}
		a.pending[key] = c
		go func() {
			c.err = a.build(context.WithoutCancel(ctx), key, srcPath, sig, load, paced)
			a.mu.Lock()
			delete(a.pending, key)
			a.mu.Unlock()
			close(c.done)
		}()
	}
	a.mu.Unlock()
	select {
	case <-c.done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if c.err != nil {
		return "", c.err
	}
	return p, nil
}

func (a *Art) build(ctx context.Context, key, srcPath, sig string, load func(context.Context) ([]byte, error), paced bool) error {
	var raw []byte
	var err error
	localMode := a.Src != nil && a.Src.Mode() == "local"
	if localMode {
		if a.localS != nil {
			select {
			case a.localS <- struct{}{}:
				defer func() { <-a.localS }()
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	} else if paced {
		if a.Src != nil {
			if err := a.Src.Pace(ctx); err != nil {
				return err
			}
		}
	} else {
		select {
		case <-a.tokens:
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Second):
			return errors.New("artwork fetch queue busy")
		}
	}
	if load != nil {
		raw, err = load(ctx)
	} else {
		raw, err = a.fetch(ctx, srcPath)
	}
	// Only a definite "there is no picture" is remembered for 7 days: the source
	// answered 404 / nothing, or the bytes are not an image. Timeouts, storage not
	// ready yet, network errors are returned as-is and tried again next time.
	if err != nil && !errors.Is(err, ErrNoArt) {
		return err
	}
	var img image.Image
	if err == nil && len(raw) > 0 {
		img, _, err = image.Decode(bytes.NewReader(raw))
	}
	if err != nil || len(raw) == 0 {
		os.MkdirAll(filepath.Dir(a.missPath(key)), 0o750)
		os.WriteFile(a.missPath(key), []byte("no artwork"), 0o640) // no error text: it can carry storage URLs
		if sig != "" {
			os.WriteFile(a.sigPath(key), []byte(sig), 0o640)
		}
		return ErrNoArt
	}
	for _, s := range Sizes {
		if err := a.write(img, a.path(key, s), s); err != nil {
			return err
		}
	}
	os.Remove(a.missPath(key))
	if sig != "" {
		os.MkdirAll(filepath.Dir(a.sigPath(key)), 0o750)
		os.WriteFile(a.sigPath(key), []byte(sig), 0o640)
	}
	return nil
}

// Put stores an image fetched elsewhere (e.g. an artist photo) under key.
func (a *Art) Put(key string, raw []byte) error {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	if b := img.Bounds(); b.Dx() < 64 || b.Dy() < 64 {
		return ErrNoArt
	}
	for _, s := range Sizes {
		if err := a.write(img, a.path(key, s), s); err != nil {
			return err
		}
	}
	os.Remove(a.missPath(key))
	return nil
}

func (a *Art) fetch(ctx context.Context, rel string) ([]byte, error) {
	if a.Src == nil {
		return nil, ErrNoArt
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := a.Src.Read(ctx, rel, 40<<20, false)
	if err != nil {
		var he *storage.HTTPStatusError
		if errors.As(err, &he) {
			if he.Code == http.StatusNotFound {
				return nil, ErrNoArt
			}
			return nil, fmt.Errorf("cover http %d", he.Code)
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, storage.ErrPathEscape) {
			return nil, ErrNoArt
		}
		return nil, err
	}
	return raw, nil
}

// PutWide stores an image keeping its aspect ratio (MV thumbnails); size is the width.
func (a *Art) PutWide(key string, raw []byte) error {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	b := img.Bounds()
	if b.Dx() < 64 || b.Dy() < 36 {
		return ErrNoArt
	}
	for _, s := range Sizes {
		w := min(s, b.Dx())
		h := w * b.Dy() / b.Dx()
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		p := a.path(key, s)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			return err
		}
		f, err := os.Create(p + ".tmp")
		if err != nil {
			return err
		}
		if err := jpeg.Encode(f, dst, &jpeg.Options{Quality: 86}); err != nil {
			f.Close()
			return err
		}
		f.Close()
		if err := os.Rename(p+".tmp", p); err != nil {
			return err
		}
	}
	os.Remove(a.missPath(key))
	return nil
}

func (a *Art) write(src image.Image, path string, size int) error {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return ErrNoArt
	}
	// square crop, then scale down (never up); portraits keep the upper
	// part so faces in artist photos aren't cut off
	side := min(w, h)
	x0, y0 := b.Min.X+(w-side)/2, b.Min.Y+(h-side)/2
	if h > w {
		y0 = b.Min.Y + (h-side)/5
	}
	crop := image.Rect(x0, y0, x0+side, y0+side)
	out := min(size, side)
	dst := image.NewRGBA(image.Rect(0, 0, out, out))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, dst, &jpeg.Options{Quality: 86}); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	return os.Rename(tmp, path)
}
