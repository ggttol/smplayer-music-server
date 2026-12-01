package lyrics

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Cantonese lyrics get a Jyutping line under each line, at the same
// timestamp, the way translations are shown (see mergeTranslation).

// jyutping.txt.gz is made by gen_jyutping.py: each character's usual reading
// and the words read differently from their characters, in traditional and
// simplified forms.
//
//go:embed jyutping.txt.gz
var jyutpingGz []byte

var jp struct {
	once sync.Once
	dict map[string]string
	max  int // longest word, in characters
}

func jyutpingDict() (map[string]string, int) {
	jp.once.Do(func() {
		jp.dict = map[string]string{}
		zr, err := gzip.NewReader(bytes.NewReader(jyutpingGz))
		if err != nil {
			return
		}
		sc := bufio.NewScanner(zr)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), "\t")
			if !ok {
				continue
			}
			jp.dict[k] = v
			if n := utf8.RuneCountInString(k); n > jp.max {
				jp.max = n
			}
		}
		jp.max = min(jp.max, 8)
	})
	return jp.dict, jp.max
}

// Jyutping transliterates text the way Chinese lyric apps do (音译): each
// character's Jyutping respelled for readers of Pinyin (see yinyi), Latin
// words and numbers kept, punctuation and spaces splitting phrases.
func Jyutping(text string) string {
	dict, max := jyutpingDict()
	var b strings.Builder
	gap := false
	add := func(s string) {
		if b.Len() > 0 {
			if gap {
				b.WriteString("  ")
			} else {
				b.WriteByte(' ')
			}
		}
		b.WriteString(s)
		gap = false
	}
	var run []rune
	var word strings.Builder
	flush := func() {
		for _, s := range segment(run, dict, max) {
			add(s)
		}
		run = run[:0]
		if word.Len() > 0 {
			add(word.String())
			word.Reset()
		}
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			if word.Len() > 0 {
				flush()
			}
			run = append(run, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'':
			if len(run) > 0 {
				flush()
			}
			word.WriteRune(r)
		default:
			flush()
			gap = b.Len() > 0
		}
	}
	flush()
	return b.String()
}

// segment splits a run of characters into the fewest dictionary words
// (preferring longer ones) and returns their syllables.
func segment(rs []rune, dict map[string]string, max int) []string {
	n := len(rs)
	if n == 0 {
		return nil
	}
	cost := make([]int, n+1)
	next := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		cost[i], next[i] = cost[i+1]+1, i+1
		for l := 2; l <= max && i+l <= n; l++ {
			if _, ok := dict[string(rs[i:i+l])]; ok && cost[i+l]+1 <= cost[i] {
				cost[i], next[i] = cost[i+l]+1, i+l
			}
		}
	}
	var out []string
	for i := 0; i < n; i = next[i] {
		w := string(rs[i:next[i]])
		if r, ok := dict[w]; ok {
			for _, syl := range strings.Fields(r) {
				out = append(out, yinyi(strings.TrimRight(syl, "123456")))
			}
		} else {
			out = append(out, w) // not in the dictionary: keep the character
		}
	}
	return out
}

var jpInitials = []string{"gw", "kw", "ng", "b", "p", "m", "f", "d", "t", "n", "l", "g", "k", "h", "w", "z", "c", "s", "j"}

// yinyi respells a toneless Jyutping syllable the way it reads in Pinyin, as
// NetEase's 音译 lyrics do: 雨 jyu → yu, 雪 syut → xu, 我 ngo → o, 冻 dung →
// dong, 花 faa → fa, 追 zeoi → zui. Final p/t/k are dropped (unreleased when
// sung), ng- too.
func yinyi(syl string) string {
	switch syl {
	case "m", "ng", "hm", "hng":
		return syl
	}
	ini := ""
	for _, i := range jpInitials {
		if strings.HasPrefix(syl, i) && len(syl) > len(i) {
			ini = i
			break
		}
	}
	fin := syl[len(ini):]
	switch ini {
	case "ng":
		ini = ""
	case "j":
		ini = "y"
	case "gw":
		ini = "gu"
	case "kw":
		ini = "ku"
	}
	if strings.HasPrefix(fin, "yu") { // ü: yu, ju, qu, xu like Pinyin; kyu, lyun after others
		rest := strings.TrimRight(fin[2:], "t")
		switch ini {
		case "z":
			return "ju" + rest
		case "c":
			return "qu" + rest
		case "s":
			return "xu" + rest
		case "", "y":
			return "yu" + rest
		}
		return ini + "yu" + rest
	}
	switch {
	case fin == "uk":
		fin = "o"
	case strings.HasPrefix(fin, "eoi"):
		fin = "ui"
	case strings.HasPrefix(fin, "eo"): // eon, eot
		fin = "u" + strings.TrimRight(fin[2:], "t")
	case strings.HasPrefix(fin, "oe"): // oek, oeng
		fin = strings.TrimRight(fin, "k")
	case fin == "ung":
		fin = "ong"
	default:
		if n := len(fin); n > 1 && strings.ContainsRune("ptk", rune(fin[n-1])) {
			fin = fin[:n-1]
		}
		fin = strings.Replace(fin, "aa", "a", 1)
	}
	return ini + fin
}

