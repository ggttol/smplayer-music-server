package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"smplayer/internal/auth"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/lyrics"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

type failTransport struct {
	hits atomic.Int64
}

func (f *failTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.hits.Add(1)
	return nil, errors.New("unexpected third-party HTTP call: " + req.URL.String())
}

func TestAPIOnlineMetadataDisabledZeroRequestsAndModeEndpoint(t *testing.T) {
	dir := t.TempDir()
	musicDir := filepath.Join(dir, "music")
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	accounts, err := auth.New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	src, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}

	ft := &failTransport{}
	online := &lyrics.Online{
		Direct: &http.Client{Transport: ft},
		Proxy:  &http.Client{Transport: ft},
	}

	srv := &Server{
		S:              st,
		Lib:            &library.Lib{S: st},
		Auth:           accounts,
		Src:            src,
		Lyr:            &jobs.LyricsJob{S: st, Src: src, Online: online},
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnlineMetadata: false,
		SourceURL:      "https://example.org/smplayer-fork",
	}
	h := srv.Handler()

	// Public /api/auth/mode exposes library_mode, online_metadata, and source_url (AGPL-3.0 §13)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/mode", nil))
	if rec.Code != 200 {
		t.Fatalf("/api/auth/mode: %d %s", rec.Code, rec.Body.String())
	}
	var mode map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &mode); err != nil {
		t.Fatal(err)
	}
	if mode["library_mode"] != "local" || mode["online_metadata"] != false || mode["source_url"] != "https://example.org/smplayer-fork" {
		t.Fatalf("unexpected /api/auth/mode: %+v", mode)
	}

	// Seed admin user and a track without local lyrics
	ctx := context.Background()
	if _, err := accounts.CreateUser(ctx, "admin", "StrongPass123!", true); err != nil {
		t.Fatal(err)
	}
	tok, _, err := accounts.Login(ctx, "admin", "StrongPass123!", "test")
	if err != nil {
		t.Fatal(err)
	}
	st.DB.Exec(`INSERT INTO files(fid, path, name, ext, kind, present) VALUES('1001', '0/a.mp3', 'a.mp3', 'mp3', 'audio', 1)`)
	st.DB.Exec(`INSERT INTO tracks(id, key, fid, title, artist, duration_ms, present, added_at) VALUES(1, 'f:1001', '1001', '示例歌曲', '示例艺人', 60000, 1, '2026-01-01T00:00:00Z')`)

	// Interactive lyrics lookup must NOT call online providers when OnlineMetadata=false
	req := httptest.NewRequest("GET", "/api/lyrics/1?refresh=1", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET /api/lyrics/1: %d %s", rec.Code, rec.Body.String())
	}

	// Admin refetch must also respect OnlineMetadata=false
	req2 := httptest.NewRequest("POST", "/api/admin/lyrics/1/refetch", nil)
	req2.Header.Set("X-SMPlayer", "1")
	req2.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("POST /api/admin/lyrics/1/refetch: %d %s", rec2.Code, rec2.Body.String())
	}

	if hits := ft.hits.Load(); hits != 0 {
		t.Fatalf("expected 0 outbound HTTP calls with OnlineMetadata=false, got %d", hits)
	}
}
