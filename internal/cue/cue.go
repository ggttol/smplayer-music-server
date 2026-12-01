// Package cue parses CUE sheets, including the GBK / Big5 / UTF-16 encoded
// sheets common in Chinese rips.
package cue

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

type Track struct {
	Number    int    `json:"no"`
	Title     string `json:"title,omitempty"`
	Performer string `json:"performer,omitempty"`
	StartMs   int64  `json:"start_ms"` // INDEX 01
}

type File struct {
	Name   string  `json:"name"`
	Tracks []Track `json:"tracks"`
}

type Sheet struct {
	Title     string `json:"title,omitempty"`
	Performer string `json:"performer,omitempty"`
	Encoding  string `json:"encoding"`
	Files     []File `json:"files"`
}

// Decode converts raw CUE bytes to UTF-8, guessing the legacy encoding.
func Decode(raw []byte) (string, string) {
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return string(raw[3:]), "utf-8"
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		return utf16le(raw[2:]), "utf-16le"
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		return utf16be(raw[2:]), "utf-16be"
	}
	// UTF-16 without a byte order mark: ASCII text then has a zero in every other
	// byte (and is still "valid UTF-8"), so look for that before trying UTF-8.
	if le, be := zeroPattern(raw); le {
		return utf16le(raw), "utf-16le"
	} else if be {
		return utf16be(raw), "utf-16be"
	}
	if utf8.Valid(raw) {
		return string(raw), "utf-8"
	}
	if latin1(raw) {
		if out, err := charmap.Windows1252.NewDecoder().Bytes(raw); err == nil {
			return string(out), "windows-1252"
		}
	}
	// Pick the legacy decoding that yields the most CJK / Kana / Hangul and no
	// replacement characters; GBK first since it is by far the most common.
	type cand struct {
		name string
		enc  encoding.Encoding
	}
	cands := []cand{
		{"gb18030", simplifiedchinese.GB18030},
		{"big5", traditionalchinese.Big5},
		{"shift_jis", japanese.ShiftJIS},
		{"euc-kr", korean.EUCKR},
	}
	best, bestName, bestScore := "", "", -1<<30
	for _, c := range cands {
		out, err := c.enc.NewDecoder().Bytes(raw)
		if err != nil {
			continue
		}
		s := string(out)
		score := 0
		for _, r := range s {
			switch {
			case r == utf8.RuneError || r == 0xFFFD:
				score -= 50
			case r >= 0x4E00 && r <= 0x9FFF: // common CJK
				score += 2
			case r >= 0x3040 && r <= 0x30FF, r >= 0xAC00 && r <= 0xD7AF:
				score++
			case r >= 0xE000 && r <= 0xF8FF: // private use: wrong guess
				score -= 20
			case r >= 0x3400 && r <= 0x4DBF, r >= 0x20000: // rare CJK ext.
				score -= 3
			}
		}
		if c.name == "gb18030" {
			score += gb2312Bonus(raw)
		}
		if score > bestScore {
			best, bestName, bestScore = s, c.name, score
		}
	}
	if bestName == "" {
		return string(raw), "unknown"
	}
	return best, bestName
}

// gb2312Bonus weighs the GBK reading by which GB 2312 blocks raw keeps to.
// Any byte pair is some character in Big5 too, so the count of CJK cannot
// tell the two apart (GBK Cyrillic, "Baby До свидания", reads as Chinese
// characters in Big5). But about a third of real Big5 text has a second byte
// below 80, which GB 2312 never has: text without one is GBK. And real
// simplified text is nearly all level 1 (B0-D7): mostly level 2 is Big5.
func gb2312Bonus(raw []byte) int {
	pairs, low, level2 := 0, 0, 0
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] < 0x81 {
			continue
		}
		pairs++
		switch {
		case raw[i+1] < 0xA1:
			low++
		case raw[i] >= 0xD8 && raw[i] <= 0xF7:
			level2++
		}
		i++
	}
	switch {
	case pairs >= 2 && level2*2 >= pairs:
		return -3 * pairs
	case pairs >= 4 && low*20 <= pairs:
		return 3 * pairs
	}
	return -low // GBK's extension: rare there, everyday in Big5
}