// yueMark tags lyrics known to be Cantonese (NetEase has a romanization for
// the song); players skip unknown [xx:] tags.
const yueMark = "[la:yue]"

// Characters only written Cantonese uses.
const colloquial = "嘅咗唔佢冇啲喺嘢咁乜嚟嗰哋喎囉咩噉睇攞嬲嘞㗎揾搵冚啱瞓諗谂"

// isChinese: lyrics mostly in Chinese characters, not Japanese or Korean
// (a few kana are fine: a Japanese composer in the credits).
func isChinese(s string) bool {
	han, other := 0, 0
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			other++
		case unicode.Is(unicode.Han, r):
			han++
		}
	}
	return han >= 10 && other*5 < han
}

// IsCantonese reports whether lyrics should get Jyutping: marked by the
// lookup, or written in colloquial Cantonese.
func IsCantonese(lrc string) bool {
	if strings.Contains(lrc, yueMark) {
		return true
	}
	if !isChinese(lrc) {
		return false
	}
	n := 0
	for _, r := range lrc {
		if strings.ContainsRune(colloquial, r) {
			n++
		}
	}
	return n >= 3
}

var (
	reLRCStamp = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	// credits such as "作词 : 林夕"
	reCredit = regexp.MustCompile(`^[^:：]{1,8}\s*[:：]`)
)

func stampMs(m []string) int {
	mm, _ := strconv.Atoi(m[1])
	ss, _ := strconv.Atoi(m[2])
	frac := 0
	if m[3] != "" {
		frac, _ = strconv.Atoi((m[3] + "00")[:3])
	}
	return mm*60000 + ss*1000 + frac
}

// lrcLine splits an LRC line into its timestamps and text.
func lrcLine(l string) ([][]string, string) {
	return reLRCStamp.FindAllStringSubmatch(l, -1), strings.TrimSpace(reLRCStamp.ReplaceAllString(l, ""))
}

// bilingual reports whether some timestamp already has two lines of text.
func bilingual(lrc string) bool {
	seen := map[int]bool{}
	for _, l := range strings.Split(lrc, "\n") {
		stamps, text := lrcLine(l)
		if text == "" {
			continue
		}
		for _, m := range stamps {
			if t := stampMs(m) / 10; seen[t] {
				return true
			} else {
				seen[t] = true
			}
		}
	}
	return false
}

// AddJyutping puts a Jyutping line under every Chinese line of synced
// Cantonese lyrics. Lyrics that are not Cantonese, not synced or already
// bilingual come back unchanged.
func AddJyutping(lrc string) string {
	lrc = strings.ReplaceAll(lrc, "\r", "")
	if !IsSynced(lrc) || !IsCantonese(lrc) || bilingual(lrc) {
		return lrc
	}
	var b strings.Builder
	for _, l := range strings.Split(lrc, "\n") {
		b.WriteString(l)
		b.WriteByte('\n')
		stamps, text := lrcLine(l)
		if len(stamps) == 0 || reCredit.MatchString(text) || !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			continue
		}
		for _, m := range stamps {
			b.WriteString(m[0])
		}
		b.WriteString(Jyutping(text))
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// mergeTranslation puts each translated line right under the original line
// with the same timestamp: the bilingual LRC all the players here show as a
// line with its translation.
func mergeTranslation(orig, trans string) string {
	tr := map[int]string{}
	for _, l := range strings.Split(strings.ReplaceAll(trans, "\r", ""), "\n") {
		stamps, text := lrcLine(l)
		if text == "" || text == "//" {
			continue
		}
		for _, m := range stamps {
			tr[stampMs(m)/10] = text
		}
	}
	if len(tr) == 0 {
		return orig
	}
	var b strings.Builder
	n := 0
	for _, l := range strings.Split(strings.ReplaceAll(orig, "\r", ""), "\n") {
		b.WriteString(l)
		b.WriteByte('\n')
		stamps, text := lrcLine(l)
		if len(stamps) == 0 || text == "" {
			continue
		}
		t, ok := tr[stampMs(stamps[0])/10]
		if !ok || t == text {
			continue
		}
		for _, m := range stamps {
			b.WriteString(m[0])
		}
		b.WriteString(t)
		b.WriteByte('\n')
		n++
	}
	if n == 0 {
		return orig
	}
	return strings.TrimRight(b.String(), "\n")
}
