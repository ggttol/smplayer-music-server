package lyrics

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	song := "[00:00.00] 作词 : 小美\n[00:01.00] 作曲 : 童安格\n[00:10.77]编曲：杜自持\n[00:11.00]作词：小美\n" +
		"[00:20.00]第一句\n[00:30.00]第二句\n[00:30.00]第二句\n[00:40.00]QQ音乐 享受无损音质\n[01:50.00]第三句\n[02:40.00]第四句"
	clean, g, why := Check(song, 200)
	if g != Synced {
		t.Fatalf("grade %d %s", g, why)
	}
	want := "[00:00.00] 作词 : 小美\n[00:01.00] 作曲 : 童安格\n[00:10.77]编曲：杜自持\n[00:20.00]第一句\n[00:30.00]第二句\n[01:50.00]第三句\n[02:40.00]第四句"
	if clean != want {
		t.Errorf("clean:\n%s", clean)
	}
	for _, c := range []struct {
		lrc  string
		dur  float64
		want int
		why  string
	}{
		{song, 120, Rejected, "时间轴比歌长"},
		{song, 600, Rejected, "时间轴只到开头"},
		{"[00:01.00]纯音乐，请欣赏", 200, Rejected, "纯音乐"},
		{"[00:01.00]一\n[00:02.00]二", 200, Rejected, "太短"},
		{"一\n二\n三\n四", 200, Plain, ""},
		{"[00:00.00]一\n[00:00.00]二\n[00:00.00]三", 200, Plain, ""},
		{"锟斤拷\n二\n三\n四", 200, Rejected, "乱码"},
		{"[la:yue]\n[00:20.00]一\n[00:40.00]二\n[01:00.00]三", 70, Synced, ""},
	} {
		out, g, why := Check(c.lrc, c.dur)
		if g != c.want || why != c.why {
			t.Errorf("%q %v: %d %q, want %d %q", c.lrc, c.dur, g, why, c.want, c.why)
		}
		if g == Plain && strings.Contains(out, "[") {
			t.Errorf("plain kept stamps: %q", out)
		}
	}
}