// LooksGB2312 reports whether raw keeps to GB 2312's everyday blocks, as GBK
// text does and Big5 text does not.
func LooksGB2312(raw []byte) bool { return gb2312Bonus(raw) > 0 }

// latin1: accented letters stand alone between ASCII ("Münchner", "André");
// CJK text in any legacy encoding has runs of high bytes.
func latin1(raw []byte) bool {
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] >= 0x80 && raw[i+1] >= 0x80 {
			return false
		}
	}
	return true
}

func utf16le(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func utf16be(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	return string(utf16.Decode(u))
}

// Parse decodes and parses a CUE sheet.
func Parse(raw []byte) (*Sheet, error) {
	text, enc := Decode(raw)
	sh := &Sheet{Encoding: enc}
	var file *File
	var track *Track
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cmd, rest, _ := strings.Cut(line, " ")
		rest = strings.TrimSpace(rest)
		switch strings.ToUpper(cmd) {
		case "TITLE":
			if track != nil {
				track.Title = unquote(rest)
			} else {
				sh.Title = unquote(rest)
			}
		case "PERFORMER":
			if track != nil {
				track.Performer = unquote(rest)
			} else {
				sh.Performer = unquote(rest)
			}
		case "FILE":
			name := rest
			if strings.HasPrefix(rest, `"`) {
				if j := strings.LastIndex(rest, `"`); j > 0 {
					name = rest[1:j]
				}
			} else if k := strings.LastIndex(rest, " "); k > 0 {
				name = rest[:k] // FILE name.wav WAVE
			}
			sh.Files = append(sh.Files, File{Name: name})
			file = &sh.Files[len(sh.Files)-1]
			track = nil
		case "TRACK":
			if file == nil {
				continue
			}
			f := strings.Fields(rest)
			if len(f) == 0 {
				continue
			}
			n, _ := strconv.Atoi(f[0])
			if len(f) > 1 && !strings.EqualFold(f[1], "AUDIO") {
				track = nil
				continue
			}
			file.Tracks = append(file.Tracks, Track{Number: n, StartMs: -1})
			track = &file.Tracks[len(file.Tracks)-1]
		case "INDEX":
			if track == nil {
				continue
			}
			f := strings.Fields(rest)
			if len(f) != 2 {
				continue
			}
			idx, _ := strconv.Atoi(f[0])
			ms, err := msf(f[1])
			if err != nil {
				continue
			}
			if idx == 1 || (idx == 0 && track.StartMs < 0) {
				track.StartMs = ms
			}
		}
	}
	// Drop tracks without INDEX 01 and files without tracks.
	files := sh.Files[:0]
	for _, f := range sh.Files {
		tr := f.Tracks[:0]
		for _, t := range f.Tracks {
			if t.StartMs >= 0 {
				tr = append(tr, t)
			}
		}
		f.Tracks = tr
		if len(f.Tracks) > 0 {
			files = append(files, f)
		}
	}
	sh.Files = files
	if len(sh.Files) == 0 {
		return nil, errors.New("cue: no audio tracks")
	}
	return sh, nil
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// msf parses mm:ss:ff (75 frames per second) to milliseconds.
func msf(s string) (int64, error) {
	p := strings.Split(s, ":")
	if len(p) != 3 {
		return 0, errors.New("bad msf")
	}
	m, e1 := strconv.Atoi(p[0])
	sec, e2 := strconv.Atoi(p[1])
	fr, e3 := strconv.Atoi(p[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, errors.New("bad msf")
	}
	return int64(m)*60000 + int64(sec)*1000 + int64(fr)*1000/75, nil
}

// zeroPattern reports whether raw looks like BOM-less UTF-16 little / big endian:
// most zero bytes fall on odd (LE) or even (BE) offsets.
func zeroPattern(raw []byte) (le, be bool) {
	n := min(len(raw), 1024) &^ 1
	if n < 8 {
		return false, false
	}
	var even, odd int
	for i := 0; i < n; i += 2 {
		if raw[i] == 0 {
			even++
		}
		if raw[i+1] == 0 {
			odd++
		}
	}
	half := n / 2
	return odd*3 > half && even*10 < half, even*3 > half && odd*10 < half
}
