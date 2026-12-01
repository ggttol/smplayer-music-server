package cue

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func encodeUTF16(s string, big bool) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, len(u)*2)
	for i, c := range u {
		if big {
			binary.BigEndian.PutUint16(out[i*2:], c)
		} else {
			binary.LittleEndian.PutUint16(out[i*2:], c)
		}
	}
	return out
}

// 审计 M11：没有 BOM 的 UTF-16 CUE 也能解析
func TestParseUTF16WithoutBOM(t *testing.T) {
	sheet := "PERFORMER \"张学友\"\r\nTITLE \"吻别\"\r\nFILE \"a.flac\" WAVE\r\n  TRACK 01 AUDIO\r\n    TITLE \"吻别\"\r\n    INDEX 01 00:00:00\r\n  TRACK 02 AUDIO\r\n    TITLE \"每天爱你多一些\"\r\n    INDEX 01 04:41:00\r\n"
	for _, big := range []bool{false, true} {
		s, err := Parse(encodeUTF16(sheet, big))
		if err != nil {
			t.Fatalf("big=%v: %v", big, err)
		}
		if len(s.Files) == 0 || len(s.Files[0].Tracks) != 2 {
			t.Fatalf("big=%v: parsed %+v", big, s)
		}
	}
}
