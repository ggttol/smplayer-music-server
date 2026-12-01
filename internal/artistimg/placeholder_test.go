package artistimg

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func jpg(t *testing.T, f func(x, y int) color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, f(x, y))
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestIsPlaceholder(t *testing.T) {
	flat := jpg(t, func(x, y int) color.Color { return color.Gray{235} })
	if !IsPlaceholder(flat) {
		t.Error("flat gray image should be a placeholder")
	}
	photo := jpg(t, func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y * 3 % 256), uint8((x * y) % 256), 255} })
	if IsPlaceholder(photo) {
		t.Error("varied image is not a placeholder")
	}
	if IsPlaceholder([]byte("not an image")) {
		t.Error("undecodable data is not a placeholder")
	}
}
