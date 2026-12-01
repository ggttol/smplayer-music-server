package subsonic

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"smplayer/internal/api"
	"smplayer/internal/auth"
	"smplayer/internal/library"
	"smplayer/internal/podcast"
	"smplayer/internal/store"
)

type fixture struct {
	t   *testing.T
	st  *store.Store
	srv *api.Server
	h   *Handler
	uid int64
}

func newFixture(t *testing.T) *fixture {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := a.CreateUser(context.Background(), "fam", "account-pw-1", false)
	if err != nil {
		t.Fatal(err)
	}
	lib := &library.Lib{S: st}
	srv := &api.Server{S: st, Lib: lib, Auth: a, Net: podcast.New(""), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return &fixture{t: t, st: st, srv: srv, h: New(st, lib, a, nil, srv), uid: uid}
}

// call runs a Subsonic method and returns the decoded subsonic-response.
func (f *fixture) call(method string, params ...string) map[string]any {
	v := url.Values{"u": {"fam"}, "p": {"account-pw-1"}, "f": {"json"}, "c": {"subsonicmusic"}}
	for i := 0; i+1 < len(params); i += 2 {
		v.Add(params[i], params[i+1])
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest("GET", "/rest/"+method+"?"+v.Encode(), nil))
	var out map[string]map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%s: %v: %s", method, err, w.Body.String())
	}
	r := out["subsonic-response"]
	if r["status"] != "ok" {
		f.t.Fatalf("%s failed: %v", method, r["error"])
	}
	return r
}

