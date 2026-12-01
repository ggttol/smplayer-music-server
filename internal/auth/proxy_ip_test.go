package auth

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func TestClientIPNotSpoofable(t *testing.T) {
	// 1. Default (no trusted proxies): X-Forwarded-For and X-Real-IP are completely ignored.
	req := httptest.NewRequest("POST", "/api/auth/login", nil)
	req.RemoteAddr = "198.51.100.10:54321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("X-Real-IP", "5.6.7.8")
	if got := ClientIPFrom(req, nil); got != "198.51.100.10" {
		t.Fatalf("untrusted default: got %q, want 198.51.100.10", got)
	}

	trusted := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("10.0.0.0/8"),
	}

	// 2. Direct client from untrusted IP trying to spoof XFF: ignored.
	if got := ClientIPFrom(req, trusted); got != "198.51.100.10" {
		t.Fatalf("untrusted peer with XFF: got %q, want 198.51.100.10", got)
	}

	// 3. Trusted proxy appends real client IP on the right; attacker injected fake IP on the left.
	req2 := httptest.NewRequest("POST", "/api/auth/login", nil)
	req2.RemoteAddr = "127.0.0.1:41234"
	req2.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.42")
	if got := ClientIPFrom(req2, trusted); got != "203.0.113.42" {
		t.Fatalf("spoofed left XFF: got %q, want 203.0.113.42", got)
	}

	// 4. Multi-hop trusted proxies: walk right-to-left skipping trusted hops.
	req3 := httptest.NewRequest("POST", "/api/auth/login", nil)
	req3.RemoteAddr = "127.0.0.1:41235"
	req3.Header.Set("X-Forwarded-For", "8.8.8.8, 203.0.113.77, 10.1.2.3")
	if got := ClientIPFrom(req3, trusted); got != "203.0.113.77" {
		t.Fatalf("multi-hop XFF: got %q, want 203.0.113.77", got)
	}

	// 5. Malformed rightmost XFF entry falls back safely to peer IP (does not trust left entries).
	req4 := httptest.NewRequest("POST", "/api/auth/login", nil)
	req4.RemoteAddr = "127.0.0.1:41236"
	req4.Header.Set("X-Forwarded-For", "203.0.113.77, garbage")
	if got := ClientIPFrom(req4, trusted); got != "127.0.0.1" {
		t.Fatalf("malformed XFF: got %q, want 127.0.0.1", got)
	}

	// 5b. X-Real-IP is NEVER trusted even behind a trusted proxy (Caddy forwards client X-Real-IP verbatim).
	req5 := httptest.NewRequest("POST", "/api/auth/login", nil)
	req5.RemoteAddr = "127.0.0.1:41237"
	req5.Header.Set("X-Real-IP", "1.2.3.4")
	if got := ClientIPFrom(req5, trusted); got != "127.0.0.1" {
		t.Fatalf("trusted peer with X-Real-IP only: got %q, want 127.0.0.1", got)
	}

	// 5c. All-trusted XFF chain returns the leftmost valid entry and still ignores X-Real-IP.
	req6 := httptest.NewRequest("POST", "/api/auth/login", nil)
	req6.RemoteAddr = "127.0.0.1:41238"
	req6.Header.Set("X-Forwarded-For", "10.0.0.5, 10.0.0.6")
	req6.Header.Set("X-Real-IP", "1.2.3.4")
	if got := ClientIPFrom(req6, trusted); got != "10.0.0.5" {
		t.Fatalf("all-trusted XFF with X-Real-IP: got %q, want 10.0.0.5", got)
	}

	// 6. Rate limiter cannot be bypassed by rotating spoofed X-Forwarded-For headers.
	var lim Limiter
	for i := 0; i < limitPerIP; i++ {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "198.51.100.99:50000"
		r.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('1'+i%9)))
		lim.Note("ip:" + ClientIPFrom(r, nil))
	}
	checkReq := httptest.NewRequest("POST", "/api/auth/login", nil)
	checkReq.RemoteAddr = "198.51.100.99:50001"
	checkReq.Header.Set("X-Forwarded-For", "203.0.113.250")
	if !lim.Blocked(LoginKeys("anyuser", ClientIPFrom(checkReq, nil))) {
		t.Fatal("rate limit bypassed via forged X-Forwarded-For")
	}
}

func TestBootstrapAdmin(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Weak password refused
	if _, err := a.BootstrapAdmin(ctx, "admin", "short"); err != ErrWeakPassword {
		t.Fatalf("weak password: got %v, want ErrWeakPassword", err)
	}
	// First run creates admin
	created, err := a.BootstrapAdmin(ctx, "admin", "StrongPass123!")
	if err != nil || !created {
		t.Fatalf("bootstrap first admin: created=%v err=%v", created, err)
	}
	// Second run does nothing (never overwrites or adds another admin)
	created, err = a.BootstrapAdmin(ctx, "attacker", "AnotherPass123!")
	if err != nil || created {
		t.Fatalf("second bootstrap should be no-op: created=%v err=%v", created, err)
	}
	n, err := a.UserCount(ctx)
	if err != nil || n != 1 {
		t.Fatalf("user count = %d, want 1", n)
	}
}
