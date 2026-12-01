package stream

import "testing"

func TestTagsFilename(t *testing.T) {
	cases := []struct {
		t    Tags
		ext  string
		want string
	}{
		{Tags{Title: "别误会", Artist: "零点乐队"}, "flac", "零点乐队 - 别误会.flac"},
		{Tags{Title: "A/B: C?", Artist: "AC/DC"}, "mp3", "AC_DC - A_B_ C_.mp3"},
		{Tags{Title: "Solo"}, "flac", "Solo.flac"},
	}
	for _, c := range cases {
		if got := c.t.Filename(c.ext); got != c.want {
			t.Errorf("Filename(%+v) = %q, want %q", c.t, got, c.want)
		}
	}
}
