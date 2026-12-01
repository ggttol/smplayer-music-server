package tlsserve

import "testing"

// 审计 L2：明文跳转只回显正常的主机名
func TestValidHost(t *testing.T) {
	for _, h := range []string{"example.com:8100", "example.com", "192.0.2.10:8100", "[::1]:8100"} {
		if !validHost.MatchString(h) {
			t.Errorf("%q refused", h)
		}
	}
	for _, h := range []string{"", "evil.com/x", "a@b.com", "evil.com\r\nSet-Cookie: x", "host:99999999", "a b"} {
		if validHost.MatchString(h) {
			t.Errorf("%q accepted", h)
		}
	}
}
