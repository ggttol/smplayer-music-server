package stream

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"smplayer/internal/cd2"
	"smplayer/internal/storage"
)

// TestCD2FetchHeadDoesNotRetryOn403 verifies that fetchHead issues a single
// upstream request without retrying on 403/5xx (matching main branch behavior).
func TestCD2FetchHeadDoesNotRetryOn403(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	cl := cd2.New(srv.URL, "", "/music", "", 0)
	cl.SetTemplate(srv.URL+"/static/", "?token=t")
	src := storage.NewCD2(cl)
	st := New(src, "ffmpeg", filepath.Join(t.TempDir(), "cache"), 1, nil)
	err := st.fetchHead(Source{Key: "k1", Path: "/a/b.flac", Ext: "flac"}, filepath.Join(t.TempDir(), "head.bin"))
	if err == nil {
		t.Fatal("expected error on 403")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("fetchHead made %d upstream requests on 403, want exactly 1 (no hidden retry)", got)
	}
}
