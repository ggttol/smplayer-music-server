package artistimg

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"math/bits"

	_ "golang.org/x/image/webp"
)

// Default avatars NetEase serves for artists without a photo, as
// difference hashes. Its gray bust avatars are nearly flat and caught by
// the flatness check instead.
var placeholderHashes = []uint64{
	0x4e5f968e8e8e8cd4, // stage silhouette; the gray ones are caught as flat
}

// IsPlaceholder reports whether raw is a provider's stock avatar or a
// blank image rather than a photo of the artist.
func IsPlaceholder(raw []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	h, sd := dhash(img)
	if sd < 8 {
		return true // (nearly) one flat color
	}
	for _, p := range placeholderHashes {
		if bits.OnesCount64(h^p) <= 6 {
			return true
		}
	}
	return false
}

// dhash returns a 64-bit difference hash and the gray-level standard deviation.
func dhash(img image.Image) (uint64, float64) {
	b := img.Bounds()
	var g [8][9]float64
	var sum, sq float64
	for y := 0; y < 8; y++ {
		for x := 0; x < 9; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/9, b.Min.X+(x+1)*b.Dx()/9
			y0, y1 := b.Min.Y+y*b.Dy()/8, b.Min.Y+(y+1)*b.Dy()/8
			var s float64
			n := 0
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					r, gg, bb, _ := img.At(xx, yy).RGBA()
					s += 0.299*float64(r>>8) + 0.587*float64(gg>>8) + 0.114*float64(bb>>8)
					n++
				}
			}
			if n > 0 {
				s /= float64(n)
			}
			g[y][x] = s
			sum += s
			sq += s * s
		}
	}
	mean := sum / 72
	var h uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			h <<= 1
			if g[y][x] < g[y][x+1] {
				h |= 1
			}
		}
	}
	return h, math.Sqrt(math.Max(sq/72-mean*mean, 0))
}
