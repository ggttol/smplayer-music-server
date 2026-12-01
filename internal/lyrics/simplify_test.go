package lyrics

import "testing"

func TestSimplified(t *testing.T) {
	if got := Simplified("[00:01.00]鐘聲響起歸家的訊號 在他生命裡 彷彿帶點唏噓"); got != "[00:01.00]钟声响起归家的讯号 在他生命里 仿佛带点唏嘘" {
		t.Error(got)
	}
	if ja := "[00:01.00]あなたの選んだこの時を 時間は窓の向こう側"; Simplified(ja) != ja {
		t.Error("Japanese changed")
	}
}

func TestSongLang(t *testing.T) {
	for _, c := range []struct {
		title, album string
		want         int
	}{
		{"容易受伤的女人（国语）", "", langMandarin},
		{"喜欢一个人(国语版)", "ACTION", langMandarin},
		{"光辉岁月", "国语怀念精选", langMandarin},
		{"一人成长（粤语）", "", langCantonese},
		{"我不识广东话", "", langAny},
		{"千千阙歌", "国粤语精选", langAny},
		{"千千阙歌", "", langAny},
	} {
		if got := songLang(c.title, c.album); got != c.want {
			t.Errorf("%s / %s: %d, want %d", c.title, c.album, got, c.want)
		}
	}
	if t2, _ := Clean("容易受伤的女人（国语）", "王菲"); t2 != "容易受伤的女人" {
		t.Error(t2)
	}
	if langOK(Result{Provider: "lrclib", Title: "光辉岁月", Synced: "x"}, langMandarin) ||
		!langOK(Result{Provider: "lrclib", Title: "光辉岁月(国语版)", Synced: "x"}, langMandarin) ||
		langOK(Result{Provider: "netease", Loaded: true, Yue: true}, langMandarin) ||
		!langOK(Result{Provider: "netease", Loaded: true, Synced: "x"}, langMandarin) {
		t.Error("langOK")
	}
}
