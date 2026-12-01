// Package lyrics finds lyrics online (LRCLIB, NetEase, QQ Music, Kugou),
// ported from JTplayer's OnlineLyrics.swift: query all providers, rank by
// title / artist / duration similarity, prefer time-synced lyrics. NetEase
// adds Chinese translations and tells Cantonese songs apart (jyutping.go).
package lyrics

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"smplayer/internal/cue"
	"smplayer/internal/proxycfg"
	"smplayer/internal/t2s"
)

type Result struct {
	Provider string
	Key      string
	Title    string
	Artist   string
	Duration float64 // seconds, 0 unknown
	Synced   string
	Plain    string
	Instr    bool
	Loaded   bool
	// NetEase only: Synced has the translation merged in; the song has a
	// romanization while its lyrics are Chinese, i.e. it is Cantonese
	Translated bool
	Yue        bool
	// QQ Music only: the song's album and language (0 Mandarin, 1 Cantonese,
	// 5 English, …)
	Album string
	Lang  int
}

type Online struct {
	Direct *http.Client // China providers
	Proxy  *http.Client // LRCLIB (overseas), may equal Direct

	reqs, errs  atomic.Int64 // requests made and failed (network, HTTP status)
	refused     atomic.Int64 // NetEase / QQ Music requests failed or refused (a ban answers HTTP 200 with an error code)
	lastRefusal atomic.Value // string: which request and why

	qqMu   sync.Mutex
	qqNext time.Time // QQ Music answers code 2001 to more than about a request every 5 s

	qqRest   atomic.Int64 // unix ns: QQ Music refused a search, the fallback rests till then
	qqMissed atomic.Int64 // fallback searches QQ Music refused or was resting for
}

const qqRestFor = 10 * time.Minute

// QQMissed counts the songs QQ Music was not asked about (refused or resting).
func (o *Online) QQMissed() int64 { return o.qqMissed.Load() }

const qqGap = 5 * time.Second

// qqWait holds a QQ Music request until its turn.
func (o *Online) qqWait(ctx context.Context) error {
	o.qqMu.Lock()
	wait := time.Until(o.qqNext)
	o.qqNext = time.Now().Add(max(wait, 0) + qqGap)
	o.qqMu.Unlock()
	if wait <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// LastRefusal tells which NetEase / QQ Music request failed last, and how.
func (o *Online) LastRefusal() string {
	s, _ := o.lastRefusal.Load().(string)
	return s
}

// Counts returns how many requests were made, failed, and how many of
// NetEase's and QQ Music's failed or were refused, so far.
func (o *Online) Counts() (reqs, errs, refused int64) {
	return o.reqs.Load(), o.errs.Load(), o.refused.Load()
}

// cnFailed records the outcome of a NetEase or QQ Music request: err from
// the request, ok whether its answer carried a success code.
// A request cut short by the caller (the lookup's own deadline) does not
// count as refused. code is the answer's error code.
func (o *Online) cnFailed(what string, err error, ok bool, code int) bool {
	if err == nil && ok {
		return false
	}
	if err == nil {
		o.errs.Add(1)
		o.lastRefusal.Store(fmt.Sprintf("%s code %d", what, code))
	} else if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		o.lastRefusal.Store(what + " " + err.Error())
	} else {
		return true
	}
	o.refused.Add(1)
	return true
}

func NewOnline(proxy string) *Online {
	direct := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}
	// the proxy can be changed while running (proxycfg): asked per request
	if proxy != "" {
		proxycfg.Set(proxy)
	}
	return &Online{Direct: direct, Proxy: &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{Proxy: proxycfg.Func}}}
}

var reLRCTime = regexp.MustCompile(`\[\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?\]`)

// IsSynced reports whether text carries LRC timestamps.
func IsSynced(s string) bool { return len(reLRCTime.FindAllStringIndex(s, 3)) >= 2 }

// normalize compares names: case, spaces, punctuation and traditional /
// simplified characters do not matter.
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t2s.Convert(s)) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		// fold full-width ASCII
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		b.WriteRune(r)
	}
	return b.String()
}

