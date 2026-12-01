// Package pinyinx derives sort keys, A–Z index letters, pinyin search text
// and a coarse region guess from artist / title strings.
package pinyinx

import (
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Fold drops accents: "Céline" -> "Celine".
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return out
}

// Names joins an artist's other names (translations, aliases) into search
// text, adding accent-free forms and forms without the dots and spaces of
// transliterations, so "席琳迪翁" finds "席琳·迪翁".
func Names(name string, aliases []string) string {
	seen := map[string]bool{strings.ToLower(name): true}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	for _, n := range append([]string{name}, aliases...) {
		add(n)
		add(Fold(n))
		add(strings.NewReplacer("·", "", "・", "", "•", "", "‧", "", " ", "").Replace(n))
	}
	return strings.Join(out, " ")
}

var args = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	a.Fallback = func(r rune, a pinyin.Args) []string { return []string{string(r)} }
	return a
}()

// syllables returns one lower-case token per rune: pinyin for Han characters,
// the lower-cased character otherwise.
func syllables(s string) []string {
	out := make([]string, 0, len(s))
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			if p := pinyin.SinglePinyin(r, args); len(p) > 0 && p[0] != "" {
				out = append(out, p[0])
				continue
			}
		}
		out = append(out, strings.ToLower(string(r)))
	}
	return out
}

// Sort returns a key that orders Han names by pinyin alongside Latin names.
func Sort(s string) string {
	return strings.Join(syllables(strings.TrimSpace(s)), "")
}

// Initial returns the A–Z index letter or "#".
func Initial(s string) string {
	for _, r := range strings.TrimSpace(s) {
		if unicode.Is(unicode.Han, r) {
			if p := pinyin.SinglePinyin(r, args); len(p) > 0 && p[0] != "" {
				return strings.ToUpper(p[0][:1])
			}
			return "#"
		}
		if r < 128 && unicode.IsLetter(r) {
			return strings.ToUpper(string(r))
		}
		if unicode.IsSpace(r) || strings.ContainsRune("([{<\"'《【「", r) {
			continue
		}
		return "#"
	}
	return "#"
}

// Search returns "fullpinyin initials" for strings containing Han characters,
// so both "zhoujielun" and "zjl" match; empty for non-Han strings.
func Search(s string) string {
	hasHan := false
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			hasHan = true
			break
		}
	}
	if !hasHan {
		return ""
	}
	var full, ini strings.Builder
	for _, syl := range syllables(s) {
		if syl == "" || strings.TrimSpace(syl) == "" {
			continue
		}
		r := []rune(syl)[0]
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		full.WriteString(syl)
		ini.WriteRune(r)
	}
	return full.String() + " " + ini.String()
}

// Region guesses an artist region from its script. Han cannot distinguish
// Mandarin from Cantonese; that refinement is left to manual edits.
func Region(name string) string {
	var han, kana, hangul, latin int
	for _, r := range name {
		switch {
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			kana++
		case unicode.Is(unicode.Han, r):
			han++
		case r < 128 && unicode.IsLetter(r):
			latin++
		}
	}
	switch {
	case hangul > 0:
		return "韩国"
	case kana > 0:
		return "日本"
	case han > 0:
		return "华语"
	case latin > 0:
		return "欧美"
	}
	return "其他"
}
