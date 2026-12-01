// Package gencover draws a designed cover for albums that have no artwork:
// a gradient picked from the title, a motif for the kind of record and the
// title / artist set in type. The same album always gets the same cover.
package gencover

import (
	"bytes"
	"errors"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Album is what the cover shows.
type Album struct {
	Title, Artist, Kind, Format string // Kind: album | compilation | dj
	Year                        int
}

const size = 1200 // square covers; MVs are 1280×720

// Fonts: Noto Sans CJK (Simplified Chinese face) bold for titles and regular
// for small type; Hiragino on a Mac for local runs.
var boldPaths = []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc", "/System/Library/Fonts/Hiragino Sans GB.ttc"}
var regularPaths = []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "/System/Library/Fonts/Hiragino Sans GB.ttc"}

var (
	fontOnce        sync.Once
	boldF, regularF *sfnt.Font
	fontErr         error
)

// pick returns the Simplified Chinese face of a collection (or its first face).
func pick(paths []string) *sfnt.Font {
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if c, err := opentype.ParseCollection(raw); err == nil {
			var first *sfnt.Font
			for i := 0; i < c.NumFonts(); i++ {
				f, err := c.Font(i)
				if err != nil {
					continue
				}
				if first == nil {
					first = f
				}
				if name, err := f.Name(nil, sfnt.NameIDFamily); err == nil && strings.Contains(name, " SC") && !strings.Contains(name, "Mono") {
					return f
				}
			}
			if first != nil {
				return first
			}
		}
		if f, err := opentype.Parse(raw); err == nil {
			return f
		}
	}
	return nil
}

func loadFont() (*sfnt.Font, error) {
	fontOnce.Do(func() {
		boldF, regularF = pick(boldPaths), pick(regularPaths)
		if boldF == nil {
			fontErr = errors.New("gencover: no CJK font found")
		}
		if regularF == nil {
			regularF = boldF
		}
	})
	return boldF, fontErr
}

// palettes are two-stop gradients chosen to carry white type.
var palettes = [][2]color.RGBA{
	{{0x1f, 0x3b, 0x73, 255}, {0x4f, 0x9d, 0xd9, 255}}, // deep blue
	{{0x5b, 0x1e, 0x4f, 255}, {0xd9, 0x4f, 0x7a, 255}}, // plum / rose
	{{0x0f, 0x4c, 0x45, 255}, {0x3f, 0xb0, 0x8f, 255}}, // teal
	{{0x6b, 0x2a, 0x14, 255}, {0xe0, 0x8a, 0x3c, 255}}, // rust / amber
	{{0x2b, 0x1d, 0x5c, 255}, {0x8e, 0x6c, 0xd8, 255}}, // indigo / violet
	{{0x1c, 0x2a, 0x33, 255}, {0x5d, 0x7a, 0x8c, 255}}, // slate
	{{0x4a, 0x1a, 0x1a, 255}, {0xc0, 0x45, 0x45, 255}}, // crimson
	{{0x14, 0x3d, 0x2a, 255}, {0x7f, 0xa8, 0x4a, 255}}, // forest / moss
	{{0x3a, 0x2c, 0x1e, 255}, {0xb8, 0x93, 0x5a, 255}}, // walnut / gold
	{{0x10, 0x2c, 0x4a, 255}, {0x2f, 0xa4, 0xb5, 255}}, // ocean
	{{0x41, 0x1f, 0x5e, 255}, {0xe0, 0x6c, 0x9f, 255}}, // dusk
	{{0x22, 0x22, 0x26, 255}, {0x6e, 0x6e, 0x78, 255}}, // graphite
}

func seed(a Album) uint32 {
	h := fnv.New32a()
	h.Write([]byte(a.Artist + "\x00" + a.Title))
	return h.Sum32()
}

func lerp(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }

// blend paints c over dst at pixel (x, y) with alpha al (0..1).
func blend(img *image.RGBA, x, y int, c color.RGBA, al float64) {
	if x < 0 || y < 0 || x >= img.Rect.Dx() || y >= img.Rect.Dy() || al <= 0 {
		return
	}
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+3 : i+3]
	p[0] = lerp(p[0], c.R, al)
	p[1] = lerp(p[1], c.G, al)
	p[2] = lerp(p[2], c.B, al)
}

