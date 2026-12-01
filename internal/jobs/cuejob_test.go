package jobs

import "testing"

func TestMisread(t *testing.T) {
	for sheet, want := range map[string]bool{
		// GBK read as Big5, then partly simplified
		`{"album":"轂誧陎釱 [忑唳]","performer":"无攷","tracks":[{"no":1,"title":"諾楞摒","performer":"无攷"},{"no":2,"title":"Never knows tomorrow","performer":"无攷"},{"no":3,"title":"婓躂陎","performer":"无攷"},{"no":4,"title":"疑疑華","performer":"无攷"},{"no":5,"title":"僩⑧ヤ景","performer":"无攷"},{"no":6,"title":"Baby ㄛ坏抉 扼志我忱忘扶我攸","performer":"无攷"},{"no":10,"title":"ⅸ歇眳繚","performer":"无攷"},{"no":11,"title":"ラ啞眳爛","performer":"无攷"},{"no":12,"title":"轂誧陎釱","performer":"无攷"}]}`: true,
		`{"album":"轂誧陎釱 [忑唳]","performer":"无攷","tracks":[{"no":1,"title":"諾楞摒"},{"no":2,"title":"婓躂陎"},{"no":3,"title":"Baby ㄛ坏抉 扼志我忱忘扶我攸"}]}`:          true,
		`{"album":"淡淡幽情","performer":"鄧麗君","tracks":[{"no":1,"title":"獨上西樓"},{"no":2,"title":"但願人長久"},{"no":3,"title":"幾多愁"},{"no":4,"title":"芳草無情"}]}`: false,
		`{"album":"爱相随","performer":"周华健","tracks":[{"no":1,"title":"爱相随"},{"no":2,"title":"让我欢喜让我忧"}]}`:                                                false,
		`{"album":"Thriller","performer":"Michael Jackson","tracks":[{"no":1,"title":"Beat It"}]}`:                                                      false,
	} {
		if got := misread(sheet); got != want {
			t.Errorf("%v, want %v: %s", got, want, sheet)
		}
	}
}
