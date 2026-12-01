package jobs

import "testing"

func TestTitleKeys(t *testing.T) {
	got := titleKeys("Bones (Live)")
	if len(got) != 2 || got[0] != "boneslive" || got[1] != "bones" {
		t.Fatalf("got %v", got)
	}
	if got := titleKeys("晴天"); len(got) != 1 || got[0] != "晴天" {
		t.Fatalf("got %v", got)
	}
}

func TestKaraoke(t *testing.T) {
	for _, s := range []string{"晴天 (伴奏)", "Shape of You (Instrumental)", "后来 - 卡拉OK版", "Lemon (Off Vocal)", "Song (Inst.)"} {
		if !reKaraoke.MatchString(s) {
			t.Errorf("%q not karaoke", s)
		}
	}
	for _, s := range []string{"晴天", "Instinct", "Bones (Live)", "Institution"} {
		if reKaraoke.MatchString(s) {
			t.Errorf("%q is karaoke", s)
		}
	}
}
