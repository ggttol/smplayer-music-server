// Package t2s converts traditional Chinese to simplified with OpenCC's
// dictionaries (TSPhrases.txt, TSCharacters.txt from OpenCC 1.1.9,
// Apache-2.0): the longest phrase first, else character by character.
package t2s

import (
	"bufio"
	_ "embed"
	"strings"
	"sync"
	"unicode"
)

//go:embed TSCharacters.txt
var charsTxt string

//go:embed TSPhrases.txt
var phrasesTxt string

var dict struct {
	once    sync.Once
	chars   map[rune]string
	phrases map[string]string
	max     int // longest phrase, in characters
}

func load() {
	dict.chars = map[rune]string{}
	dict.phrases = map[string]string{}
	read := func(txt string, f func(k, v string)) {
		sc := bufio.NewScanner(strings.NewReader(txt))
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), "\t")
			if !ok {
				continue
			}
			if v, _, _ = strings.Cut(v, " "); v != "" {
				f(k, v) // the first candidate is the usual one
			}
		}
	}
	read(charsTxt, func(k, v string) {
		if r := []rune(k); len(r) == 1 {
			dict.chars[r[0]] = v
		}
	})
	read(phrasesTxt, func(k, v string) {
		dict.phrases[k] = v
		dict.max = max(dict.max, len([]rune(k)))
	})
}

// Convert returns s in simplified Chinese.
func Convert(s string) string {
	dict.once.Do(load)
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); {
		done := false
		for n := min(dict.max, len(rs)-i); n >= 2; n-- {
			if v, ok := dict.phrases[string(rs[i:i+n])]; ok {
				b.WriteString(v)
				i += n
				done = true
				break
			}
		}
		if done {
			continue
		}
		if v, ok := dict.chars[rs[i]]; ok {
			b.WriteString(v)
		} else {
			b.WriteRune(rs[i])
		}
		i++
	}
	return b.String()
}

// Foreign reports text with Japanese kana or Korean hangul: its kanji are
// not traditional Chinese and stay as they are.
func Foreign(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return true
		}
	}
	return false
}
