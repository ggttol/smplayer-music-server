// Package podcast fetches podcast feeds and relays remote audio (podcast
// episodes, internet radio) for clients that cannot reach it directly, such
// as the HTTPS web page playing an http:// radio stream.
package podcast

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"

	"smplayer/internal/proxycfg"
)

// Net holds the HTTP clients: direct first, then the overseas proxy (if set).
//
// Direct connections check the peer address at dial time (net.Dialer.Control), so a
// hostname that resolves to a public IP for the check and to 127.0.0.1 for the real
// connection (DNS rebinding) is still refused. Proxied requests are pinned to an IP
// resolved and checked here, hop by hop, because the proxy would resolve names itself.
type Net struct {
	direct, sDirect *http.Client    // page/feed fetches (short timeout) / streams (no overall timeout)
	proxy           *http.Transport // nil when no proxy is configured
}

func New(proxy string) *Net {
	mk := func(timeout time.Duration) *http.Client {
		tr := &http.Transport{DialContext: (&net.Dialer{Timeout: 10 * time.Second, Control: dialControl}).DialContext,
			ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 10 * time.Second, MaxIdleConnsPerHost: 4}
		return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: checkRedirect}
	}
	n := &Net{direct: mk(30 * time.Second), sDirect: mk(0)}
	if proxy != "" {
		proxycfg.Set(proxy)
	}
	{
		n.proxy = &http.Transport{Proxy: proxycfg.Func, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 10 * time.Second, DisableKeepAlives: true}
	}
	return n
}

func checkRedirect(r *http.Request, via []*http.Request) error {
	if len(via) >= 8 {
		return errors.New("too many redirects")
	}
	return CheckURL(r.URL.String())
}

// AllowPrivate lets tests fetch from 127.0.0.1.
var AllowPrivate = false

var errPrivate = errors.New("不能用内网地址")

// dialControl runs with the address actually being connected to.
func dialControl(_, address string, _ syscall.RawConn) error {
	if AllowPrivate {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !public(ip) {
		return errPrivate
	}
	return nil
}

// CheckURL accepts only http(s) URLs whose host resolves, and only to public
// addresses, so users cannot make the server fetch from its own network.
func CheckURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("地址要以 http:// 或 https:// 开头")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = resolvePublic(ctx, u.Hostname())
	return err
}

// resolvePublic resolves host once; every address must be public. A name that
// does not resolve is refused (it used to be let through for the proxy).
func resolvePublic(ctx context.Context, host string) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if !public(ip) && !AllowPrivate {
			return nil, errPrivate
		}
		return ip, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("找不到这个地址")
	}
	for _, ip := range ips {
		if !public(ip.IP) && !AllowPrivate {
			return nil, errPrivate
		}
	}
	return ips[0].IP, nil
}

func public(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil { // also IPv4-mapped IPv6
		ip = v4
		if v4[0] == 100 && v4[1]&0xC0 == 64 { // CGNAT 100.64/10
			return false
		}
		if v4[0] == 0 {
			return false
		}
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() || ip.Equal(net.IPv4bcast))
}

// do sends the request directly, then once more through the proxy when the
// direct attempt cannot connect or is refused (blocked overseas hosts).
func (n *Net) do(req *http.Request, stream bool) (*http.Response, error) {
	if err := CheckURL(req.URL.String()); err != nil {
		return nil, err
	}
	d := n.direct
	if stream {
		d = n.sDirect
	}
	resp, err := d.Do(req)
	if (err == nil && resp.StatusCode < 400) || !proxycfg.On() || req.Context().Err() != nil || errors.Is(err, errPrivate) {
		return resp, err
	}
	if resp != nil {
		resp.Body.Close()
	}
	return n.proxyDo(req, stream)
}

