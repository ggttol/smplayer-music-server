// Package artistimg finds artist photos online: NetEase Cloud Music and QQ
// Music for Chinese / Korean / Japanese names, Deezer's public API for
// Western ones, and Chinese Wikipedia as a last resort (artists removed from
// the streaming platforms). Only exact (normalized) name matches are accepted, so an
// artist is never shown with someone else's face.
package artistimg

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"smplayer/internal/proxycfg"
	"smplayer/internal/t2s"
)

type Finder struct {
	HTTP *http.Client
	Wiki *http.Client // Wikipedia / Wikidata / Wikimedia, through the proxy

	wikiMu   sync.Mutex
	wikiNext time.Time
}

// wikiInterval spaces Wikimedia requests; anonymous API use is rate limited.
const wikiInterval = 3 * time.Second

func (f *Finder) wikiWait(ctx context.Context) error {
	f.wikiMu.Lock()
	wait := time.Until(f.wikiNext)
	if wait < 0 {
		wait = 0
	}
	f.wikiNext = time.Now().Add(wait + wikiInterval)
	f.wikiMu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// New returns a Finder; proxy (may be empty) is used for Wikipedia.
func New(proxy string) *Finder {
	direct := &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{Proxy: nil}}
	if proxy != "" {
		proxycfg.Set(proxy)
	}
	return &Finder{HTTP: direct, Wiki: &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: proxycfg.Func}}}
}

const wikiUA = "SMPlayer/1.0 (private music server; artist photos)"

var reParen = regexp.MustCompile(`\s*[(（]([^)）]*)[)）]\s*`)

// candidates returns the name plus its variants: "周艳泓(周彦宏)" also tries
// "周艳泓" and "周彦宏".
func candidates(name string) []string {
	out := []string{name}
	if m := reParen.FindStringSubmatch(name); m != nil {
		if base := strings.TrimSpace(reParen.ReplaceAllString(name, " ")); base != "" {
			out = append(out, base)
		}
		if in := strings.TrimSpace(m[1]); in != "" {
			out = append(out, in)
		}
	}
	return out
}

// Result is a photo URL and the provider it came from.
type Result struct {
	URL    string
	Source string
	ID     int64 // NetEase artist id, when Source is "netease"
}

func Normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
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

// Find tries the providers in an order suited to the region.
func (f *Finder) Find(ctx context.Context, name, region string) (*Result, error) {
	return f.FindExcept(ctx, name, region, "")
}

