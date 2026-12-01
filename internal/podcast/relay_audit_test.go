package podcast

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 审计 H1：远端返回网页时不能原样转发到本站源
func TestRelayRefusesHTML(t *testing.T) {
	AllowPrivate = true
	defer func() { AllowPrivate = false }()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<script>fetch(\"/api/me\")</script>"))
	}))
	defer up.Close()
	rec := httptest.NewRecorder()
	New("").Relay(rec, httptest.NewRequest(http.MethodGet, "/api/radios/1/stream", nil), up.URL+"/live.mp3")
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "<script>") {
		t.Fatalf("html relayed: %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing safety headers: %v", rec.Header())
	}
}

func TestRelayPassesAudio(t *testing.T) {
	AllowPrivate = true
	defer func() { AllowPrivate = false }()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("ID3fake"))
	}))
	defer up.Close()
	rec := httptest.NewRecorder()
	New("").Relay(rec, httptest.NewRequest(http.MethodGet, "/x", nil), up.URL+"/a.mp3")
	if rec.Code != http.StatusOK || rec.Body.String() != "ID3fake" || rec.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("audio not relayed: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
}