var reLead = regexp.MustCompile(`^\d{1,3}\s*[.\-_、 ]\s*`)
var reParen = regexp.MustCompile(`\s*[（(\[【][^)）\]】]*(Live|live|现场|版|Remix|remix|伴奏|DJ|国语|國語|粤语|粵語|普通话)[^)）\]】]*[)）\]】]\s*`)

// A "(国语)" song is the Mandarin version of a Cantonese one (or the other way
// round): same title and singer, other lyrics. The tag in the title, else in
// the album name, says which one is wanted.
const (
	langAny = iota
	langMandarin
	langCantonese
)

var (
	reTagMandarin  = regexp.MustCompile(`[（(\[【][^)）\]】]*(国语|國語|普通话|普通話)`)
	reTagCantonese = regexp.MustCompile(`[（(\[【][^)）\]】]*(粤语|粵語|广东|廣東)`)
	reMandarin     = regexp.MustCompile(`国语|國語|普通话|普通話`)
	reCantonese    = regexp.MustCompile(`粤语|粵語|广东话|廣東話|(?i)cantonese`)
)

// titleLang reads the language tag of a title: "(国语)", "(粤语版)".
func titleLang(title string) int {
	switch m, c := reTagMandarin.MatchString(title), reTagCantonese.MatchString(title); {
	case m && !c:
		return langMandarin
	case c && !m:
		return langCantonese
	}
	return langAny
}

// songLang: the title's tag, else an album named for one language
// ("国语精选"; not "国粤语精选").
func songLang(title, album string) int {
	if l := titleLang(title); l != langAny {
		return l
	}
	switch m, c := reMandarin.MatchString(album), reCantonese.MatchString(album); {
	case m && !c:
		return langMandarin
	case c && !m && !strings.Contains(album, "国粤") && !strings.Contains(album, "國粵"):
		return langCantonese
	}
	return langAny
}

// langOK: a found result can be the version wanted. A Mandarin version needs
// a result that says so (its tag), or NetEase lyrics that are not Cantonese
// (NetEase gives Cantonese lyrics a romanization): an untagged one elsewhere
// is most often the Cantonese original.
func langOK(r Result, lang int) bool {
	tag := titleLang(r.Title)
	switch lang {
	case langMandarin:
		if tag == langCantonese || r.Yue || IsCantonese(r.Synced+r.Plain) {
			return false
		}
		return tag == langMandarin || r.Provider == "netease" && r.Loaded
	case langCantonese:
		return tag != langMandarin
	}
	return true
}

// Clean strips track numbers and "artist - " prefixes.
func Clean(title, artist string) (string, string) {
	title = strings.TrimSpace(reLead.ReplaceAllString(strings.TrimSpace(title), ""))
	artist = strings.TrimSpace(artist)
	if l, r, ok := strings.Cut(title, " - "); ok {
		l, r = strings.TrimSpace(l), strings.TrimSpace(r)
		if artist == "" || normalize(l) == normalize(artist) {
			if artist == "" {
				artist = l
			}
			title = r
		}
	}
	if t := strings.TrimSpace(reParen.ReplaceAllString(title, "")); t != "" {
		title = t
	}
	if a, _, ok := strings.Cut(artist, " / "); ok {
		artist = a
	}
	return title, artist
}

// Find returns the best lyrics and provider name, or "" if none. Foreign
// lyrics come with NetEase's Chinese translation when it has one; Cantonese
// ones carry yueMark.
func (o *Online) Find(ctx context.Context, title, artist, album, region string, duration float64) (string, string) {
	lang := songLang(title, album)
	fits := func(lrc string) bool { ok, _ := Fits(lrc, title, artist, region); return ok }
	title, artist = Clean(title, artist)
	if title == "" {
		return "", ""
	}
	text, from, found := o.find(ctx, title, artist, album, duration, lang, fits)
	if text == "" {
		return "", ""
	}
	switch {
	case !isChinese(text):
		if from == "netease" {
			break
		}
		if r, ok := o.neteaseMatch(ctx, title, artist, duration, found); ok && r.Translated {
			return r.Synced, r.Provider
		}
	case IsSynced(text) && !IsCantonese(text) && lang != langMandarin:
		if lang == langCantonese || o.cantonese(ctx, title, artist, album, found) {
			return yueMark + "\n" + text, from
		}
	}
	return text, from
}

