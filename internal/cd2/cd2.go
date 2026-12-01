// Package cd2 talks to the local CloudDrive2 instance.
//
// Playback never needs a gRPC call: CD2's local download URL is
// deterministic (/static/http/{host}/false/{escaped path}?token=...), so it
// is built from a template learned once at startup. Background work that
// touches upstream cloud storage (scanning headers, fetching CUE/LRC/covers)
// goes through Pace, which optionally shares an external request clock file so
// all batch traffic stays at one request per interval.
package cd2

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Client struct {
	base     string // http://127.0.0.1:19798
	token    string
	Root     string // /115open/音乐
	clock    string
	interval time.Duration

	mu       sync.Mutex
	prefix   string // URL up to and including ".../false/"
	query    string // "?token=..&cloudname=..&membership=.."
	HTTP     *http.Client
	paceMu   sync.Mutex
	lastPace time.Time

	// fg counts open playback connections to 115 (streams, transcodes);
	// background work leaves them room under 115's per-account limit.
	fg     atomic.Int64
	fgLast atomic.Int64 // unix nanos when the last playback connection closed
}

// Hold marks one playback connection as open until the returned func runs.
func (c *Client) Hold() func() {
	c.fg.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			c.fgLast.Store(time.Now().UnixNano())
			c.fg.Add(-1)
		})
	}
}

// Playing reports whether someone is listening: a playback connection is
// open, or one closed within grace (the gap between songs, a seek). The
// server's downlink is only a few MB/s, so background reads wait.
func (c *Client) Playing(grace time.Duration) bool {
	return c.fg.Load() > 0 || time.Since(time.Unix(0, c.fgLast.Load())) < grace
}

// Foreground is the number of open playback connections.
func (c *Client) Foreground() int { return int(c.fg.Load()) }

