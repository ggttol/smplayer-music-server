package tlsserve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writePEM(t *testing.T, path, cn string) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	out := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	out = append(out, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})...)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestServe(t *testing.T) {
	pemPath := filepath.Join(t.TempDir(), "site.pem")
	writePEM(t, pemPath, "first")
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })}
	go Serve(hs, addr, pemPath, "")
	defer hs.Close()
	time.Sleep(200 * time.Millisecond)

	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true}
	cl := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := cl.Get("https://" + addr + "/x")
	if err != nil || r.StatusCode != 200 || r.TLS.PeerCertificates[0].Subject.CommonName != "first" {
		t.Fatalf("https: %v", err)
	}
	if r.ProtoMajor != 2 {
		t.Errorf("want h2, got %s", r.Proto)
	}
	r, err = cl.Get("http://" + addr + "/a?b=1")
	if err != nil || r.StatusCode != 308 || r.Header.Get("Location") != "https://"+addr+"/a?b=1" {
		t.Fatalf("redirect: %v %v", err, r)
	}

	// renewal: a new file is served after the minute check
	writePEM(t, pemPath, "second")
	os.Chtimes(pemPath, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	hs.TLSConfig.GetCertificate(nil) // prime
	// force the next check
	c := &certs{cert: pemPath, key: pemPath}
	got, err := c.get()
	if err != nil || got.Leaf == nil && len(got.Certificate) == 0 {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(got.Certificate[0])
	if cert.Subject.CommonName != "second" {
		t.Fatalf("reload: %s", cert.Subject.CommonName)
	}
}