// proxyDo goes through the proxy with each hop pinned to an IP checked here:
// the URL carries the IP (the proxy connects to exactly that address), the
// Host header and TLS server name keep the real host name.
func (n *Net) proxyDo(req *http.Request, stream bool) (*http.Response, error) {
	timeout := 40 * time.Second
	if stream {
		timeout = 0
	}
	cur := req.URL
	for hop := 0; hop < 8; hop++ {
		if cur.Scheme != "http" && cur.Scheme != "https" {
			return nil, errors.New("地址要以 http:// 或 https:// 开头")
		}
		host := cur.Hostname()
		ip, err := resolvePublic(req.Context(), host)
		if err != nil {
			return nil, err
		}
		pinned := req.Clone(req.Context())
		u := *cur
		if port := cur.Port(); port != "" {
			u.Host = net.JoinHostPort(ip.String(), port)
		} else if ip.To4() == nil {
			u.Host = "[" + ip.String() + "]"
		} else {
			u.Host = ip.String()
		}
		pinned.URL = &u
		pinned.Host = cur.Host
		tr := n.proxy.Clone()
		tr.TLSClientConfig = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		client := &http.Client{Transport: tr, Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(pinned)
		if err != nil {
			return nil, err
		}
		loc := resp.Header.Get("Location")
		if resp.StatusCode < 300 || resp.StatusCode >= 400 || loc == "" {
			return resp, nil
		}
		resp.Body.Close()
		next, err := cur.Parse(loc)
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return nil, errors.New("too many redirects")
}

// Get fetches a small document (feed, image) up to max bytes.
func (n *Net) Get(ctx context.Context, raw string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SMPlayer/1.0 (podcast)")
	resp, err := n.do(req, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, max))
}

// RelayType decides what Content-Type a relayed response may carry. Only media
// and HLS playlists pass; HTML, scripts, SVG, XML, JSON and other documents are
// refused (ok=false), because the relay serves them from this site's origin.
func RelayType(remote, rawURL string) (ct string, ok bool) {
	mt := strings.ToLower(strings.TrimSpace(strings.SplitN(remote, ";", 2)[0]))
	switch {
	case mt == "" || mt == "application/octet-stream" || mt == "binary/octet-stream":
		return guessMime(rawURL), true
	case strings.HasPrefix(mt, "audio/"), strings.HasPrefix(mt, "video/"),
		mt == "application/ogg", mt == "application/vnd.apple.mpegurl", mt == "application/x-mpegurl":
		return mt, true
	}
	return "", false
}

// Relay streams a remote audio URL to w, passing Range through so clients can
// seek in podcast episodes. Live radio simply streams until the client leaves.
func (n *Net) Relay(w http.ResponseWriter, r *http.Request, raw string) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, raw, nil)
	if err != nil {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "SMPlayer/1.0")
	if rg := r.Header.Get("Range"); rg != "" {
		req.Header.Set("Range", rg)
	}
	// Whatever comes back is served from this origin: never let a browser treat it as a page.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	resp, err := n.do(req, true)
	if err != nil {
		http.Error(w, "连不上", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	ct, ok := RelayType(resp.Header.Get("Content-Type"), raw)
	if resp.StatusCode < 400 && !ok {
		http.Error(w, "不是音频", http.StatusBadGateway)
		return
	}
	if resp.StatusCode >= 400 {
		http.Error(w, fmt.Sprintf("HTTP %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, 32<<10)
	fl, _ := w.(http.Flusher)
	for {
		k, err := resp.Body.Read(buf)
		if k > 0 {
			if _, werr := w.Write(buf[:k]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func guessMime(u string) string {
	p := strings.ToLower(u)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	switch {
	case strings.HasSuffix(p, ".m4a"), strings.HasSuffix(p, ".mp4"):
		return "audio/mp4"
	case strings.HasSuffix(p, ".aac"):
		return "audio/aac"
	case strings.HasSuffix(p, ".ogg"), strings.HasSuffix(p, ".opus"):
		return "audio/ogg"
	case strings.HasSuffix(p, ".m3u8"):
		return "application/vnd.apple.mpegurl"
	}
	return "audio/mpeg"
}

// --- feeds ---

type Feed struct {
	Title, Description, Image string
	Episodes                  []Episode
}

type Episode struct {
	GUID, Title, Description, Published, AudioURL, Mime, Image string
	Duration                                                   int
	Size                                                       int64
}

type xImage struct {
	URL  string `xml:"url"`
	Href string `xml:"href,attr"`
}

type xItem struct {
	Title       []string `xml:"title"`
	Description string   `xml:"description"`
	Summary     string   `xml:"summary"`
	GUID        string   `xml:"guid"`
	Link        string   `xml:"link"`
	PubDate     string   `xml:"pubDate"`
	Duration    string   `xml:"duration"`
	Images      []xImage `xml:"image"`
	Enclosure   struct {
		URL    string `xml:"url,attr"`
		Type   string `xml:"type,attr"`
		Length string `xml:"length,attr"`
	} `xml:"enclosure"`
}

type xRSS struct {
	Channel struct {
		Title       []string `xml:"title"`
		Description string   `xml:"description"`
		Summary     string   `xml:"summary"`
		Images      []xImage `xml:"image"`
		Items       []xItem  `xml:"item"`
	} `xml:"channel"`
}

func firstImage(is []xImage) string {
	for _, i := range is {
		if s := strings.TrimSpace(i.Href); s != "" {
			return s
		}
		if s := strings.TrimSpace(i.URL); s != "" {
			return s
		}
	}
	return ""
}

func firstText(ss []string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// Parse reads an RSS 2.0 podcast feed (with iTunes tags).
func Parse(raw []byte) (*Feed, error) {
	var x xRSS
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	dec.CharsetReader = func(cs string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(cs) {
		case "gbk", "gb2312", "gb18030":
			return simplifiedchinese.GB18030.NewDecoder().Reader(in), nil
		case "big5":
			return traditionalchinese.Big5.NewDecoder().Reader(in), nil
		}
		return in, nil
	}
	if err := dec.Decode(&x); err != nil {
		return nil, fmt.Errorf("不是播客订阅地址（RSS）：%w", err)
	}
	c := x.Channel
	f := &Feed{Title: firstText(c.Title), Description: Plain(firstNonEmpty(c.Summary, c.Description)), Image: firstImage(c.Images)}
	if f.Title == "" && len(c.Items) == 0 {
		return nil, errors.New("不是播客订阅地址（RSS）")
	}
	for _, it := range c.Items {
		if it.Enclosure.URL == "" {
			continue
		}
		e := Episode{Title: firstText(it.Title), Description: Plain(firstNonEmpty(it.Summary, it.Description)), AudioURL: strings.TrimSpace(it.Enclosure.URL),
			Mime: it.Enclosure.Type, Image: firstImage(it.Images), Duration: parseDuration(it.Duration), Published: parseDate(it.PubDate)}
		e.Size, _ = strconv.ParseInt(strings.TrimSpace(it.Enclosure.Length), 10, 64)
		e.GUID = firstNonEmpty(strings.TrimSpace(it.GUID), e.AudioURL)
		if e.Title == "" {
			e.Title = "未命名"
		}
		f.Episodes = append(f.Episodes, e)
	}
	return f, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var reTag = regexp.MustCompile(`(?s)<[^>]*>`)
var reBlank = regexp.MustCompile(`\n{3,}`)

// Plain turns HTML show notes into readable text.
func Plain(s string) string {
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n\n", "</li>", "\n").Replace(s)
	s = html.UnescapeString(reTag.ReplaceAllString(s, ""))
	s = reBlank.ReplaceAllString(strings.TrimSpace(s), "\n\n")
	if r := []rune(s); len(r) > 4000 {
		s = string(r[:4000]) + "…"
	}
	return s
}

func parseDuration(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return int(n)
	}
	total := 0
	for _, p := range strings.Split(s, ":") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

var dateLayouts = []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700", "Mon, 02 Jan 2006 15:04 -0700", time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"}

func parseDate(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}