func New(base, token, root, clockFile string, interval float64) *Client {
	return &Client{
		base:     strings.TrimRight(base, "/"),
		token:    token,
		Root:     strings.TrimRight(root, "/"),
		clock:    clockFile,
		interval: time.Duration(interval * float64(time.Second)),
		HTTP: &http.Client{
			Transport: &http.Transport{
				Proxy:               nil,
				MaxIdleConnsPerHost: 32,
				IdleConnTimeout:     90 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// escape matches CD2's own encoding of the path segment (encodeURIComponent).
func escape(p string) string {
	return strings.ReplaceAll(url.QueryEscape(p), "+", "%20")
}

// Learn asks CD2 once for the download URL of probePath (relative to Root) and
// derives the URL template from it.
func (c *Client) Learn(ctx context.Context, probeRel string) error {
	full := c.Root + "/" + strings.TrimLeft(probeRel, "/")
	c.Pace(ctx)
	replies, err := c.call(ctx, "GetDownloadUrlPath", pbText(1, full))
	if err != nil {
		return err
	}
	if len(replies) != 1 {
		return errors.New("cd2: unexpected download url reply count")
	}
	f, err := pbFields(replies[0])
	if err != nil {
		return err
	}
	raw := pbString(f, 1)
	if raw == "" {
		return errors.New("cd2: empty download url")
	}
	u, err := url.Parse(c.base)
	if err != nil {
		return err
	}
	raw = strings.NewReplacer("{SCHEME}", u.Scheme, "{HOST}", u.Host, "{PREVIEW}", "false").Replace(raw)
	if !strings.HasPrefix(raw, "http") {
		raw = c.base + "/" + strings.TrimLeft(raw, "/")
	}
	enc := escape(strings.TrimLeft(full, "/"))
	i := strings.Index(raw, enc)
	if i < 0 {
		return fmt.Errorf("cd2: cannot locate path in download url template")
	}
	q := raw[i+len(enc):]
	if !strings.HasPrefix(q, "?") {
		return errors.New("cd2: unexpected download url shape")
	}
	c.mu.Lock()
	c.prefix, c.query = raw[:i], q
	c.mu.Unlock()
	return nil
}

// SetTemplate installs a known template (tests, offline dev).
func (c *Client) SetTemplate(prefix, query string) {
	c.mu.Lock()
	c.prefix, c.query = prefix, query
	c.mu.Unlock()
}

// URL returns the local CD2 streaming URL for a path relative to Root.
func (c *Client) URL(rel string) (string, error) {
	c.mu.Lock()
	prefix, query := c.prefix, c.query
	c.mu.Unlock()
	if prefix == "" {
		return "", errors.New("cd2: url template not learned yet")
	}
	full := strings.TrimLeft(c.Root+"/"+strings.TrimLeft(rel, "/"), "/")
	return prefix + escape(full) + query, nil
}

// Ready reports whether URLs can be built.
// SetInterval changes the pause between paced (background) requests; the
// floor is half a second.
func (c *Client) SetInterval(seconds float64) {
	if seconds < 0.5 {
		seconds = 0.5
	}
	c.paceMu.Lock()
	c.interval = time.Duration(seconds * float64(time.Second))
	c.paceMu.Unlock()
}

func (c *Client) Ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prefix != ""
}

// Pace blocks until this process may start one paced request. It honours the
// optional shared clock file (written with CLOCK_MONOTONIC seconds) so
// background jobs never stack on top of other batch tools.
func (c *Client) Pace(ctx context.Context) error {
	c.paceMu.Lock()
	defer c.paceMu.Unlock()
	if c.clock == "" {
		if wait := c.interval - time.Since(c.lastPace); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		c.lastPace = time.Now()
		return nil
	}
	f, err := os.OpenFile(c.clock, os.O_RDWR|os.O_CREATE, 0o664)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	buf, _ := io.ReadAll(f)
	now := monotonic()
	if prev, err := strconv.ParseFloat(strings.TrimSpace(string(buf)), 64); err == nil {
		el := now - prev
		if el >= 0 && el < c.interval.Seconds() {
			wait := time.Duration((c.interval.Seconds() - el) * float64(time.Second))
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	f.Truncate(0)
	f.WriteAt([]byte(strconv.FormatFloat(monotonic(), 'f', 6, 64)), 0)
	return nil
}

// Entry is one item of a CD2 directory listing.
type Entry struct {
	ID    string
	Name  string
	Path  string
	Size  int64
	IsDir bool
}

// List returns the children of a directory relative to Root (paced).
func (c *Client) List(ctx context.Context, rel string, force bool) ([]Entry, error) {
	full := strings.TrimRight(c.Root+"/"+strings.TrimLeft(rel, "/"), "/")
	if err := c.Pace(ctx); err != nil {
		return nil, err
	}
	payload := pbText(1, full)
	if force {
		payload = append(payload, pbVarint(2<<3)...)
		payload = append(payload, 1)
	}
	replies, err := c.call(ctx, "GetSubFiles", payload)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, r := range replies {
		f, err := pbFields(r)
		if err != nil {
			return nil, err
		}
		for _, v := range f[1] {
			ff, err := pbFields(v.b)
			if err != nil {
				return nil, err
			}
			e := Entry{ID: pbString(ff, 1), Name: pbString(ff, 2), Path: pbString(ff, 3)}
			if x, ok := ff[4]; ok && len(x) > 0 {
				e.Size = int64(x[0].n)
			}
			if x, ok := ff[30]; ok && len(x) > 0 {
				e.IsDir = x[0].n == 1
			}
			out = append(out, e)
		}
	}
	return out, nil
}

const maxFrame = 64 << 20

func (c *Client) call(ctx context.Context, method string, payload []byte) ([][]byte, error) {
	body := make([]byte, 5+len(payload))
	binary.BigEndian.PutUint32(body[1:5], uint32(len(payload)))
	copy(body[5:], payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/clouddrive.CloudDriveFileSrv/"+method, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/grpc-web+proto")
	req.Header.Set("X-Grpc-Web", "1")
	req.Header.Set("Authorization", "Bearer "+c.token)
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := c.HTTP.Do(req.WithContext(cctx))
	if err != nil {
		return nil, fmt.Errorf("cd2 %s: %w", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("cd2 %s: http %d", method, resp.StatusCode)
	}
	if st := resp.Header.Get("grpc-status"); st != "" && st != "0" {
		return nil, fmt.Errorf("cd2 %s: grpc-status %s", method, st)
	}
	var replies [][]byte
	trailer := false
	hdr := make([]byte, 5)
	for {
		if _, err := io.ReadFull(resp.Body, hdr); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("cd2 %s: %w", method, err)
		}
		n := binary.BigEndian.Uint32(hdr[1:])
		if n > maxFrame {
			return nil, fmt.Errorf("cd2 %s: frame too large", method)
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(resp.Body, data); err != nil {
			return nil, fmt.Errorf("cd2 %s: %w", method, err)
		}
		if hdr[0]&0x80 != 0 {
			trailer = true
			for _, line := range strings.Split(string(data), "\r\n") {
				k, v, ok := strings.Cut(line, ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "grpc-status") && strings.TrimSpace(v) != "0" {
					return nil, fmt.Errorf("cd2 %s: grpc-status %s", method, strings.TrimSpace(v))
				}
			}
			continue
		}
		replies = append(replies, data)
	}
	if !trailer {
		return nil, fmt.Errorf("cd2 %s: missing trailer", method)
	}
	return replies, nil
}

// --- minimal protobuf ---

type pbVal struct {
	n uint64
	b []byte
}

func pbVarint(v uint64) []byte {
	var out []byte
	for v > 127 {
		out = append(out, byte(v&127)|128)
		v >>= 7
	}
	return append(out, byte(v))
}

func pbText(field int, s string) []byte {
	out := pbVarint(uint64(field<<3 | 2))
	out = append(out, pbVarint(uint64(len(s)))...)
	return append(out, s...)
}

func pbFields(data []byte) (map[int][]pbVal, error) {
	out := map[int][]pbVal{}
	i := 0
	read := func() (uint64, error) {
		var v uint64
		for shift := 0; shift < 70; shift += 7 {
			if i >= len(data) {
				return 0, errors.New("pb: truncated varint")
			}
			b := data[i]
			i++
			v |= uint64(b&127) << shift
			if b < 128 {
				return v, nil
			}
		}
		return 0, errors.New("pb: bad varint")
	}
	for i < len(data) {
		key, err := read()
		if err != nil {
			return nil, err
		}
		field, wire := int(key>>3), key&7
		switch wire {
		case 0:
			v, err := read()
			if err != nil {
				return nil, err
			}
			out[field] = append(out[field], pbVal{n: v})
		case 1, 5:
			l := 8
			if wire == 5 {
				l = 4
			}
			if i+l > len(data) {
				return nil, errors.New("pb: truncated fixed")
			}
			out[field] = append(out[field], pbVal{b: data[i : i+l]})
			i += l
		case 2:
			l, err := read()
			if err != nil {
				return nil, err
			}
			if i+int(l) > len(data) {
				return nil, errors.New("pb: truncated bytes")
			}
			out[field] = append(out[field], pbVal{b: data[i : i+int(l)]})
			i += int(l)
		default:
			return nil, fmt.Errorf("pb: unsupported wire type %d", wire)
		}
	}
	return out, nil
}

func pbString(f map[int][]pbVal, n int) string {
	if v := f[n]; len(v) > 0 {
		return string(v[0].b)
	}
	return ""
}
