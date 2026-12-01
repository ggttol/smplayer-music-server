// Package proxycfg holds the one outbound proxy (lyrics, Wikipedia, podcast
// feeds abroad). It can change while the server runs: the HTTP transports
// ask Func for every request instead of keeping a URL of their own.
package proxycfg

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
)

var current atomic.Pointer[url.URL]

// Parse checks a proxy address; "" (connect directly) gives nil.
func Parse(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return nil, errors.New("代理地址要写成 http://主机:端口 或 socks5://主机:端口")
	}
	return u, nil
}

// Set changes the proxy; "" means connect directly.
func Set(raw string) error {
	u, err := Parse(raw)
	if err != nil {
		return err
	}
	current.Store(u)
	return nil
}

// Func is an http.Transport.Proxy: the proxy set now, or none.
func Func(*http.Request) (*url.URL, error) { return current.Load(), nil }

// On reports whether a proxy is set.
func On() bool { return current.Load() != nil }
