package lyrics

import "testing"

func TestFits(t *testing.T) {
	zh := "[00:01.00]谁在我未全醒时静静的亲亲我 困扰中给我支持冰封中送我火 谁令我绝无可疑活著多么不错 你眼睛给我歌词填活这生命歌 知不知许多许多你的片断 每一天每一天都在我心中打转 我爱你爱不完"
	for _, c := range []struct {
		lrc, title, artist, region string
		want                       bool
	}{
		{"[ti:试机五号《试音》序曲]\n" + zh, "情人", "夏韶声", "", false},
		{"[ti:你那么爱他 (Live)]\n" + zh, "我的爱情没有合约", "林隆璇", "", false},
		{"[ti:天蠶變]\n" + zh, "天蚕变", "关正杰", "", true},
		{"[ti:清晰版]\n" + zh, "月亮船", "卓依婷", "", true},
		{"[ti:1238478]\n" + zh, "我设计一万种方式遇见你", "许飞", "", true},
		{"[ti:海来阿木]\n" + zh, "月亮妈妈", "海来阿木", "", true},
		{"[ti:人约黄昏后]\n" + zh, "人约黄昏后 - 「词牌：生查子」(宋)", "邓丽君", "", true},
		{"[ti:甜蜜蜜 - 邓丽君金曲交响演唱会]\n" + zh, "甜蜜蜜", "张靓颖", "", true},
		{"[ti:定风波]\n" + zh, "定风波 - 赵鹏", "群星", "", true},
		{"[ti:远くかち爱をニめこ (请你别再找我)]\n" + zh, "请你别再找我", "邓丽君", "", true},
		{"[ti:悲歌]\n" + zh, "波泰西尼《悲歌》", "群星", "", true},
		{"[ti:唯美伴奏]\n" + zh, "橄榄树", "", "", false},
		{zh + zh, "愛してるばんざーい！", "μ's", "日本", false},
		{zh + zh, "榕树下（北国の春）", "谢采妘", "日本", true},
		{zh + zh, "Wasted Years", "Maroon 5", "欧美", false},
		{zh + zh, "Wasted Years", "某人", "", true},
	} {
		if got, why := Fits(c.lrc, c.title, c.artist, c.region); got != c.want {
			t.Errorf("%s: %v %s", c.title, got, why)
		}
	}
}

func TestSameLyrics(t *testing.T) {
	yue := "[00:01.00]人漸醉了夜更深\n[00:05.00]在這一刻多麼接近\n[00:09.00]思想彷似在搖撼\n[00:13.00]矛盾也更深\n[00:17.00]曾被破碎過的心"
	if !SameLyrics("[00:02.00]人渐醉了夜更深\n[00:06.00]在这一刻多么接近\n[00:10.00]思想仿似在摇撼\n[00:14.00]矛盾也更深\n[00:18.00]曾被破碎过的心", yue) {
		t.Error("same lyrics")
	}
	if !SameLyrics("[00:02.00]人渐醉了夜更深 在这一刻多么接近\n[00:10.00]思想仿似在摇撼 矛盾也更深\n[00:18.00]曾被破碎过的心", yue) {
		t.Error("lines split otherwise")
	}
	if SameLyrics("[00:02.00]留着你隔夜的吻\n[00:06.00]感觉心里的余温\n[00:10.00]想要再走近\n[00:14.00]靠近我的女人\n[00:18.00]寂寞的女人", yue) {
		t.Error("other lyrics")
	}
	if !SameSong("容易受伤的女人（国语）", "容易受伤的女人") || !Mandarin("光辉岁月", "国语怀念精选") {
		t.Error("SameSong / Mandarin")
	}
}
