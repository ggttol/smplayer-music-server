package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Failure limits, shared by the web login and the Subsonic API so a client
// cannot keep guessing through one door after the other has locked.
const (
	limitWindow  = 15 * time.Minute
	limitPerUser = 10 // failed logins per username
	limitPerIP   = 30 // failed logins / invite codes per client address
	limitKeys    = 20000
)

// Limiter counts recent failures per key. The table is bounded: expired keys
// are dropped as it grows, and keys are short (usernames are length-checked
// before they get here), so unauthenticated requests cannot grow it forever.
type Limiter struct {
	mu   sync.Mutex
	fail map[string][]time.Time
	last time.Time // last full sweep
}

func (l *Limiter) recent(key string, now time.Time) []time.Time {
	cut := now.Add(-limitWindow)
	ts := l.fail[key]
	i := 0
	for i < len(ts) && !ts[i].After(cut) {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.fail, key)
		return nil
	}
	l.fail[key] = ts
	return ts
}

func (l *Limiter) sweep(now time.Time) {
	if len(l.fail) < limitKeys && now.Sub(l.last) < time.Minute {
		return
	}
	l.last = now
	for k := range l.fail {
		l.recent(k, now)
	}
	// Still full of live keys (a flood from many addresses): forget the lot rather than grow.
	if len(l.fail) >= limitKeys {
		clear(l.fail)
	}
}

// Blocked reports whether any key has reached its limit.
func (l *Limiter) Blocked(keys map[string]int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail == nil {
		return false
	}
	now := time.Now()
	for k, max := range keys {
		if len(l.recent(k, now)) >= max {
			return true
		}
	}
	return false
}

// Note records one failure under every key.
func (l *Limiter) Note(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail == nil {
		l.fail = map[string][]time.Time{}
	}
	now := time.Now()
	l.sweep(now)
	for _, k := range keys {
		ts := l.fail[k]
		if len(ts) >= 64 { // the limits are far lower; keep entries bounded per key too
			ts = ts[1:]
		}
		l.fail[k] = append(ts, now)
	}
}

// LoginKeys are the limiter keys for a login attempt.
func LoginKeys(username, ip string) map[string]int {
	return map[string]int{"user:" + strings.ToLower(strings.TrimSpace(username)): limitPerUser, "ip:" + ip: limitPerIP}
}

// InviteKeys are the limiter keys for an invite code attempt (per address,
// so one visitor guessing codes cannot lock registration for everyone).
func InviteKeys(ip string) map[string]int { return map[string]int{"invite:" + ip: 10} }

// SetupKeys are the limiter keys for a first-time setup attempt (reuses the
// per-IP login failure bucket and caps per-IP setup guesses).
func SetupKeys(ip string) map[string]int {
	return map[string]int{"setup:" + ip: limitPerUser, "ip:" + ip: limitPerIP}
}

func keysOf(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// NoteKeys records a failure under all keys of m.
func (l *Limiter) NoteKeys(m map[string]int) { l.Note(keysOf(m)...) }

// ClientIP returns the direct connecting IP from r.RemoteAddr, ignoring all
// proxy headers. Use (*Auth).ClientIP when trusted reverse proxies are configured.
func ClientIP(r *http.Request) string {
	return ClientIPFrom(r, nil)
}

// ClientIP resolves the real client IP for r. X-Forwarded-For is NEVER trusted
// unless the direct peer (r.RemoteAddr) matches a configured TrustedProxies
// CIDR/IP. When trusted, X-Forwarded-For is walked right-to-left skipping
// trusted hops so client-supplied left entries cannot spoof the IP. If every
// X-Forwarded-For entry is trusted, the leftmost valid entry is returned; if
// X-Forwarded-For is absent or malformed, the direct peer IP is returned.
// X-Real-IP is intentionally ignored because proxies such as Caddy forward
// client-supplied X-Real-IP headers verbatim.
func (a *Auth) ClientIP(r *http.Request) string {
	if a == nil {
		return ClientIPFrom(r, nil)
	}
	return ClientIPFrom(r, a.TrustedProxies)
}

// ClientIPFrom resolves the client IP using trusted proxy prefixes.
func ClientIPFrom(r *http.Request, trusted []netip.Prefix) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	peer, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if len(trusted) == 0 || !isTrustedIP(peer, trusted) {
		return peer.String()
	}
	// Peer is a trusted reverse proxy: inspect X-Forwarded-For right-to-left.
	if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
		var parts []string
		for _, v := range vals {
			for _, seg := range strings.Split(v, ",") {
				if s := strings.TrimSpace(seg); s != "" {
					parts = append(parts, s)
				}
			}
		}
		var leftmost netip.Addr
		for i := len(parts) - 1; i >= 0; i-- {
			ip, err := netip.ParseAddr(parts[i])
			if err != nil {
				// Malformed entry on the trusted boundary: do not trust anything further left.
				return peer.String()
			}
			ip = ip.Unmap()
			if !isTrustedIP(ip, trusted) {
				return ip.String()
			}
			leftmost = ip
		}
		if leftmost.IsValid() {
			return leftmost.String()
		}
	}
	return peer.String()
}

func isTrustedIP(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// PlausibleUsername is a cheap check before a username is used as a key or
// looked up: anything that could never be a valid account is refused outright.
func PlausibleUsername(u string) bool { return validUsername(strings.TrimSpace(u)) }

// SignupKeys limit open registrations (no invite code): a few accounts per
// address per window, so one visitor cannot create accounts in bulk.
func SignupKeys(ip string) map[string]int { return map[string]int{"signup:" + ip: 3} }
