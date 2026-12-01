package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"smplayer/internal/auth"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/store"
)

func TestWebAccountBoundaries(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB.Close() })
	accounts, err := auth.New(db, filepath.Join(dir, "secret"), false)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{S: db, Lib: &library.Lib{S: db}, Auth: accounts, Lyr: &jobs.LyricsJob{S: db}, Log: slog.Default()}
	handler := server.Handler()
	ctx := context.Background()
	login := func(name string, admin bool) (string, string) {
		t.Helper()
		id, err := accounts.CreateUser(ctx, name, "testpassword", admin)
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := accounts.Login(ctx, name, "testpassword", "test")
		if err != nil {
			t.Fatal(err)
		}
		return token, strconv.FormatInt(id, 10)
	}
	member, memberID := login("member", false)
	admin, adminID := login("admin", true)
	request := func(method, path, token, account, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-SMPlayer", "1")
		req.Header.Set("X-SMPlayer-User", account)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, res.Code, res.Body.String(), status)
		}
		return res
	}
	request("GET", "/api/admin/users", member, memberID, "", 403)
	request("PUT", "/api/player", admin, memberID, `{"ids":[1]}`, 401)
	if res := request("GET", "/api/player", admin, adminID, "", 200); !strings.Contains(res.Body.String(), `"state":null`) {
		t.Fatal(res.Body.String())
	}
	res := request("POST", "/api/playlists", member, memberID, `{"name":"private"}`, 200)
	var playlist Playlist
	if err := json.Unmarshal(res.Body.Bytes(), &playlist); err != nil || playlist.ID == 0 {
		t.Fatal(res.Body.String())
	}
	path := "/api/playlists/" + strconv.FormatInt(playlist.ID, 10)
	request("GET", path, admin, adminID, "", 404)
	request("PATCH", path, member, memberID, `{"public":true}`, 200)
	request("GET", path, admin, adminID, "", 200)
	request("PUT", path+"/tracks", admin, adminID, `{"track_ids":[]}`, 404)
	request("DELETE", path, admin, adminID, "", 404)
	if _, err := db.DB.Exec(`INSERT INTO tracks(id,key,fid,title,added_at) VALUES(1,'one','1','song','')`); err != nil {
		t.Fatal(err)
	}
	request("DELETE", "/api/admin/lyrics/1", admin, adminID, "", 200)
	if err := server.Lyr.Save(ctx, 1, jobs.Lyrics{Source: "tag", LRC: "late", Grade: 1}); err != nil {
		t.Fatal(err)
	}
	res = request("GET", "/api/lyrics/1?refresh=1", member, memberID, "", 200)
	if !strings.Contains(res.Body.String(), `"source":"none"`) {
		t.Fatal(res.Body.String())
	}
	res = request("GET", "/api/admin/lyrics/counts", admin, adminID, "", 200)
	var counts map[string]int
	if err := json.Unmarshal(res.Body.Bytes(), &counts); err != nil || counts["removed"] != 1 || counts["all"] != 1 || counts["pending"] != 0 {
		t.Fatal(res.Body.String())
	}
	request("DELETE", "/api/admin/users/"+memberID+"/sessions/all", admin, adminID, "", 200)
	request("GET", "/api/me", member, memberID, "", 401)
}
