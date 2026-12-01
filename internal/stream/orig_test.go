package stream

import "testing"

func TestOrigOutput(t *testing.T) {
	cases := []struct {
		ext     string
		segment bool
		out     string
		direct  bool
	}{
		{"flac", false, "flac", true},
		{"mp3", false, "mp3", true},
		{"flac", true, "flac", false}, // CUE 分轨要切出来再编码
		{"wav", true, "flac", false},
	}
	for _, c := range cases {
		out, direct := OrigOutput(c.ext, c.segment)
		if out != c.out || direct != c.direct {
			t.Errorf("OrigOutput(%q, %v) = %q, %v; want %q, %v", c.ext, c.segment, out, direct, c.out, c.direct)
		}
	}
}