// MarkCantonese adds yueMark to Chinese lyrics found elsewhere (a sidecar
// .lrc, tags) when the song is known to be Cantonese (see cantonese).
func (o *Online) MarkCantonese(ctx context.Context, title, artist, album string, lrc string) string {
	if !IsSynced(lrc) || !isChinese(lrc) || IsCantonese(lrc) {
		return lrc
	}
	lang := songLang(title, album)
	if title, artist = Clean(title, artist); title == "" || lang == langMandarin {
		return lrc
	}
	if lang == langCantonese || o.cantonese(ctx, title, artist, album, nil) {
		return yueMark + "\n" + lrc
	}
	return lrc
}

// Album names that say the songs are Cantonese.
var yueAlbum = []string{"粤语", "粵語", "广东话", "廣東話", "cantonese"}

// cantonese tells whether a song with Chinese lyrics is sung in Cantonese:
// its album says so; else the language QQ Music gives the same song (the
// version on the same album, or what most versions say); else NetEase has a
// romanization for it (any version: live, remaster). found holds earlier
// search results, nil to search now.
func (o *Online) cantonese(ctx context.Context, title, artist, album string, found []Result) bool {
	al := strings.ToLower(album)
	for _, k := range yueAlbum {
		if strings.Contains(al, k) {
			return true
		}
	}
	if lang, ok := o.qqLanguage(ctx, title, artist, album, found); ok {
		return lang == 1
	}
	return o.neteaseYue(ctx, title, artist, found)
}

// baseTitle compares titles without "(Live)", "(Remix)" and the like.
func baseTitle(s string) string { return normalize(reParen.ReplaceAllString(s, "")) }

// sameArtist: one name contains the other ("李克勤" in "李克勤/谭咏麟").
func sameArtist(a, b string) bool {
	a, b = normalize(a), normalize(b)
	return b == "" || a != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}

func (o *Online) qqLanguage(ctx context.Context, title, artist, album string, found []Result) (int, bool) {
	var cands []Result
	if found == nil {
		cands, _ = o.qqSearch(ctx, strings.TrimSpace(artist+" "+title))
	}
	for _, r := range found {
		if r.Provider == "qq" {
			cands = append(cands, r)
		}
	}
	return langVote(cands, title, artist, album)
}

// Language asks QQ Music which language a song is sung in (its codes: 0
// Mandarin, 1 Cantonese, …); ok false when it does not know the song, err
// when it failed or refused.
func (o *Online) Language(ctx context.Context, title, artist, album string) (int, bool, error) {
	if title, artist = Clean(title, artist); title == "" {
		return 0, false, nil
	}
	cands, err := o.qqSearch(ctx, strings.TrimSpace(artist+" "+title))
	if err != nil {
		return 0, false, err
	}
	l, ok := langVote(cands, title, artist, album)
	return l, ok, nil
}

// SongKey is the same for versions of one song by one singer.
func SongKey(title, artist string) string {
	title, artist = Clean(title, artist)
	return baseTitle(title) + "|" + normalize(artist)
}

// Unmark drops yueMark: the song is not Cantonese after all.
func Unmark(lrc string) string {
	return strings.TrimLeft(strings.Replace(lrc, yueMark, "", 1), "\n")
}

// langVote: the language QQ gives the same song on the same album, else
// what most of its versions say.
func langVote(cands []Result, title, artist, album string) (int, bool) {
	wt, wal := baseTitle(title), normalize(album)
	votes := map[int]int{}
	for _, c := range cands {
		if baseTitle(c.Title) != wt || !sameArtist(c.Artist, artist) {
			continue
		}
		if wal != "" && normalize(c.Album) == wal {
			return c.Lang, true
		}
		votes[c.Lang]++
	}
	best, n, tie := 0, 0, false
	for l, v := range votes {
		switch {
		case v > n:
			best, n, tie = l, v, false
		case v == n:
			tie = true
		}
	}
	return best, n > 0 && !tie
}

