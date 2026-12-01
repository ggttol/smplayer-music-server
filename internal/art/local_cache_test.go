package art

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"smplayer/internal/storage"
)

func writeSolidJPEG(t *testing.T, p string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
}

func sampleCenterRGB(t *testing.T, jpegPath string) (r, g, b uint8) {
	t.Helper()
	f, err := os.Open(jpegPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	bnds := img.Bounds()
	rr, gg, bb, _ := img.At(bnds.Dx()/2, bnds.Dy()/2).RGBA()
	return uint8(rr >> 8), uint8(gg >> 8), uint8(bb >> 8)
}

func TestLocalCoverCacheInvalidatedOnInPlaceReplace(t *testing.T) {
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(musicDir, "cover.jpg")
	writeSolidJPEG(t, coverPath, 128, 128, color.RGBA{R: 220, G: 20, B: 20, A: 255})

	loc, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}
	a := New(loc, filepath.Join(tmp, "art"))

	// First fetch caches the red cover.
	p1, err := a.Get(context.Background(), "fid_cover1", 120, "0/cover.jpg", nil, false)
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	r1, _, b1 := sampleCenterRGB(t, p1)
	if r1 < 180 || b1 > 60 {
		t.Fatalf("first cover expected red, got rgb(%d,_,%d)", r1, b1)
	}

	// Replace cover.jpg in place with a different size & mtime (solid blue).
	writeSolidJPEG(t, coverPath, 160, 160, color.RGBA{R: 20, G: 40, B: 230, A: 255})
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(coverPath, future, future); err != nil {
		t.Fatal(err)
	}

	p2, err := a.Get(context.Background(), "fid_cover1", 120, "0/cover.jpg", nil, false)
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	r2, _, b2 := sampleCenterRGB(t, p2)
	if b2 < 180 || r2 > 60 {
		t.Fatalf("replaced cover still served stale cache: got rgb(%d,_,%d), want blue", r2, b2)
	}
}