// FindExcept is Find without the provider named skip (e.g. "netease" when
// NetEase only has its stock avatar).
func (f *Finder) FindExcept(ctx context.Context, name, region, skip string) (*Result, error) {
	type provider struct {
		name string
		fn   func(context.Context, string) (*Result, error)
	}
	ne, qq, dz := provider{"netease", f.netease}, provider{"qq", f.qq}, provider{"deezer", f.deezer}
	order := []provider{ne, qq, dz}
	if region == "欧美" {
		order = []provider{dz, ne, qq}
	}
	order = append(order, provider{"wikipedia", f.wiki})
	var firstErr error
	for _, p := range order {
		if p.name == skip {
			continue
		}
		fn := p.fn
		for _, n := range candidates(name) {
			r, err := fn(ctx, n)
			if r != nil {
				return r, nil
			}
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return nil, firstErr
}

func (f *Finder) getJSON(ctx context.Context, u, referer string, v any) error {
	return f.getJSONWith(ctx, f.HTTP, u, referer, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15", v)
}

func (f *Finder) getJSONWith(ctx context.Context, c *http.Client, u, referer, ua string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if c == f.Wiki && c != f.HTTP {
		if err := f.wikiWait(ctx); err != nil {
			return err
		}
	}
	req.Header.Set("User-Agent", ua)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: http %d", req.URL.Host, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// wikiPerson lists Wikidata "instance of" values accepted as a performer:
// human and the common kinds of musical group.
var wikiPerson = map[string]bool{
	"Q5": true, "Q215380": true, "Q2088357": true, "Q5741069": true, "Q9212979": true,
	"Q216337": true, "Q641066": true, "Q281643": true, "Q105543609": true,
}

// wiki looks the name up on Chinese Wikipedia (by title with variant
// conversion, then by search) and accepts the page image only when the
// article is not a disambiguation page and its Wikidata item is a person or
// a musical group. A search hit must also carry the name as a Wikidata label
// or alias.
func (f *Finder) wiki(ctx context.Context, name string) (*Result, error) {
	q := url.Values{"redirects": {"1"}, "converttitles": {"1"}, "titles": {name}}
	r, err := f.wikiPages(ctx, q, "")
	if r != nil || err != nil {
		return r, err
	}
	s := url.Values{"generator": {"search"}, "gsrsearch": {name}, "gsrlimit": {"3"}, "gsrnamespace": {"0"}}
	return f.wikiPages(ctx, s, name)
}

func (f *Finder) wikiPages(ctx context.Context, q url.Values, mustLabel string) (*Result, error) {
	var p struct {
		Query struct {
			Pages map[string]struct {
				Index     int     `json:"index"`
				Missing   *string `json:"missing"`
				Thumbnail struct {
					Source string `json:"source"`
				} `json:"thumbnail"`
				PageProps struct {
					Item  string  `json:"wikibase_item"`
					Disam *string `json:"disambiguation"`
				} `json:"pageprops"`
			} `json:"pages"`
		} `json:"query"`
	}
	q.Set("action", "query")
	q.Set("format", "json")
	q.Set("prop", "pageimages|pageprops")
	q.Set("piprop", "thumbnail")
	q.Set("pithumbsize", "800")
	q.Set("ppprop", "wikibase_item|disambiguation")
	if err := f.getJSONWith(ctx, f.Wiki, "https://zh.wikipedia.org/w/api.php?"+q.Encode(), "", wikiUA, &p); err != nil {
		return nil, err
	}
	type cand struct {
		idx       int
		img, item string
	}
	var cs []cand
	for _, pg := range p.Query.Pages {
		if pg.Missing != nil || pg.PageProps.Disam != nil || pg.Thumbnail.Source == "" || pg.PageProps.Item == "" {
			continue
		}
		cs = append(cs, cand{pg.Index, pg.Thumbnail.Source, pg.PageProps.Item})
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].idx < cs[j].idx })
	want := Normalize(mustLabel)
	for _, c := range cs {
		var e struct {
			Entities map[string]struct {
				Labels map[string]struct {
					Value string `json:"value"`
				} `json:"labels"`
				Aliases map[string][]struct {
					Value string `json:"value"`
				} `json:"aliases"`
				Claims struct {
					P31 []struct {
						Mainsnak struct {
							Datavalue struct {
								Value struct {
									ID string `json:"id"`
								} `json:"value"`
							} `json:"datavalue"`
						} `json:"mainsnak"`
					} `json:"P31"`
				} `json:"claims"`
			} `json:"entities"`
		}
		wq := url.Values{"action": {"wbgetentities"}, "format": {"json"}, "ids": {c.item}, "props": {"claims|labels|aliases"},
			"languages": {"zh|zh-cn|zh-hans|zh-hant|zh-hk|zh-tw|en"}}
		if err := f.getJSONWith(ctx, f.Wiki, "https://www.wikidata.org/w/api.php?"+wq.Encode(), "", wikiUA, &e); err != nil {
			return nil, err
		}
		for _, ent := range e.Entities {
			person := false
			for _, cl := range ent.Claims.P31 {
				person = person || wikiPerson[cl.Mainsnak.Datavalue.Value.ID]
			}
			if !person {
				continue
			}
			if want != "" {
				ok := false
				for _, l := range ent.Labels {
					ok = ok || Normalize(l.Value) == want
				}
				for _, as := range ent.Aliases {
					for _, a := range as {
						ok = ok || Normalize(a.Value) == want
					}
				}
				if !ok {
					continue
				}
			}
			return &Result{URL: c.img, Source: "wikipedia"}, nil
		}
	}
	return nil, nil
}

// ByNeteaseID returns the photo of a known NetEase artist (from the
// category lists), skipping the name search.
func (f *Finder) ByNeteaseID(ctx context.Context, id int64) (*Result, error) {
	var j struct {
		Data struct {
			Artist struct {
				Avatar string `json:"avatar"`
				Cover  string `json:"cover"`
			} `json:"artist"`
		} `json:"data"`
	}
	u := fmt.Sprintf("https://music.163.com/api/artist/head/info/get?id=%d", id)
	if err := f.getJSON(ctx, u, "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	for _, u := range []string{j.Data.Artist.Avatar, j.Data.Artist.Cover} {
		if u != "" && !strings.Contains(u, netEaseDefault) {
			return &Result{URL: strings.Replace(u, "http://", "https://", 1) + "?param=800y800", Source: "netease", ID: id}, nil
		}
	}
	return nil, nil
}

// NeteaseNames returns a NetEase artist's translated names and aliases.
func (f *Finder) NeteaseNames(ctx context.Context, id int64) ([]string, error) {
	var j struct {
		Code int `json:"code"`
		Data struct {
			Artist struct {
				TransNames []string `json:"transNames"`
				Alias      []string `json:"alias"`
			} `json:"artist"`
		} `json:"data"`
	}
	u := fmt.Sprintf("https://music.163.com/api/artist/head/info/get?id=%d", id)
	if err := f.getJSON(ctx, u, "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 200 {
		return nil, fmt.Errorf("netease artist %d: code %d", id, j.Code)
	}
	var out []string
	for _, s := range append(j.Data.Artist.TransNames, j.Data.Artist.Alias...) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// TopSong is one of an artist's NetEase top songs.
type TopSong struct {
	Name string
	// NetEase's popularity, 0 … 100: all of a star's top fifty are at 100, a
	// little known artist's best song may be at 40
	Pop float64
	// year the song came out, 0 unknown
	Year int
}

// NeteaseTopSongs returns an artist's NetEase top songs (at most 50, most
// popular first).
func (f *Finder) NeteaseTopSongs(ctx context.Context, id int64) ([]TopSong, error) {
	var j struct {
		Code  int `json:"code"`
		Songs []struct {
			Name        string  `json:"name"`
			Pop         float64 `json:"pop"`
			PublishTime int64   `json:"publishTime"`
		} `json:"songs"`
	}
	u := fmt.Sprintf("https://music.163.com/api/artist/top/song?id=%d", id)
	if err := f.getJSON(ctx, u, "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	out := make([]TopSong, 0, len(j.Songs))
	for _, s := range j.Songs {
		if s.Name == "" {
			continue
		}
		t := TopSong{Name: s.Name, Pop: s.Pop}
		if s.PublishTime > 0 {
			if y := time.UnixMilli(s.PublishTime).Year(); y >= 1930 && y <= time.Now().Year()+1 {
				t.Year = y
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// NeteaseByName searches NetEase only (exact name or alias match).
func (f *Finder) NeteaseByName(ctx context.Context, name string) (*Result, error) {
	for _, n := range candidates(name) {
		if r, err := f.netease(ctx, n); r != nil || err != nil {
			return r, err
		}
	}
	return nil, nil
}

// netEaseDefault is the placeholder avatar NetEase returns for artists
// without a photo.
const netEaseDefault = "5639395138885805"

func (f *Finder) netease(ctx context.Context, name string) (*Result, error) {
	var j struct {
		Result struct {
			Artists []struct {
				ID        int64    `json:"id"`
				Name      string   `json:"name"`
				Alias     []string `json:"alias"`
				Trans     string   `json:"trans"`
				PicURL    string   `json:"picUrl"`
				Img1v1URL string   `json:"img1v1Url"`
			} `json:"artists"`
		} `json:"result"`
	}
	q := url.Values{"s": {name}, "type": {"100"}, "limit": {"8"}}
	if err := f.getJSON(ctx, "https://music.163.com/api/search/get?"+q.Encode(), "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	want := Normalize(name)
	// pass 0: exact name; 1: alias / translated name; 2: the name plus a
	// band suffix or a romanized suffix ("旅行团乐队", "邓福如 AFÜ")
	match := func(pass int, name, trans string, alias []string) bool {
		switch pass {
		case 0:
			return Normalize(name) == want
		case 1:
			ok := trans != "" && Normalize(trans) == want
			for _, al := range alias {
				ok = ok || Normalize(al) == want
			}
			return ok
		}
		n := Normalize(name)
		for _, suf := range []string{"乐队", "樂隊", "乐团", "樂團", "组合", "組合"} {
			if n == want+suf {
				return true
			}
		}
		if f := strings.Fields(name); len(f) > 1 && Normalize(f[0]) == want && hasHan(f[0]) {
			for _, r := range strings.Join(f[1:], "") {
				if unicode.Is(unicode.Han, r) {
					return false
				}
			}
			return true
		}
		return false
	}
	for pass := 0; pass < 3; pass++ {
		for _, a := range j.Result.Artists {
			if !match(pass, a.Name, a.Trans, a.Alias) {
				continue
			}
			for _, u := range []string{a.PicURL, a.Img1v1URL} {
				if u != "" && !strings.Contains(u, netEaseDefault) {
					return &Result{URL: strings.Replace(u, "http://", "https://", 1) + "?param=800y800", Source: "netease", ID: a.ID}, nil
				}
			}
		}
	}
	return nil, nil
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func (f *Finder) qq(ctx context.Context, name string) (*Result, error) {
	var j struct {
		Data struct {
			Singer struct {
				ItemList []struct {
					Mid  string `json:"mid"`
					Name string `json:"name"`
				} `json:"itemlist"`
			} `json:"singer"`
		} `json:"data"`
	}
	q := url.Values{"key": {name}, "format": {"json"}}
	if err := f.getJSON(ctx, "https://c.y.qq.com/splcloud/fcgi-bin/smartbox_new.fcg?"+q.Encode(), "https://y.qq.com/", &j); err != nil {
		return nil, err
	}
	want := Normalize(name)
	for _, s := range j.Data.Singer.ItemList {
		if s.Mid != "" && Normalize(s.Name) == want {
			return &Result{URL: "https://y.gtimg.cn/music/photo_new/T001R800x800M000" + s.Mid + ".jpg", Source: "qq"}, nil
		}
	}
	return nil, nil
}

func (f *Finder) deezer(ctx context.Context, name string) (*Result, error) {
	var j struct {
		Data []struct {
			Name      string `json:"name"`
			PictureXL string `json:"picture_xl"`
			NbFan     int    `json:"nb_fan"`
		} `json:"data"`
	}
	q := url.Values{"q": {name}, "limit": {"10"}}
	if err := f.getJSON(ctx, "https://api.deezer.com/search/artist?"+q.Encode(), "", &j); err != nil {
		return nil, err
	}
	want := Normalize(name)
	var best *Result
	bestFans := -1
	for _, a := range j.Data {
		// Deezer's empty picture has an empty hash: /images/artist//
		if Normalize(a.Name) != want || a.PictureXL == "" || strings.Contains(a.PictureXL, "/artist//") {
			continue
		}
		if a.NbFan > bestFans {
			best, bestFans = &Result{URL: a.PictureXL, Source: "deezer"}, a.NbFan
		}
	}
	return best, nil
}

// Download fetches the image bytes (bounded).
func (f *Finder) Download(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	c := f.HTTP
	if req.URL.Host == "upload.wikimedia.org" {
		c = f.Wiki
		req.Header.Set("User-Agent", wikiUA)
		if err := f.wikiWait(ctx); err != nil {
			return nil, err
		}
	} else {
		req.Header.Set("User-Agent", "Mozilla/5.0")
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("image http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

var reAlbumNoise = regexp.MustCompile(`[(（\[【《〈][^)）\]】》〉]*[)）\]】》〉]`)

// albumKey normalizes an album title for matching: bracketed editions
// ("(24K金碟)", "[DSD]") are dropped, the rest compared without punctuation.
func albumKey(s string) string {
	s = t2s.Convert(s) // NetEase lists Hong Kong and Taiwan albums in traditional characters
	if k := Normalize(reAlbumNoise.ReplaceAllString(s, "")); k != "" {
		return k
	}
	return Normalize(s)
}

// NeteaseAlbum searches NetEase for an album cover. Only an album whose
// title and artist both match is accepted, so a cover never comes from a
// different record.
func (f *Finder) NeteaseAlbum(ctx context.Context, title, artist string) (*Result, error) {
	keys := albumKeys(title, artist)
	arts := map[string]bool{}
	for _, n := range candidates(artist) {
		arts[Normalize(t2s.Convert(n))] = true
	}
	for i, k := range keys {
		if i >= 4 {
			break
		}
		r, err := f.neteaseAlbumQuery(ctx, k.query+" "+artist, keys, arts)
		if r != nil || err != nil {
			return r, err
		}
	}
	return nil, nil
}

func (f *Finder) neteaseAlbumQuery(ctx context.Context, query string, keys []albumVariant, arts map[string]bool) (*Result, error) {
	var j struct {
		Result struct {
			Albums []struct {
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
				Artist struct {
					Name  string   `json:"name"`
					Alias []string `json:"alias"`
					Trans string   `json:"trans"`
				} `json:"artist"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"albums"`
		} `json:"result"`
	}
	q := url.Values{"s": {query}, "type": {"10"}, "limit": {"30"}}
	if err := f.getJSON(ctx, "https://music.163.com/api/search/get?"+q.Encode(), "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	// exact titles first, then containment
	for _, loose := range []bool{false, true} {
		for _, a := range j.Result.Albums {
			if a.PicURL == "" || !albumMatch(albumKey(a.Name), keys, loose) {
				continue
			}
			names := []string{a.Artist.Name, a.Artist.Trans}
			names = append(names, a.Artist.Alias...)
			for _, x := range a.Artists {
				names = append(names, x.Name)
			}
			for _, n := range names {
				if n != "" && arts[Normalize(t2s.Convert(n))] {
					return &Result{URL: strings.Replace(a.PicURL, "http://", "https://", 1) + "?param=800y800", Source: "netease"}, nil
				}
			}
		}
	}
	return nil, nil
}

var (
	reFmtWord  = regexp.MustCompile(`(?i)\b(?:dsd(?:64|128|256)?|sacd|hqcd|xrcd2?|k2hd|shm-?cd|uhqcd|24k(?:\s*gold)?|hi-?res|flac|wav|ape|dts|24\s*bit|\d{2,3}\s*k(?:hz)?|lpcd|\d+\s*cd)\b`)
	reFmtTail  = regexp.MustCompile(`(?i)(?:dsd|sacd|hqcd|xrcd|hi-?res|wav|flac)$`)
	reBrackets = regexp.MustCompile(`[\[【《〈(（]([^\]】》〉)）]*)[\]】》〉)）]`)

	// what collectors add around an album's name: "16 1983 淡淡幽情(宝丽金
	// 2427377)", "CD～12 邓丽君 水上人", "爱相随 国语大碟1995 7", "祝福 - 宝丽金原版"
	reEdParens = regexp.MustCompile(`[\[【(（][^\]】)）]*[\]】)）]?`)
	reEdLead   = regexp.MustCompile(`(?i)^\s*(?:(?:cd|disc)\s*[～~\-–—:：]?\s*\d{1,2}|\d{1,2}\s+(?:19|20)\d{2}|第\s*\d+\s*[集辑輯])[\s：:\-–—]*`)
	reEdTail   = regexp.MustCompile(`[\s\-–—]*(?:19|20)\d{2}(?:[\s.\-]*\d{1,2}){0,2}\s*$`)
	reEdWord   = regexp.MustCompile(`(?:[^\s\-]*原版|[国國粤粵]语(?:大碟|专辑)?|首批限量版|图案碟|复黑王?|环球复黑|上华|-JdTop)`)
)

// plainTitle strips those from a title; "" when nothing is left or changed.
func plainTitle(title string) string {
	s := reEdParens.ReplaceAllString(title, " ")
	s = reEdWord.ReplaceAllString(s, " ")
	for {
		t := reEdTail.ReplaceAllString(reEdLead.ReplaceAllString(s, ""), "")
		t = strings.Trim(t, " \t-–—~～·:：")
		if t == s {
			break
		}
		s = t
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == strings.TrimSpace(title) {
		return ""
	}
	return s
}

type albumVariant struct{ key, query string }

// albumKeys lists normalized forms of a local album title, most specific
// first: as is, without format words and the artist name, the parts
// around " - ", and bracketed names such as "《狂舞》".
func albumKeys(title, artist string) []albumVariant {
	var out []albumVariant
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		k := albumKey(s)
		if len([]rune(k)) < 2 || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, albumVariant{k, s})
	}
	base := strings.TrimSpace(reFmtTail.ReplaceAllString(reFmtWord.ReplaceAllString(title, " "), ""))
	strip := func(s string) string {
		for _, n := range candidates(artist) {
			if n != "" {
				s = strings.ReplaceAll(s, n, " ")
			}
		}
		return s
	}
	if plain := plainTitle(base); plain != "" {
		// the artist's name may be all that is left ("叶倩文"): keep it then
		if p := strings.Trim(strip(plain), " -–—~～"); len([]rune(albumKey(p))) >= 2 {
			add(p)
		} else {
			add(plain)
		}
	}
	// after the plain form: its key is often the title's too (notes in
	// brackets do not count), and the plain one is the better query
	add(title)
	add(base)
	noArt := strip(base)
	add(noArt)
	for _, part := range strings.Split(noArt, " - ") {
		add(part)
	}
	for _, m := range reBrackets.FindAllStringSubmatch(noArt, -1) {
		add(m[1])
	}
	return out
}

// albumMatch accepts an equal key, or containment when the shorter side is
// long enough not to be a generic word ("精选").
func albumMatch(got string, keys []albumVariant, loose bool) bool {
	for _, k := range keys {
		if got == k.key {
			return true
		}
	}
	if !loose {
		return false
	}
	for _, k := range keys {
		a, b := []rune(got), []rune(k.key)
		short := len(a)
		if len(b) < short {
			short = len(b)
		}
		if short >= 4 && (strings.Contains(got, k.key) || strings.Contains(k.key, got)) {
			return true
		}
	}
	return false
}

// NeteaseMV finds the cover of a NetEase MV with the same title and artist.
func (f *Finder) NeteaseMV(ctx context.Context, title, artist string) (*Result, error) {
	var j struct {
		Result struct {
			Mvs []struct {
				Name       string `json:"name"`
				Cover      string `json:"cover"`
				ArtistName string `json:"artistName"`
				Artists    []struct {
					Name string `json:"name"`
				} `json:"artists"`
			} `json:"mvs"`
		} `json:"result"`
	}
	q := url.Values{"s": {title + " " + artist}, "type": {"1004"}, "limit": {"20"}}
	if err := f.getJSON(ctx, "https://music.163.com/api/search/get?"+q.Encode(), "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	keys := albumKeys(title, artist)
	arts := map[string]bool{}
	for _, n := range candidates(artist) {
		arts[Normalize(n)] = true
	}
	for _, loose := range []bool{false, true} {
		for _, m := range j.Result.Mvs {
			if m.Cover == "" || !albumMatch(albumKey(m.Name), keys, loose) {
				continue
			}
			names := []string{m.ArtistName}
			for _, a := range m.Artists {
				names = append(names, a.Name)
			}
			for _, n := range names {
				if n != "" && arts[Normalize(n)] {
					return &Result{URL: strings.Replace(m.Cover, "http://", "https://", 1), Source: "netease"}, nil
				}
			}
		}
	}
	return nil, nil
}