func (o *Online) neteaseYue(ctx context.Context, title, artist string, found []Result) bool {
	var cands []Result
	if found == nil {
		cands = o.neteaseSearch(ctx, strings.TrimSpace(artist+" "+title))
	}
	for _, r := range found {
		if r.Provider == "netease" {
			cands = append(cands, r)
		}
	}
	wt, n := baseTitle(title), 0
	for _, c := range cands {
		if baseTitle(c.Title) != wt || !sameArtist(c.Artist, artist) {
			continue
		}
		if o.load(ctx, c).Yue {
			return true
		}
		if n++; n == 3 {
			break
		}
	}
	return false
}

// neteaseMatch loads NetEase's synced lyrics for the same song: same title,
// matching artist, duration within 5 s. found holds earlier search results,
// nil to search now.
func (o *Online) neteaseMatch(ctx context.Context, title, artist string, duration float64, found []Result) (Result, bool) {
	var cands []Result
	if found == nil {
		cands = o.neteaseSearch(ctx, strings.TrimSpace(artist+" "+title))
	}
	for _, r := range found {
		if r.Provider == "netease" {
			cands = append(cands, r)
		}
	}
	wt, wa := normalize(title), normalize(artist)
	for i, c := range rank(cands, title, artist, duration) {
		if i == 3 {
			break
		}
		if normalize(c.Title) != wt {
			continue
		}
		if a := normalize(c.Artist); wa != "" && (a == "" || !strings.Contains(a, wa) && !strings.Contains(wa, a)) {
			continue
		}
		if duration > 0 && c.Duration > 0 && math.Abs(c.Duration-duration) > 5 {
			continue
		}
		if r := o.load(ctx, c); r.Synced != "" {
			return r, true
		}
	}
	return Result{}, false
}

// find is the lookup itself; found is every search result (nil when LRCLIB's
// exact match was taken without searching).
// fits turns down lyrics of another song or language (Fits).
type skipKey struct{}

// WithSkip returns a context in which Find leaves those providers
// (lrclib, netease, kugou, qq) out: "try another source" from the admin console.
func WithSkip(ctx context.Context, providers ...string) context.Context {
	return context.WithValue(ctx, skipKey{}, providers)
}

func skipped(ctx context.Context, provider string) bool {
	list, _ := ctx.Value(skipKey{}).([]string)
	return slices.Contains(list, provider)
}

