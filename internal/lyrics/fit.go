package lyrics

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reTi      = regexp.MustCompile(`(?m)^\[ti:([^\]]*)\]`)
	reTagLine = regexp.MustCompile(`(?m)^\[[a-zA-Z#]+:[^\]]*\]$`)
)

// A [ti:] that names no song: "清晰版", "主题曲".
var reTiGeneric = regexp.MustCompile(`^(.{0,3}(版|曲)|live|现场)$`)

// Fits tells whether lyrics can belong to this track: their [ti:] does not
// name another song, and a Japanese, Korean or Western song's lyrics are in
// its language, not a Chinese translation alone (region from the artist).
func Fits(lrc, title, artist, region string) (bool, string) {
	if m := reTi.FindStringSubmatch(lrc); m != nil && otherSong(m[1], title, artist) {
		return false, "歌词写的是别的歌：" + strings.TrimSpace(m[1])
	}
	text := reLRCStamp.ReplaceAllString(reTagLine.ReplaceAllString(lrc, ""), "")
	count := func(s string, t ...*unicode.RangeTable) int {
		n := 0
		for _, r := range s {
			if unicode.In(r, t...) {
				n++
			}
		}
		return n
	}
	han, kana, hangul := count(text, unicode.Han), count(text, unicode.Hiragana, unicode.Katakana), count(text, unicode.Hangul)
	bare := reAnyParen.ReplaceAllString(title, "") // "榕树下（北国の春）" is a Chinese cover
	switch {
	case region == "日本" && count(bare, unicode.Hiragana, unicode.Katakana) > 0 && kana < 5 && han > 80:
		return false, "日文歌只有中文歌词"
	case region == "韩国" && count(bare, unicode.Hangul) > 0 && hangul < 5 && han > 80:
		return false, "韩文歌只有中文歌词"
	case region == "欧美" && count(title, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) == 0 && han > 100 && latin(text) < han/5:
		return false, "外文歌只有中文歌词"
	}
	return true, ""
}

func latin(s string) int {
	n := 0
	for _, r := range s {
		if r < 0x80 && unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// otherSong: ti and title are Chinese names with almost no character in
// common ("情人" / "试机五号《试音》序曲"). Either may be "歌名 - 歌手" or carry
// another name in brackets: any part matching is enough. Numbers, pinyin,
// translations, the singer's name and generic words are not names.
func otherSong(ti, title, artist string) bool {
	parts := func(s string) []map[rune]bool {
		var out []map[rune]bool
		add := func(p string) {
			if p = normalize(p); p != "" && p != normalize(artist) && !reTiGeneric.MatchString(p) {
				out = append(out, hanSet(p))
			}
		}
		for _, m := range reAnyParen.FindAllString(s, -1) {
			add(m)
		}
		for _, p := range strings.Split(reAnyParen.ReplaceAllString(s, " "), " - ") {
			add(p)
		}
		return out
	}
	a, b := parts(ti), parts(title)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, x := range a {
		for _, y := range b {
			if len(x) < 2 || len(y) < 2 {
				return false // not a Chinese name: can't tell
			}
			common := 0
			for r := range x {
				if y[r] {
					common++
				}
			}
			if float64(common) >= 0.34*float64(min(len(x), len(y))) {
				return false
			}
		}
	}
	return true
}

var reAnyParen = regexp.MustCompile(`[（(\[【《「][^)）\]】》」]*[)）\]】》」]`)

func hanSet(s string) map[rune]bool {
	m := map[rune]bool{}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			m[r] = true
		}
	}
	return m
}

// Mandarin: the song is a "(国语)" version (title tag, else album name).
func Mandarin(title, album string) bool { return songLang(title, album) == langMandarin }

// SameSong: versions of one song ("容易受伤的女人（国语）", "容易受伤的女人").
func SameSong(a, b string) bool {
	x := baseTitle(a)
	return x != "" && x == baseTitle(b)
}

// SameLyrics: most of a's text is in b, however the lines are split
// (traditional or simplified alike): shared runs of 4 characters.
func SameLyrics(a, b string) bool {
	grams := func(s string) map[string]bool {
		var t strings.Builder
		for _, l := range strings.Split(s, "\n") {
			l = strings.TrimSpace(reLRCStamp.ReplaceAllString(l, ""))
			if l != "" && !reTagLine.MatchString(l) && !reCreditLine.MatchString(l) {
				t.WriteString(normalize(l))
			}
		}
		rs, m := []rune(t.String()), map[string]bool{}
		for i := 0; i+4 <= len(rs); i++ {
			m[string(rs[i:i+4])] = true
		}
		return m
	}
	ga, gb := grams(a), grams(b)
	if len(ga) < 12 {
		return false
	}
	n := 0
	for g := range ga {
		if gb[g] {
			n++
		}
	}
	return 2*n >= len(ga)
}

// SurelyCantonese: a version tagged Cantonese ("(粤语)", "(广东版)"), or
// lyrics in colloquial Cantonese. The lookup's yueMark alone is not enough:
// it is wrong on some Mandarin songs of Hong Kong singers.
func SurelyCantonese(title, album, lrc string) bool {
	return songLang(title, album) == langCantonese || IsCantonese(strings.ReplaceAll(lrc, yueMark, ""))
}
