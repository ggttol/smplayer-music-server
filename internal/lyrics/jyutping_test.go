package lyrics

import (
	"strings"
	"testing"
)

func TestJyutping(t *testing.T) {
	for in, want := range map[string]string{
		"我愛你":         "o oi nei",
		"我爱你":         "o oi nei",
		"銀行":          "an hong",
		"银行":          "an hong",
		"今天我 寒夜裏看雪飄過": "gam tin o  hon ye lui hon xu piu guo",
		"我愛你 baby":    "o oi nei  baby",
		"嗰陣時OK":       "go zan si OK",
	} {
		if got := Jyutping(in); got != want {
			t.Errorf("Jyutping(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestYinyi(t *testing.T) {
	// 拦路雨偏似雪花 饮泣的你冻吗（网易云：lan lou yv pin ci sv fa yam ya di nei dong ma）
	if got := Jyutping("拦路雨偏似雪花 饮泣的你冻吗"); got != "lan lou yu pin ci xu fa  yam ya di nei dong ma" {
		t.Errorf("got %q", got)
	}
	for in, want := range map[string]string{"zeoi": "zui", "seon": "sun", "zoek": "zoe", "gwaa": "gua", "jung": "yong", "zyun": "jun", "cyun": "qun", "kyut": "kyu", "lyun": "lyun", "m": "m", "ng": "ng", "baak": "ba", "faat": "fa"} {
		if got := yinyi(in); got != want {
			t.Errorf("yinyi(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsCantonese(t *testing.T) {
	mandarin := "[00:01.00]天青色等烟雨 而我在等你\n[00:05.00]炊烟袅袅升起 隔江千万里"
	if IsCantonese(mandarin) {
		t.Error("Mandarin lyrics taken as Cantonese")
	}
	if !IsCantonese(yueMark + "\n" + mandarin) {
		t.Error("marked lyrics not taken as Cantonese")
	}
	if !IsCantonese("[00:01.00]我哋唔係好熟 佢冇講過\n[00:05.00]嗰日你同我講嘅說話") {
		t.Error("colloquial Cantonese not detected")
	}
	if IsCantonese("[00:01.00]君の名はまだしらない 嘅咗唔佢冇啲喺嘢") {
		t.Error("Japanese lyrics taken as Cantonese")
	}
	if !isChinese("[00:00.00]作曲 : 来生たかお\n[00:25.54]是误会或是彼此欠缺默契\n[00:30.93]从前情浓如酒却遇著防卫") {
		t.Error("a Japanese composer made Chinese lyrics foreign")
	}
}

func TestAddJyutping(t *testing.T) {
	in := yueMark + "\n[00:00.000] 作词 : 林夕\n[00:21.96]拦路雨偏似雪花 饮泣的你冻吗\n[00:26.46]"
	want := yueMark + "\n[00:00.000] 作词 : 林夕\n[00:21.96]拦路雨偏似雪花 饮泣的你冻吗\n[00:21.96]" +
		Jyutping("拦路雨偏似雪花 饮泣的你冻吗") + "\n[00:26.46]"
	if got := AddJyutping(in); got != want {
		t.Errorf("AddJyutping:\n%s\nwant\n%s", got, want)
	}
	if !strings.HasPrefix(Jyutping("拦路雨"), "lan lou yu") {
		t.Errorf("Jyutping(拦路雨) = %q", Jyutping("拦路雨"))
	}
	bi := yueMark + "\n[00:01.00]喜欢你\n[00:01.00]I like you"
	if AddJyutping(bi) != bi {
		t.Error("bilingual lyrics changed")
	}
	plain := yueMark + "\n我哋唔係好熟"
	if AddJyutping(plain) != plain {
		t.Error("unsynced lyrics changed")
	}
}

func TestMergeTranslation(t *testing.T) {
	orig := "[ti:Song]\n[00:01.50]Hello\n[00:04.000]World\n[00:07.00]Again"
	trans := "[by:someone]\n[00:01.500]你好\n[00:04.00]世界\n[00:07.00]//"
	want := "[ti:Song]\n[00:01.50]Hello\n[00:01.50]你好\n[00:04.000]World\n[00:04.000]世界\n[00:07.00]Again"
	if got := mergeTranslation(orig, trans); got != want {
		t.Errorf("mergeTranslation:\n%s\nwant\n%s", got, want)
	}
	if got := mergeTranslation(orig, " "); got != orig {
		t.Errorf("empty translation changed lyrics: %q", got)
	}
}