func (o *Online) find(ctx context.Context, title, artist, album string, duration float64, lang int, fits func(string) bool) (string, string, []Result) {
	plain, plainFrom := "", ""
	if artist != "" && duration > 0 && !skipped(ctx, "lrclib") {
		q := url.Values{"track_name": {title}, "artist_name": {artist}, "duration": {strconv.Itoa(int(math.Round(duration)))}}
		if album != "" {
			q.Set("album_name", album)
		}
		var j map[string]any
		if o.getJSON(ctx, o.Proxy, "https://lrclib.net/api/get?"+q.Encode(), "", &j) == nil {
			if r, ok := lrclibResult(j); ok && !r.Instr && langOK(r, lang) && fits(r.Synced+r.Plain) {
				if r.Synced != "" && good(r.Synced, duration) {
					return r.Synced, "lrclib", nil
				}
				plain, plainFrom = r.Plain, "lrclib"
			}
		}
	}
	keyword := strings.TrimSpace(artist + " " + title)
	type out struct {
		i int
		r []Result
	}
	searches := []func() []Result{
		func() []Result {
			if artist == "" {
				return o.lrclibSearch(ctx, url.Values{"q": {keyword}})
			}
			return o.lrclibSearch(ctx, url.Values{"track_name": {title}, "artist_name": {artist}})
		},
		func() []Result { return o.neteaseSearch(ctx, keyword) },
		func() []Result { return o.kugouSearch(ctx, keyword, duration) },
	}
	results := make([][]Result, len(searches))
	var wg sync.WaitGroup
	for i, f := range searches {
		wg.Add(1)
		go func(i int, f func() []Result) {
			defer wg.Done()
			results[i] = f()
		}(i, f)
	}
	wg.Wait()
	var all []Result
	for _, r := range results {
		all = append(all, r...)
	}
	try := func(rs []Result) (string, string) {
		ranked := rank(rs, title, artist, duration)
		if lang != langAny {
			// the version tagged as wanted first; ones tagged otherwise go
			ranked = slices.DeleteFunc(ranked, func(r Result) bool { t := titleLang(r.Title); return t != langAny && t != lang })
			sort.SliceStable(ranked, func(a, b int) bool { return titleLang(ranked[a].Title) == lang && titleLang(ranked[b].Title) != lang })
		}
		ranked = slices.DeleteFunc(ranked, func(r Result) bool { return skipped(ctx, r.Provider) })
		if len(ranked) > 6 {
			ranked = ranked[:6]
		}
		for _, c := range ranked {
			r := o.load(ctx, c)
			if r.Instr || !langOK(r, lang) || !fits(r.Synced+r.Plain) {
				continue
			}
			if r.Synced != "" && good(r.Synced, duration) {
				return r.Synced, r.Provider
			}
			if plain == "" && r.Plain != "" {
				plain, plainFrom = r.Plain, r.Provider
			}
		}
		return "", ""
	}
	if lrc, from := try(all); lrc != "" {
		return lrc, from, all
	}
	// QQ only when the others have nothing. It throttles easily (code 2001): after a
	// refusal it rests and the caller sees QQMissed go up, to come back later.
	if skipped(ctx, "qq") {
		return plain, plainFrom, all
	}
	if time.Now().UnixNano() < o.qqRest.Load() {
		o.qqMissed.Add(1)
		return plain, plainFrom, all
	}
	qq, err := o.qqSearch(ctx, keyword)
	if err != nil {
		o.qqMissed.Add(1)
		if ctx.Err() == nil {
			o.qqRest.Store(time.Now().Add(qqRestFor).UnixNano())
			o.lastRefusal.Store("QQ 音乐搜索 " + err.Error())
		}
		return plain, plainFrom, all
	}
	all = append(all, qq...)
	if lrc, from := try(qq); lrc != "" {
		return lrc, from, all
	}
	return plain, plainFrom, all
}

// good: synced lyrics that pass Check for this track's length.
func good(lrc string, duration float64) bool {
	_, g, _ := Check(lrc, duration)
	return g == Synced
}

func rank(rs []Result, title, artist string, duration float64) []Result {
	wt, wa := normalize(title), normalize(artist)
	type sc struct {
		r Result
		s float64
		i int
	}
	var list []sc
	for i, r := range rs {
		if r.Instr || (r.Loaded && r.Synced == "" && r.Plain == "") {
			continue
		}
		t := normalize(r.Title)
		if t == "" {
			continue
		}
		s := 0.0
		switch {
		case t == wt:
			s += 4
		case strings.Contains(t, wt) || strings.Contains(wt, t):
			s += 2
		default:
			continue
		}
		artistOK := wa == ""
		if wa != "" {
			a := normalize(r.Artist)
			if a == wa {
				s += 3
				artistOK = true
			} else if a != "" && (strings.Contains(a, wa) || strings.Contains(wa, a)) {
				s += 1.5
				artistOK = true
			}
		}
		if duration > 0 && r.Duration > 0 {
			d := math.Abs(r.Duration - duration)
			if !artistOK && d > 3 {
				continue // another singer's song of the same name
			}
			switch {
			case d <= 3:
				s += 3
			case d <= 10:
				s += 1
			case d > 30:
				s -= 3
			}
		} else if !artistOK {
			continue
		}
		if r.Synced != "" {
			s += 2
		} else if !r.Loaded {
			s += 1.5
		}
		list = append(list, sc{r, s, i})
	}
	sort.SliceStable(list, func(a, b int) bool {
		if list[a].s != list[b].s {
			return list[a].s > list[b].s
		}
		return list[a].i < list[b].i
	})
	out := make([]Result, len(list))
	for i, x := range list {
		out[i] = x.r
	}
	return out
}