// Render returns a PNG cover (1200×1200).
func Render(a Album) ([]byte, error) {
	f, err := loadFont()
	if err != nil {
		return nil, err
	}
	W, H := size, size
	maxLines, top := 3, 120
	if a.Kind == "mv" {
		W, H, maxLines, top = 1280, 720, 2, 96
	}
	s := seed(a)
	pal := palettes[s%uint32(len(palettes))]
	if a.Kind == "dj" {
		pal = [2]color.RGBA{{0x0b, 0x0b, 0x1e, 255}, {0x3a, 0x12, 0x5c, 255}}
	}
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	// diagonal gradient, direction varies with the seed
	flip := s&0x100 != 0
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			fx := float64(x)
			if flip {
				fx = float64(W - x)
			}
			t := (fx + float64(y)) / float64(W+H)
			i := img.PixOffset(x, y)
			img.Pix[i] = lerp(pal[0].R, pal[1].R, t)
			img.Pix[i+1] = lerp(pal[0].G, pal[1].G, t)
			img.Pix[i+2] = lerp(pal[0].B, pal[1].B, t)
			img.Pix[i+3] = 255
		}
	}
	white := color.RGBA{255, 255, 255, 255}
	switch a.Kind {
	case "compilation":
		// dot grid fading toward the top-left
		for gy := 0; gy < H/72; gy++ {
			for gx := 0; gx < W/72; gx++ {
				cx, cy := 60+gx*72, 60+gy*72
				al := 0.04 + 0.16*float64(gx+gy)/30
				disc(img, cx, cy, 9, white, al)
			}
		}
	case "dj":
		// neon diagonal stripes
		neon := []color.RGBA{{0x39, 0xff, 0xe0, 255}, {0xff, 0x4f, 0xd8, 255}, {0xff, 0xe0, 0x4f, 255}}
		for k := 0; k < 7; k++ {
			c := neon[(int(s)+k)%len(neon)]
			off := -400 + k*190 + int(s%90)
			for y := 0; y < H; y++ {
				for w := 0; w < 26; w++ {
					blend(img, y+off+w, y, c, 0.10+0.30*float64(13-abs(w-13))/13)
				}
			}
		}
	case "mv":
		// a large, faint play mark on the right
		cx, cy, r := float64(W)*0.74, float64(H)*0.42, float64(H)*0.30
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				dx, dy := float64(x)-cx, float64(y)-cy
				d := math.Hypot(dx, dy)
				if d < r {
					blend(img, x, y, white, 0.10)
				}
				// triangle pointing right, inscribed in the circle
				if dx > -r*0.35 && dx < r*0.55 && math.Abs(dy) < (r*0.55-dx)*0.62 {
					blend(img, x, y, white, 0.22)
				}
			}
		}
	default:
		// vinyl rings, centre off the bottom-right corner
		cx := float64(W) * (0.78 + float64(s%7)/50)
		cy := float64(H) * (0.80 + float64((s>>3)%7)/50)
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				d := math.Hypot(float64(x)-cx, float64(y)-cy)
				if d < 640 {
					ring := 0.5 + 0.5*math.Cos(d/9)
					al := 0.05 * ring
					if d < 150 {
						al = 0.16
					}
					if d < 22 {
						al = 0.35
					}
					blend(img, x, y, color.RGBA{0, 0, 0, 255}, al)
				}
			}
		}
	}
	// soft vignette at the bottom for legibility
	for y := H / 2; y < H; y++ {
		al := 0.35 * float64(y-H/2) / float64(H/2)
		for x := 0; x < W; x++ {
			blend(img, x, y, color.RGBA{0, 0, 0, 255}, al)
		}
	}
	// type
	label := map[string]string{"compilation": "合辑 · COMPILATION", "dj": "DJ 串烧 · MIX", "mv": "MV"}[a.Kind]
	if label == "" {
		label = "ALBUM"
	}
	text(img, regularF, label, 80, 120, 38, color.NRGBA{255, 255, 255, 215}, W-160)
	// rule under the label
	for x := 80; x < 200; x++ {
		for y := 150; y < 156; y++ {
			blend(img, x, y, white, 0.85)
		}
	}
	title := strings.TrimSpace(a.Title)
	if title == "" {
		title = "未命名"
	}
	maxW := W - 160
	pt, lines := fitFrom(f, title, maxW, maxLines, top)
	lh := int(float64(pt) * 1.22)
	artistPt := 54
	blockH := lh*len(lines) + 30 + artistPt
	y := H - 120 - blockH + pt
	if a.Artist == "" || a.Kind == "dj" {
		y += artistPt + 30
	}
	for _, ln := range lines {
		text(img, f, ln, 80, y+4, pt, color.NRGBA{0, 0, 0, 90}, maxW) // shadow
		text(img, f, ln, 76, y, pt, color.NRGBA{255, 255, 255, 255}, maxW)
		y += lh
	}
	if a.Artist != "" && a.Kind != "dj" {
		_, al := fit(regularF, a.Artist, maxW, 1)
		text(img, regularF, al[0], 78, y+30, artistPt, color.NRGBA{255, 255, 255, 225}, maxW)
	}
	foot := ""
	if a.Year > 1900 {
		foot = strconv.Itoa(a.Year)
	}
	if foot != "" {
		text(img, regularF, foot, W-80-measure(regularF, foot, 38), 120, 38, color.NRGBA{255, 255, 255, 215}, 400)
	}
	if badge := strings.ToUpper(a.Format); badge == "DSD" || badge == "HI-RES" {
		if badge == "HI-RES" {
			badge = "Hi-Res"
		}
		w := measure(f, badge, 34)
		x0 := W - 80 - w - 36
		for yy := H - 122; yy < H-66; yy++ {
			for xx := x0; xx < W-80; xx++ {
				blend(img, xx, yy, white, 0.9)
			}
		}
		text(img, f, badge, x0+18, H-80, 34, color.NRGBA{pal[0].R, pal[0].G, pal[0].B, 255}, 400)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func disc(img *image.RGBA, cx, cy, r int, c color.RGBA, al float64) {
	for y := -r; y <= r; y++ {
		for x := -r; x <= r; x++ {
			if x*x+y*y <= r*r {
				blend(img, cx+x, cy+y, c, al)
			}
		}
	}
}

func face(f *sfnt.Font, pt int) font.Face {
	fc, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(pt), DPI: 72, Hinting: font.HintingFull})
	return fc
}

