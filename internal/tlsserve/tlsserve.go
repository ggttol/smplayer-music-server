// Package tlsserve serves HTTPS straight from a PEM file, for deployments
// without a reverse proxy in front: plain-http requests on the same port are
// redirected to https, and a renewed certificate file is picked up without a
// restart.
package tlsserve

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Serve runs hs on addr with TLS. certFile and keyFile may be the same file
// (certificate chain and key in one PEM).
func Serve(hs *http.Server, addr, certFile, keyFile string) error {
	if keyFile == "" {
		keyFile = certFile
	}
	c := &certs{cert: certFile, key: keyFile}
	if _, err := c.get(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	hs.TLSConfig = &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1"},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return c.get() },
	}
	return hs.Serve(tls.NewListener(&sniffer{Listener: ln, tlsConns: make(chan net.Conn)}, hs.TLSConfig))
}

// certs reloads the key pair when the files change (checked once a minute).
type certs struct {
	warned    time.Time // last expiry warning
	cert, key string
	mu        sync.Mutex
	cur       *tls.Certificate
	mod       time.Time
	checked   time.Time
}

func (c *certs) get() (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil && time.Since(c.checked) < time.Minute {
		return c.cur, nil
	}
	c.checked = time.Now()
	st, err := os.Stat(c.cert)
	if err != nil {
		if c.cur != nil {
			return c.cur, nil
		}
		return nil, err
	}
	if c.cur != nil && st.ModTime().Equal(c.mod) {
		c.warnExpiry()
		return c.cur, nil
	}
	pair, err := tls.LoadX509KeyPair(c.cert, c.key)
	if err != nil {
		if c.cur != nil {
			return c.cur, nil // half-written renewal: keep serving the old one
		}
		return nil, err
	}
	c.cur, c.mod = &pair, st.ModTime()
	c.warnExpiry()
	return c.cur, nil
}

// validHost is a plain host name or IP with an optional port: anything else in
// Host (spaces, @, slashes, CR/LF) is not echoed into the redirect.
var validHost = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.-]+)(:[0-9]{1,5})?$`)

// warnExpiry logs (at most daily) when the certificate in use expires within 14 days,
// e.g. because the periodic pull keeps failing.
func (c *certs) warnExpiry() {
	if c.cur == nil || time.Since(c.warned) < 24*time.Hour {
		return
	}
	leaf := c.cur.Leaf
	if leaf == nil && len(c.cur.Certificate) > 0 {
		leaf, _ = x509.ParseCertificate(c.cur.Certificate[0])
	}
	if leaf != nil && time.Until(leaf.NotAfter) < 14*24*time.Hour {
		c.warned = time.Now()
		slog.Warn("tls certificate expires soon", "not_after", leaf.NotAfter.Format(time.RFC3339), "file", c.cert)
	}
}

// sniffer hands TLS connections on and answers plain HTTP with a redirect.
type sniffer struct {
	net.Listener
	tlsConns chan net.Conn
	once     sync.Once
	err      error
}

func (s *sniffer) Accept() (net.Conn, error) {
	s.once.Do(func() { go s.loop() })
	c, ok := <-s.tlsConns
	if !ok {
		return nil, s.err
	}
	return c, nil
}

func (s *sniffer) loop() {
	for {
		c, err := s.Listener.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			s.err = err
			close(s.tlsConns)
			return
		}
		go s.sniff(c)
	}
}

func (s *sniffer) sniff(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReader(c)
	b, err := br.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	c.SetReadDeadline(time.Time{})
	pc := &peeked{Conn: c, r: br}
	if b[0] == 0x16 { // TLS handshake record
		defer func() { // listener closed meanwhile: don't leak the connection
			if recover() != nil {
				pc.Close()
			}
		}()
		s.tlsConns <- pc
		return
	}
	redirect(pc)
}

func redirect(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	req, err := http.ReadRequest(bufio.NewReader(c))
	if err != nil || !validHost.MatchString(req.Host) {
		return
	}
	uri := req.URL.RequestURI()
	if !strings.HasPrefix(uri, "/") || strings.HasPrefix(uri, "//") {
		uri = "/" // absolute-form or protocol-relative request line: never redirect off-site
	}
	u := "https://" + req.Host + uri
	resp := &http.Response{StatusCode: http.StatusPermanentRedirect, ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Location": {u}, "Connection": {"close"}}, Close: true}
	resp.Write(c)
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p *peeked) Read(b []byte) (int, error) { return p.r.Read(b) }