func (o *Online) load(ctx context.Context, r Result) Result {
	if r.Loaded {
		return r
	}
	var text, trans string
	switch r.Provider {
	case "netease":
		type lyric struct {
			Lyric string `json:"lyric"`
		}
		var j struct {
			Code    int   `json:"code"`
			Lrc     lyric `json:"lrc"`
			Tlyric  lyric `json:"tlyric"`  // Chinese translation
			Romalrc lyric `json:"romalrc"` // romanization: romaji, or Cantonese
		}
		q := url.Values{"id": {r.Key}, "lv": {"1"}, "tv": {"1"}, "rv": {"1"}}
		if err := o.getJSON(ctx, o.Direct, "https://music.163.com/api/song/lyric?"+q.Encode(), "https://music.163.com/", &j); !o.cnFailed("网易云歌词", err, j.Code == 200, j.Code) {
			text, trans = j.Lrc.Lyric, j.Tlyric.Lyric
			r.Yue = isChinese(text) && strings.TrimSpace(reLRCStamp.ReplaceAllString(j.Romalrc.Lyric, "")) != ""
		}
	case "qq":
		var j struct {
			Lyric string `json:"lyric"`
		}
		if o.getJSON(ctx, o.Direct, "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?"+url.Values{"songmid": {r.Key}, "format": {"json"}, "nobase64": {"1"}}.Encode(), "https://y.qq.com/", &j) == nil {
			text = html.UnescapeString(j.Lyric)
		}
	case "kugou":
		id, ak, ok := strings.Cut(r.Key, "|")
		if ok {
			var j struct {
				Content string `json:"content"`
			}
			q := url.Values{"ver": {"1"}, "client": {"pc"}, "id": {id}, "accesskey": {ak}, "fmt": {"lrc"}, "charset": {"utf8"}}
			if o.getJSON(ctx, o.Direct, "https://lyrics.kugou.com/download?"+q.Encode(), "", &j) == nil {
				if raw, err := base64.StdEncoding.DecodeString(j.Content); err == nil {
					text, _ = cue.Decode(raw)
				}
			}
		}
	}
	r.Loaded = true
	text = strings.TrimSpace(text)
	if text == "" {
		return r
	}
	lines := strings.Count(text, "\n") + 1
	if lines <= 3 && strings.Contains(text, "纯音乐") {
		r.Instr = true
	} else if IsSynced(text) {
		r.Synced = text
		if trans != "" {
			r.Synced = mergeTranslation(text, trans)
			r.Translated = r.Synced != text
		}
		if r.Yue {
			r.Synced = yueMark + "\n" + r.Synced
		}
	} else {
		r.Plain = text
	}
	return r
}

func (o *Online) getJSON(ctx context.Context, c *http.Client, u, referer string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return o.do(c, req, referer, v)
}