func TestRadioStations(t *testing.T) {
	f := newFixture(t)
	f.call("createInternetRadioStation", "name", "Jazz", "streamUrl", "http://radio.example/jazz", "homepageUrl", "https://radio.example")
	r := f.call("getInternetRadioStations")
	list := r["internetRadioStations"].(map[string]any)["internetRadioStation"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["streamUrl"] != "http://radio.example/jazz" || list[0].(map[string]any)["homePageUrl"] != "https://radio.example" {
		t.Fatalf("stations: %v", list)
	}
	id := list[0].(map[string]any)["id"].(string)
	f.call("updateInternetRadioStation", "id", id, "name", "Jazz FM", "streamUrl", "http://radio.example/jazz2")
	r = f.call("getInternetRadioStations")
	if s := r["internetRadioStations"].(map[string]any)["internetRadioStation"].([]any)[0].(map[string]any); s["name"] != "Jazz FM" {
		t.Fatalf("update: %v", s)
	}
	f.call("deleteInternetRadioStation", "id", id)
	r = f.call("getInternetRadioStations")
	if l := r["internetRadioStations"].(map[string]any)["internetRadioStation"].([]any); len(l) != 0 {
		t.Fatalf("delete: %v", l)
	}
}

func TestRatingsAndSmartAndStats(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.call("setRating", "id", "tr-7", "rating", "4")
	f.call("setRating", "id", "al-3", "rating", "5")
	if r := api.Ratings(ctx, f.st.DB, f.uid, "track"); r[7] != 4 {
		t.Fatalf("track rating: %v", r)
	}
	f.call("setRating", "id", "tr-7", "rating", "0")
	if r := api.Ratings(ctx, f.st.DB, f.uid, "track"); len(r) != 0 {
		t.Fatalf("cleared rating: %v", r)
	}

	data := `[{"id":"A","name":"高分好歌","source":"library","minRating":4,"skipPlayedDays":0,"losslessOnly":false,"hiResOnly":false,"order":"random","limit":100}]`
	f.call("saveSmartPlaylists", "data", data)
	if got := f.call("getSmartPlaylists")["smartPlaylists"].(map[string]any)["data"]; got != data {
		t.Fatalf("smart: %v", got)
	}
	y1, y2 := 1990, 1999
	for _, src := range []string{"library", "starred", "newestAlbums", "frequentAlbums", "recentAlbums", "highestAlbums"} {
		for _, ord := range []string{"random", "newest", "oldest", "mostPlayed", "leastPlayed", "title"} {
			if _, err := f.srv.GenerateSmart(ctx, f.uid, api.SmartRule{Source: src, Order: ord, FromYear: &y1, ToYear: &y2, MinRating: 3,
				SkipPlayedDays: 30, LosslessOnly: true, Limit: 10}); err != nil {
				t.Fatalf("%s/%s: %v", src, ord, err)
			}
		}
	}
	if _, err := f.srv.GenerateSmart(ctx, f.uid, api.SmartRule{Source: "library", HiResOnly: true}); err != nil {
		t.Fatal(err)
	}
	f.call("getSmartPlaylistSongs", "rule", `{"source":"starred","order":"title","limit":5,"fromYear":1990,"toYear":1999}`)

	// one track, played twice this year
	db := f.st.DB
	db.Exec(`INSERT INTO artists(id, name) VALUES(1, '陈奕迅')`)
	db.Exec(`INSERT INTO albums(id, folder_cid, artist_id, title, year, added_at) VALUES(3, 'c3', 1, 'U87', 2005, '2026-01-01T00:00:00Z')`)
	db.Exec(`INSERT INTO files(fid, path, name, ext, kind) VALUES('f1', 'a/b.flac', 'b.flac', 'flac', 'audio')`)
	if _, err := db.Exec(`INSERT INTO tracks(id, key, fid, title, artist, artist_id, album_id, added_at) VALUES(7, 'k7', 'f1', '浮夸', '陈奕迅', 1, 3, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, at := range []time.Time{now.Add(-time.Hour), now.Add(-2 * time.Hour)} {
		db.Exec(`INSERT INTO plays(user_id, track_id, played_at, ms_played) VALUES(?, 7, ?, 180000)`, f.uid, at.Format(time.RFC3339))
	}
	ps := f.call("getPlayStats", "year", now.Format("2006"))["playStats"].(map[string]any)
	if ps["plays"].(float64) != 2 || ps["minutes"].(float64) != 6 || len(ps["hour"].([]any)) != 24 || len(ps["month"].([]any)) != 12 {
		t.Fatalf("stats: %v", ps)
	}
	if s := ps["song"].([]any)[0].(map[string]any); s["id"] != "tr-7" || s["playCount"].(float64) != 2 {
		t.Fatalf("top song: %v", s)
	}
	if a := ps["album"].([]any)[0].(map[string]any); a["id"] != "al-3" || a["artist"] != "陈奕迅" {
		t.Fatalf("top album: %v", a)
	}
	if ps["firstSong"].(map[string]any)["played"] == "" {
		t.Fatalf("first: %v", ps["firstSong"])
	}
	if ps := f.call("getPlayStats", "year", "1999")["playStats"].(map[string]any); ps["plays"].(float64) != 0 {
		t.Fatalf("other year: %v", ps)
	}
	h := f.call("getPlayHistory")["playHistory"].(map[string]any)["entry"].([]any)
	if len(h) != 1 || h[0].(map[string]any)["playCount"].(float64) != 2 || h[0].(map[string]any)["played"] == "" {
		t.Fatalf("history: %v", h)
	}
	// album rating shows in album lists; highest lists rated albums
	f.call("setRating", "id", "tr-7", "rating", "3")
	al := f.call("getAlbumList2", "type", "highest", "size", "10")["albumList2"].(map[string]any)["album"].([]any)
	if len(al) != 1 || al[0].(map[string]any)["userRating"].(float64) != 5 {
		t.Fatalf("highest: %v", al)
	}
	song := f.call("getAlbum", "id", "al-3")["album"].(map[string]any)["song"].([]any)[0].(map[string]any)
	if song["userRating"].(float64) != 3 {
		t.Fatalf("song rating: %v", song)
	}
}

func TestAlbumListRegion(t *testing.T) {
	f := newFixture(t)
	db := f.st.DB
	db.Exec(`INSERT INTO artists(id, name, region) VALUES(1, 'A', '华语'), (2, 'B', '欧美')`)
	db.Exec(`INSERT INTO albums(id, folder_cid, artist_id, title, year, hires, added_at) VALUES
		(1, 'c1', 1, '华语专辑', 2001, 1, '2026-01-01T00:00:00Z'), (2, 'c2', 2, 'Western', 2002, 0, '2026-01-02T00:00:00Z')`)
	ids := func(params ...string) []string {
		var out []string
		for _, a := range f.call("getAlbumList2", params...)["albumList2"].(map[string]any)["album"].([]any) {
			out = append(out, a.(map[string]any)["id"].(string))
		}
		return out
	}
	if got := ids("type", "newest", "region", "欧美"); strings.Join(got, ",") != "al-2" {
		t.Fatalf("region: %v", got)
	}
	if got := ids("type", "hires"); strings.Join(got, ",") != "al-1" {
		t.Fatalf("hires: %v", got)
	}
	if got := ids("type", "byYear", "fromYear", "2000", "toYear", "2010", "region", "华语"); strings.Join(got, ",") != "al-1" {
		t.Fatalf("byYear region: %v", got)
	}
}

func TestPodcasts(t *testing.T) {
	podcast.AllowPrivate = true
	defer func() { podcast.AllowPrivate = false }()
	var base string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			w.Write([]byte(`<rss xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>测试播客</title>
<item><title>一</title><guid>g1</guid><pubDate>Mon, 6 Oct 2026 08:00:00 GMT</pubDate><enclosure url="` + base + `/a.mp3" type="audio/mpeg" length="10"/></item>
</channel></rss>`))
		case "/a.mp3":
			http.ServeContent(w, r, "a.mp3", time.Time{}, strings.NewReader("0123456789"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	base = ts.URL
	f := newFixture(t)
	f.call("createPodcastChannel", "url", ts.URL+"/feed")
	var ch map[string]any
	for i := 0; i < 50; i++ {
		cs := f.call("getPodcasts")["podcasts"].(map[string]any)["channel"].([]any)
		if ch = cs[0].(map[string]any); ch["status"] == "completed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ch["title"] != "测试播客" {
		t.Fatalf("channel: %v", ch)
	}
	eps := f.call("getPodcasts", "id", ch["id"].(string))["podcasts"].(map[string]any)["channel"].([]any)[0].(map[string]any)["episode"].([]any)
	ep := eps[0].(map[string]any)
	if ep["title"] != "一" || ep["status"] != "completed" || ep["suffix"] != "mp3" {
		t.Fatalf("episode: %v", ep)
	}
	if n := f.call("getNewestPodcasts")["newestPodcasts"].(map[string]any)["episode"].([]any); len(n) != 1 {
		t.Fatalf("newest: %v", n)
	}
	v := url.Values{"u": {"fam"}, "p": {"account-pw-1"}, "id": {ep["streamId"].(string)}}
	req := httptest.NewRequest("GET", "/rest/stream?"+v.Encode(), nil)
	req.Header.Set("Range", "bytes=2-5")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, req)
	if w.Code != 206 || w.Body.String() != "2345" {
		t.Fatalf("stream: %d %q", w.Code, w.Body.String())
	}
	f.call("deletePodcastChannel", "id", ch["id"].(string))
	if cs := f.call("getPodcasts")["podcasts"].(map[string]any)["channel"].([]any); len(cs) != 0 {
		t.Fatalf("after delete: %v", cs)
	}
}
