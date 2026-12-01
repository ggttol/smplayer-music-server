package catalog

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reTrackNo = regexp.MustCompile(`^\s*(?:CD\s*\d+\s*[-_.]\s*)?(\d{1,3})(?:\s*[.\-_、．]\s*|\s+)(\S.*)$`)
	reDiscNum = regexp.MustCompile(`(?i)(?:CD|DISC|VOL\.?|碟)\s*0*(\d{1,2})`)
	spaces    = regexp.MustCompile(`\s+`)
)

// Browser-playable containers that can be proxied without transcoding.
var directExt = map[string]string{
	"mp3":  "audio/mpeg",
	"flac": "audio/flac",
	"wav":  "audio/wav",
	"m4a":  "audio/mp4",
	"aac":  "audio/aac",
	"ogg":  "audio/ogg",
	"opus": "audio/ogg",
	"mp4":  "video/mp4",
	"m4v":  "video/mp4",
	"webm": "video/webm",
}

// DirectMIME returns the MIME type when ext can be served as-is.
func DirectMIME(ext string) (string, bool) {
	m, ok := directExt[strings.ToLower(ext)]
	return m, ok
}

var losslessExt = map[string]bool{"flac": true, "wav": true, "ape": true, "dsf": true, "dff": true, "wv": true, "aiff": true, "alac": true}

func IsLossless(ext string) bool { return losslessExt[strings.ToLower(ext)] }

func stem(name string) string {
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext)
}

// splitTrackNo extracts a leading track number ("01 只想一生跟你走"). A number
// glued to Latin letters ("4inlove") is part of the title, not a track number.
func splitTrackNo(s string) (int, string) {
	m := reTrackNo.FindStringSubmatch(s)
	if m == nil {
		return 0, s
	}
	n, _ := strconv.Atoi(m[1])
	if n == 0 || n > 199 {
		return 0, s
	}
	return n, strings.TrimSpace(m[2])
}

// cleanTitle derives a display title from the catalog title or file name.
func cleanTitle(title, fileName, artist string) (string, int) {
	t := strings.TrimSpace(title)
	if t == "" {
		t = stem(fileName)
	}
	no, rest := splitTrackNo(t)
	t = rest
	// "歌名 - 艺人" / "艺人 - 歌名": drop the side that names the artist(s).
	if artist != "" {
		for _, sep := range []string{" - ", " – ", "－", "-"} {
			a, b, ok := strings.Cut(t, sep)
			if !ok {
				continue
			}
			a, b = strings.TrimSpace(a), strings.TrimSpace(b)
			switch {
			case b != "" && namesArtist(a, artist):
				t = b
			case a != "" && namesArtist(b, artist):
				t = a
			default:
				continue
			}
			break
		}
	}
	t = spaces.ReplaceAllString(strings.TrimSpace(t), " ")
	if t == "" {
		t = stem(fileName)
	}
	return t, no
}

var reArtistSep = regexp.MustCompile(`\s*(?:[;；,，、/&＆]|\s+feat\.?\s+|\s+ft\.?\s+)\s*`)

// namesArtist reports whether side is the artist or a list starting with /
// containing the artist ("周杰伦;梁心颐", "张学友&汤宝如", "华语群星").
func namesArtist(side, artist string) bool {
	if strings.EqualFold(side, artist) {
		return true
	}
	for _, p := range reArtistSep.Split(side, -1) {
		if strings.EqualFold(strings.TrimSpace(p), artist) {
			return true
		}
	}
	return strings.HasSuffix(side, artist) && (artist == "群星" || strings.HasSuffix(artist, "群星"))
}

// discNumbers maps raw disc labels of one album ("CD2", "舞台30年VOL.4 …") to
// 1-based numbers: explicit numbers win, otherwise label order.
func discNumbers(labels []string) map[string]int {
	out := map[string]int{"": 0}
	var unnumbered []string
	for _, l := range labels {
		if l == "" {
			continue
		}
		if m := reDiscNum.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			out[l] = n
		} else {
			unnumbered = append(unnumbered, l)
		}
	}
	sort.Strings(unnumbered)
	for i, l := range unnumbered {
		out[l] = i + 1
	}
	return out
}

// parseArtists decodes the catalog's JSON all_artists list.
func parseArtists(raw string) []string {
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}