func (o *Online) do(c *http.Client, req *http.Request, referer string, v any) error {
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if strings.HasSuffix(req.URL.Hostname(), ".y.qq.com") {
		if err := o.qqWait(req.Context()); err != nil {
			return err
		}
	}
	o.reqs.Add(1)
	resp, err := c.Do(req)
	if err != nil {
		o.errs.Add(1)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		o.errs.Add(1)
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func lrclibResult(j map[string]any) (Result, bool) {
	id, ok := j["id"].(float64)
	if !ok {
		return Result{}, false
	}
	str := func(k string) string {
		s, _ := j[k].(string)
		return strings.TrimSpace(s)
	}
	d, _ := j["duration"].(float64)
	instr, _ := j["instrumental"].(bool)
	t := str("trackName")
	if t == "" {
		t = str("name")
	}
	return Result{Provider: "lrclib", Key: strconv.Itoa(int(id)), Title: t, Artist: str("artistName"), Duration: d,
		Synced: str("syncedLyrics"), Plain: str("plainLyrics"), Instr: instr, Loaded: true}, true
}

func (o *Online) lrclibSearch(ctx context.Context, q url.Values) []Result {
	var list []map[string]any
	if o.getJSON(ctx, o.Proxy, "https://lrclib.net/api/search?"+q.Encode(), "", &list) != nil {
		return nil
	}
	var out []Result
	for _, j := range list {
		if r, ok := lrclibResult(j); ok {
			out = append(out, r)
		}
	}
	return out
}

func (o *Online) neteaseSearch(ctx context.Context, kw string) []Result {
	var j struct {
		Code   int `json:"code"`
		Result struct {
			Songs []struct {
				ID      int64  `json:"id"`
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
				Duration float64 `json:"duration"`
			} `json:"songs"`
		} `json:"result"`
	}
	q := url.Values{"s": {kw}, "type": {"1"}, "limit": {"10"}}
	if err := o.getJSON(ctx, o.Direct, "https://music.163.com/api/search/get?"+q.Encode(), "https://music.163.com/", &j); o.cnFailed("网易云搜索", err, j.Code == 200, j.Code) {
		return nil
	}
	var out []Result
	for _, s := range j.Result.Songs {
		var names []string
		for _, a := range s.Artists {
			names = append(names, a.Name)
		}
		out = append(out, Result{Provider: "netease", Key: strconv.FormatInt(s.ID, 10), Title: s.Name, Artist: strings.Join(names, "/"), Duration: s.Duration / 1000})
	}
	return out
}

// qqSearch searches QQ Music; err when it failed or refused. Its refusals do
// not count as refused: callers fall back (NetEase) or come back later.
func (o *Online) qqSearch(ctx context.Context, kw string) ([]Result, error) {
	body, _ := json.Marshal(map[string]any{"req": map[string]any{
		"module": "music.search.SearchCgiService", "method": "DoSearchForQQMusicDesktop",
		"param": map[string]any{"query": kw, "num_per_page": 10, "page_num": 1, "search_type": 0}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://u.y.qq.com/cgi-bin/musicu.fcg", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var j struct {
		Code int `json:"code"`
		Req  struct {
			Code int `json:"code"`
			Data struct {
				Body struct {
					Song struct {
						List []struct {
							Mid    string `json:"mid"`
							Name   string `json:"name"`
							Singer []struct {
								Name string `json:"name"`
							} `json:"singer"`
							Interval float64 `json:"interval"`
							Language int     `json:"language"`
							Album    struct {
								Name string `json:"name"`
							} `json:"album"`
						} `json:"list"`
					} `json:"song"`
				} `json:"body"`
			} `json:"data"`
		} `json:"req"`
	}
	if err := o.do(o.Direct, req, "https://y.qq.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 0 || j.Req.Code != 0 {
		o.errs.Add(1)
		return nil, fmt.Errorf("code %d", j.Code+j.Req.Code)
	}
	var out []Result
	for _, s := range j.Req.Data.Body.Song.List {
		var names []string
		for _, a := range s.Singer {
			names = append(names, a.Name)
		}
		out = append(out, Result{Provider: "qq", Key: s.Mid, Title: s.Name, Artist: strings.Join(names, "/"), Duration: s.Interval,
			Album: s.Album.Name, Lang: s.Language})
	}
	return out, nil
}

func (o *Online) kugouSearch(ctx context.Context, kw string, duration float64) []Result {
	q := url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"pc"}, "keyword": {kw}, "hash": {""}}
	if duration > 0 {
		q.Set("duration", strconv.Itoa(int(duration*1000)))
	}
	var j struct {
		Candidates []struct {
			ID        json.RawMessage `json:"id"`
			AccessKey string          `json:"accesskey"`
			Song      string          `json:"song"`
			Singer    string          `json:"singer"`
			Duration  float64         `json:"duration"`
		} `json:"candidates"`
	}
	if o.getJSON(ctx, o.Direct, "https://lyrics.kugou.com/search?"+q.Encode(), "", &j) != nil {
		return nil
	}
	var out []Result
	for _, c := range j.Candidates {
		id := strings.Trim(string(c.ID), `"`)
		if id == "" || c.AccessKey == "" {
			continue
		}
		out = append(out, Result{Provider: "kugou", Key: id + "|" + c.AccessKey, Title: c.Song, Artist: c.Singer, Duration: c.Duration / 1000})
	}
	return out
}