func measure(f *sfnt.Font, s string, pt int) int {
	fc := face(f, pt)
	defer fc.Close()
	return font.MeasureString(fc, s).Ceil()
}

func text(img *image.RGBA, f *sfnt.Font, s string, x, y, pt int, c color.NRGBA, maxW int) {
	if s == "" {
		return
	}
	fc := face(f, pt)
	defer fc.Close()
	for font.MeasureString(fc, s).Ceil() > maxW && len([]rune(s)) > 1 {
		r := []rune(s)
		s = string(r[:len(r)-2]) + "…"
	}
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: fc, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

// fit picks the largest size (from 120pt down) at which s wraps into at most
// maxLines lines of maxW pixels; the last line is ellipsised if it must be.
func fit(f *sfnt.Font, s string, maxW, maxLines int) (int, []string) {
	return fitFrom(f, s, maxW, maxLines, 120)
}

func fitFrom(f *sfnt.Font, s string, maxW, maxLines, top int) (int, []string) {
	for pt := top; pt >= 44; pt -= 6 {
		fc := face(f, pt)
		lines := wrap(fc, s, maxW)
		fc.Close()
		if len(lines) <= maxLines {
			return pt, lines
		}
	}
	fc := face(f, 44)
	defer fc.Close()
	lines := wrap(fc, s, maxW)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = strings.TrimRight(lines[maxLines-1], " ") + "…"
	}
	return 44, lines
}

// wrap breaks Latin text at spaces and CJK text between characters.
func wrap(fc font.Face, s string, maxW int) []string {
	var tokens []string
	var cur strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			tokens = append(tokens, string(r))
			continue
		}
		cur.WriteRune(r)
		if r == ' ' {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	var lines []string
	line := ""
	for _, t := range tokens {
		if font.MeasureString(fc, line+t).Ceil() > maxW && strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
			line = strings.TrimLeft(t, " ")
			continue
		}
		line += t
	}
	if strings.TrimSpace(line) != "" {
		lines = append(lines, strings.TrimSpace(line))
	}
	return lines
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
