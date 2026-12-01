package catalog

import "testing"

func TestCleanTitle(t *testing.T) {
	cases := []struct {
		title, file, artist, want string
		no                        int
	}{
		{"", "01 只想一生跟你走.wav", "张学友", "只想一生跟你走", 1},
		{"", "08.周杰伦 - 水手怕水.flac", "周杰伦", "水手怕水", 8},
		{"", "4inlove - 一千零一个愿望.mp3", "4inlove", "一千零一个愿望", 0},
		{"Baby Shark", "핑크퐁-Baby Shark.mp3", "핑크퐁", "Baby Shark", 0},
		{"", "生日快乐 - 群星.flac", "群星", "生日快乐", 0},
		{"", "1999.flac", "", "1999", 0},
		{"", "周杰伦;梁心颐 - 蛇舞.flac", "周杰伦", "蛇舞", 0},
		{"", "张学友&汤宝如 - 相思风雨中.wav", "张学友", "相思风雨中", 0},
		{"", "小苹果  -   华语群星.flac", "群星", "小苹果", 0},
	}
	for _, c := range cases {
		got, no := cleanTitle(c.title, c.file, c.artist)
		if got != c.want || no != c.no {
			t.Errorf("cleanTitle(%q,%q,%q) = %q,%d want %q,%d", c.title, c.file, c.artist, got, no, c.want, c.no)
		}
	}
}

func TestDiscNumbers(t *testing.T) {
	m := discNumbers([]string{"CD2", "CD1", "", "舞台30年VOL.4 琴动我心", "附赠碟"})
	if m["CD1"] != 1 || m["CD2"] != 2 || m["舞台30年VOL.4 琴动我心"] != 4 || m[""] != 0 || m["附赠碟"] != 1 {
		t.Fatalf("%v", m)
	}
}

func TestParseArtists(t *testing.T) {
	if a := parseArtists(`["周杰伦","袁咏琳"]`); len(a) != 2 || a[1] != "袁咏琳" {
		t.Fatal(a)
	}
	if a := parseArtists(""); a != nil {
		t.Fatal(a)
	}
}

func TestDupKey(t *testing.T) {
	same := [][2]string{{"发如雪(1)", "发如雪"}, {"七里香 ", "七里香"}, {"Love Story", "love  story"}, {"晴天（2）", "晴天"}, {"稻香 - 副本", "稻香"}}
	for _, p := range same {
		if dupKey(p[0]) != dupKey(p[1]) {
			t.Errorf("%q vs %q should match", p[0], p[1])
		}
	}
	diff := [][2]string{{"七里香 (Live)", "七里香"}, {"稻香 (伴奏)", "稻香"}, {"1999", "1998"}}
	for _, p := range diff {
		if dupKey(p[0]) == dupKey(p[1]) {
			t.Errorf("%q vs %q should differ", p[0], p[1])
		}
	}
	if stripCopy("发如雪(1)") != "发如雪" || stripCopy("(1)") != "(1)" {
		t.Error("stripCopy")
	}
}
