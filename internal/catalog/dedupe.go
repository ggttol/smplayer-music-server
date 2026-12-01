package catalog

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var reCopySuffix = regexp.MustCompile(`(?i)(\s*[\(（]\s*[1-9]\s*[\)）]|\s*[-_ ]\s*(副本|copy)(\s*\d+)?)+\s*$`)

// stripCopy removes "(1)" / "副本" duplicate markers from a title.
func stripCopy(t string) string {
	if s := strings.TrimSpace(reCopySuffix.ReplaceAllString(t, "")); s != "" {
		return s
	}
	return t
}

// DupKey is dupKey for other packages.
func DupKey(t string) string { return dupKey(t) }

// dupKey normalizes a title for duplicate detection: case, width, spacing
// and punctuation are ignored, version words (Live, Remix, 伴奏…) are kept.
func dupKey(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(stripCopy(t)) {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

var formatPref = map[string]int{"flac": 10, "wav": 8, "ape": 6, "dsf": 5, "dff": 5, "wv": 4, "m4a": 3, "dts": 2, "mp3": 1}

type dupCand struct {
	id         int64
	ext        string
	size       int64
	rate, bits int
	title      string
}

func (c dupCand) score() int64 {
	s := int64(0)
	if IsLossless(c.ext) {
		s += 100000
		if c.bits > 16 || c.rate > 48000 || c.ext == "dsf" || c.ext == "dff" {
			s += 20000
		}
	}
	s += int64(formatPref[c.ext]) * 1000
	return s
}

// dedupeSingles keeps one track per (artist, normalized title) among an
// artist's singles and hides the rest (present=0). Different versions
// ("Live", "Remix", "伴奏") have different titles and are all kept.
func dedupeSingles(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT t.id, t.artist_id, t.title, f.ext, f.size, COALESCE(f.sample_rate,0), COALESCE(f.bits,0)
		FROM tracks t JOIN files f ON f.fid=t.fid
		WHERE t.present=1 AND t.album_id IS NULL AND t.artist_id IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	groups := map[string][]dupCand{}
	for rows.Next() {
		var c dupCand
		var artist int64
		if err := rows.Scan(&c.id, &artist, &c.title, &c.ext, &c.size, &c.rate, &c.bits); err != nil {
			rows.Close()
			return 0, err
		}
		k := dupKey(c.title)
		if k == "" {
			continue
		}
		key := string(rune(0)) + k + "|" + itoa(artist)
		groups[key] = append(groups[key], c)
	}
	rows.Close()
	hidden := 0
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool {
			if a, b := g[i].score(), g[j].score(); a != b {
				return a > b
			}
			if g[i].size != g[j].size {
				return g[i].size > g[j].size
			}
			return g[i].id < g[j].id
		})
		for _, c := range g[1:] {
			if _, err := tx.ExecContext(ctx, `UPDATE tracks SET present=0 WHERE id=?`, c.id); err != nil {
				return hidden, err
			}
			hidden++
		}
		if clean := stripCopy(g[0].title); clean != g[0].title {
			tx.ExecContext(ctx, `UPDATE tracks SET title=? WHERE id=?`, clean, g[0].id)
		}
	}
	return hidden, nil
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
