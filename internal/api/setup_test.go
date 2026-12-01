package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"smplayer/internal/auth"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/store"
)

func newSetupTestEnv(t *testing.T) (*Server, http.Handler, string, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "smplayer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	accounts, err := auth.New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	codePath := filepath.Join(dir, "setup-code.txt")
	setupState, code, err := auth.InitSetup(context.Background(), accounts, codePath)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		S:     st,
		Lib:   &library.Lib{S: st},
		Auth:  accounts,
		Setup: setupState,
		Lyr:   &jobs.LyricsJob{S: st},
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return srv, srv.Handler(), code, codePath
}

func doSetupReq(h http.Handler, ip string, csrf bool, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/setup", strings.NewReader(body))
	req.RemoteAddr = ip + ":12345"
	if csrf {
		req.Header.Set("X-SMPlayer", "1")
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSetupSuccessCSRFValidationAndCleanup(t *testing.T) {
	srv, h, code, codePath := newSetupTestEnv(t)

	// Mode initially reports setup_needed: true.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/mode", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/mode: %d %s", rec.Code, rec.Body.String())
	}
	var mode map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &mode); err != nil {
		t.Fatal(err)
	}
	if mode["setup_needed"] != true {
		t.Fatalf("setup_needed = %v, want true", mode["setup_needed"])
	}

	// Missing CSRF header must be rejected.
	rec = doSetupReq(h, "127.0.0.1", false, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("without CSRF: got %d, want 403", rec.Code)
	}

	// Valid code with weak password or invalid username fails with 400 without consuming setup code.
	rec = doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"short"}`, code))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("weak password: got %d %s, want 400", rec.Code, rec.Body.String())
	}
	rec = doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"a","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad username: got %d %s, want 400", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(codePath); err != nil {
		t.Fatalf("setup-code.txt should still exist after validation error: %v", err)
	}

	// Valid code + valid credentials succeeds, sets session cookie, deletes setup-code.txt.
	rec = doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid setup: got %d %s, want 200", rec.Code, rec.Body.String())
	}
	var me map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me["username"] != "owner" || me["is_admin"] != true {
		t.Fatalf("unexpected setup response: %+v", me)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup-code.txt should be deleted after setup: %v", err)
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.Value != "" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatalf("missing %s session cookie", auth.CookieName)
	}

	// Returned session immediately authenticates as admin.
	reqMe := httptest.NewRequest("GET", "/api/me", nil)
	reqMe.AddCookie(sessionCookie)
	recMe := httptest.NewRecorder()
	h.ServeHTTP(recMe, reqMe)
	if recMe.Code != http.StatusOK || !strings.Contains(recMe.Body.String(), `"is_admin":true`) {
		t.Fatalf("GET /api/me with setup session: %d %s", recMe.Code, recMe.Body.String())
	}
	reqAdmin := httptest.NewRequest("GET", "/api/admin/users", nil)
	reqAdmin.AddCookie(sessionCookie)
	recAdmin := httptest.NewRecorder()
	h.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/users with setup session: %d %s", recAdmin.Code, recAdmin.Body.String())
	}

	// Mode now reports setup_needed: false, and subsequent POST /api/setup is rejected with 409.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/mode", nil))
	json.Unmarshal(rec.Body.Bytes(), &mode)
	if mode["setup_needed"] != false {
		t.Fatalf("setup_needed after setup = %v, want false", mode["setup_needed"])
	}
	rec = doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"second","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusConflict {
		t.Fatalf("second setup: got %d %s, want 409", rec.Code, rec.Body.String())
	}
	if n, err := srv.Auth.UserCount(context.Background()); err != nil || n != 1 {
		t.Fatalf("user count = %d (err=%v), want 1", n, err)
	}
}

func TestSetupWrongCodeUniformErrorAndGlobalCapCannotBypassByIP(t *testing.T) {
	_, h, code, codePath := newSetupTestEnv(t)

	// Near-miss code vs completely wrong code vs empty code must produce identical errors.
	near := []byte(code)
	if near[len(near)-1] == '2' {
		near[len(near)-1] = '3'
	} else {
		near[len(near)-1] = '2'
	}
	recNear := doSetupReq(h, "10.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, string(near)))
	recEmpty := doSetupReq(h, "10.0.0.2", true, `{"code":"","username":"owner","password":"StrongPass123"}`)
	recWrong := doSetupReq(h, "10.0.0.3", true, `{"code":"WRONG-CODE","username":"owner","password":"StrongPass123"}`)
	if recNear.Code != http.StatusForbidden || recEmpty.Code != http.StatusForbidden || recWrong.Code != http.StatusForbidden {
		t.Fatalf("wrong codes status = %d/%d/%d, want 403", recNear.Code, recEmpty.Code, recWrong.Code)
	}
	if recNear.Body.String() != recEmpty.Body.String() || recEmpty.Body.String() != recWrong.Body.String() {
		t.Fatalf("error responses differ between near/empty/wrong: %q vs %q vs %q",
			recNear.Body.String(), recEmpty.Body.String(), recWrong.Body.String())
	}

	// Single IP hits per-IP rate limit after 10 failures (reuse existing limiter).
	for i := 0; i < 9; i++ {
		r := doSetupReq(h, "10.0.0.1", true, `{"code":"BAD","username":"owner","password":"StrongPass123"}`)
		if r.Code != http.StatusForbidden {
			t.Fatalf("per-IP attempt %d: got %d, want 403", i+2, r.Code)
		}
	}
	// 11th request from same IP 10.0.0.1 is rate-limited (429), without burning global attempts.
	rBlocked := doSetupReq(h, "10.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, code))
	if rBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("11th request from same IP: got %d %s, want 429", rBlocked.Code, rBlocked.Body.String())
	}

	// So far global failures = 12 (10 from 10.0.0.1 + 1 from 10.0.0.2 + 1 from 10.0.0.3).
	// Rotate through fresh IPs for the remaining 8 failures until global cap (20) triggers.
	for i := 13; i <= auth.MaxSetupFailures; i++ {
		ip := fmt.Sprintf("10.0.1.%d", i)
		r := doSetupReq(h, ip, true, `{"code":"BAD","username":"owner","password":"StrongPass123"}`)
		if i < auth.MaxSetupFailures {
			if r.Code != http.StatusForbidden {
				t.Fatalf("global attempt %d: got %d %s, want 403", i, r.Code, r.Body.String())
			}
		} else {
			if r.Code != http.StatusTooManyRequests || !strings.Contains(r.Body.String(), "重启") {
				t.Fatalf("global attempt %d: got %d %s, want 429 with restart hint", i, r.Code, r.Body.String())
			}
		}
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup-code.txt should be deleted after global cap: %v", err)
	}

	// Rotating to a brand-new IP with the REAL code must still fail (cannot bypass global cap).
	rAfter := doSetupReq(h, "10.0.9.99", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, code))
	if rAfter.Code != http.StatusTooManyRequests || !strings.Contains(rAfter.Body.String(), "重启") {
		t.Fatalf("real code after global cap from new IP: got %d %s, want 429", rAfter.Code, rAfter.Body.String())
	}
}

func TestSetupConcurrentTwoRequestsOnlyOneSucceeds(t *testing.T) {
	srv, h, code, codePath := newSetupTestEnv(t)

	start := make(chan struct{})
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, 2)
	names := []string{"firstadmin", "secondadmin"}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			body := fmt.Sprintf(`{"code":%q,"username":%q,"password":"StrongPass123"}`, code, names[idx])
			recs[idx] = doSetupReq(h, fmt.Sprintf("127.0.0.%d", idx+1), true, body)
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, conflictCount := 0, 0
	for _, r := range recs {
		switch r.Code {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent status %d: %s", r.Code, r.Body.String())
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent setup got ok=%d conflict=%d, want 1 and 1", okCount, conflictCount)
	}
	if n, err := srv.Auth.UserCount(context.Background()); err != nil || n != 1 {
		t.Fatalf("user count = %d (err=%v), want 1", n, err)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup-code.txt should be deleted: %v", err)
	}
}

func TestSetupRejectedWhenUsersAlreadyExist(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "smplayer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	accounts, err := auth.New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.CreateUser(context.Background(), "legacyadmin", "StrongPass123", true); err != nil {
		t.Fatal(err)
	}
	codePath := filepath.Join(dir, "setup-code.txt")
	if err := os.WriteFile(codePath, []byte("STALE-CODE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setupState, code, err := auth.InitSetup(context.Background(), accounts, codePath)
	if err != nil {
		t.Fatal(err)
	}
	if code != "" {
		t.Fatalf("expected empty setup code when users already exist, got %q", code)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale setup-code.txt was not removed: %v", err)
	}
	srv := &Server{
		S:     st,
		Lib:   &library.Lib{S: st},
		Auth:  accounts,
		Setup: setupState,
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/mode", nil))
	var mode map[string]any
	json.Unmarshal(rec.Body.Bytes(), &mode)
	if mode["setup_needed"] != false {
		t.Fatalf("setup_needed = %v, want false", mode["setup_needed"])
	}
	rec = doSetupReq(h, "127.0.0.1", true, `{"code":"STALE-CODE","username":"attacker","password":"StrongPass123"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("setup with existing user: got %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestSetupInvalidatedImmediatelyAfterCLIUseradd(t *testing.T) {
	srv, h, code, codePath := newSetupTestEnv(t)

	// Simulate CLI `smplayer useradd` inserting the first user while serve is running.
	if _, err := srv.Auth.CreateUser(context.Background(), "cliadmin", "StrongPass123", true); err != nil {
		t.Fatal(err)
	}

	// Next /api/auth/mode immediately reflects setup_needed: false and removes setup-code.txt.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/mode", nil))
	var mode map[string]any
	json.Unmarshal(rec.Body.Bytes(), &mode)
	if mode["setup_needed"] != false {
		t.Fatalf("setup_needed after useradd = %v, want false", mode["setup_needed"])
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup-code.txt should be removed once user exists: %v", err)
	}

	// Previously generated setup code is immediately rejected.
	rec = doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"late","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusConflict {
		t.Fatalf("setup after useradd: got %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestSetupCodeNeverLeakedInAnyAPIResponse(t *testing.T) {
	_, h, code, _ := newSetupTestEnv(t)
	compact := strings.ReplaceAll(code, "-", "")

	checkNoLeak := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		body := rec.Body.String()
		if strings.Contains(body, code) || strings.Contains(body, compact) {
			t.Fatalf("%s leaked setup code in body: %s", name, body)
		}
		for k, vals := range rec.Header() {
			for _, v := range vals {
				if strings.Contains(v, code) || strings.Contains(v, compact) {
					t.Fatalf("%s leaked setup code in header %s: %s", name, k, v)
				}
			}
		}
	}

	probes := []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/health", ""},
		{"GET", "/api/auth/mode", ""},
		{"GET", "/api/me", ""},
		{"GET", "/api/admin/status", ""},
		{"GET", "/api/setup-code.txt", ""},
		{"GET", "/android", ""},
		{"GET", "/android/setup-code.txt", ""},
		{"POST", "/api/auth/login", `{"username":"admin","password":"wrongpassword"}`},
		{"POST", "/api/setup", `{"code":"WRONG","username":"owner","password":"StrongPass123"}`},
	}
	for _, p := range probes {
		req := httptest.NewRequest(p.method, p.path, strings.NewReader(p.body))
		req.RemoteAddr = "127.0.0.1:12345"
		if p.method != "GET" {
			req.Header.Set("X-SMPlayer", "1")
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		checkNoLeak(p.method+" "+p.path, rec)
	}

	// Successful setup response also must never echo the setup code.
	rec := doSetupReq(h, "127.0.0.1", true, fmt.Sprintf(`{"code":%q,"username":"owner","password":"StrongPass123"}`, code))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid setup: %d %s", rec.Code, rec.Body.String())
	}
	checkNoLeak("POST /api/setup (ok)", rec)
}
