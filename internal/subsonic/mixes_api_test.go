package subsonic

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

func TestMixes(t *testing.T) {
	f := newFixture(t)
	db := f.st.DB
	db.Exec(`INSERT INTO files(fid, path, name, ext, kind) VALUES('f1', 'a/b.flac', 'b.flac', 'flac', 'audio')`)
	titles := []string{"快歌", "慢歌", "太慢", "没节拍", "没测过", "快歌"}
	for i := 1; i <= 20; i++ {
		title := fmt.Sprint("歌", i)
		if i <= len(titles) {
			title = titles[i-1]
		}
		if _, err := db.Exec(`INSERT INTO tracks(id, key, fid, title, artist, artist_id, added_at) VALUES(?, ?, 'f1', ?, '歌手', 1, '2026-01-01T00:00:00Z')`,
			i, fmt.Sprint("k", i), title); err != nil {
			t.Fatal(err)
		}
		if i <= len(titles) {
			db.Exec(`INSERT INTO mix_tracks(mix, track_id, score) VALUES('run', ?, ?)`, i, 1<<(10-i))
		}
		db.Exec(`INSERT INTO mix_tracks(mix, track_id, score) VALUES('healing', ?, ?)`, i, 1<<(30-i))
	}
	db.Exec(`INSERT INTO mixes(id, updated_at, playlists) VALUES('run', '2026-11-02T00:00:00Z', 24), ('healing', '2026-11-02T00:00:00Z', 16)`)
	db.Exec(`INSERT INTO mix_sources(mix, playlist_id, name, plays) VALUES('healing', 1, '治愈系', 100), ('healing', 2, '温柔', 300)`)

	f.call("reportBpm", "id", "tr-1", "bpm", "168.4", "confidence", "0.6")
	f.call("reportBpm", "id", "tr-2", "bpm", "86", "confidence", "0.5")  // 两步一拍
	f.call("reportBpm", "id", "tr-3", "bpm", "120", "confidence", "0.5") // 要变速 30%
	f.call("reportBpm", "id", "tr-4", "bpm", "100", "confidence", "0.1") // 没有稳定节拍
	f.call("reportBpm", "id", "tr-6", "bpm", "170", "confidence", "0.7") // 同名的另一个版本
	f.call("reportBpm", "id", "tr-1", "bpm", "90", "confidence", "0.9")  // 测好的不被覆盖
	var bpm float64
	db.QueryRow(`SELECT bpm FROM tracks WHERE id=1`).Scan(&bpm)
	if bpm != 168.4 {
		t.Fatalf("bpm overwritten: %v", bpm)
	}
	songs := func(params ...string) []string {
		var out []string
		for _, s := range f.call("getMixSongs", params...)["mixSongs"].(map[string]any)["song"].([]any) {
			out = append(out, s.(map[string]any)["title"].(string))
		}
		return out
	}
	sorted := func(s []string) string { sort.Strings(s); return strings.Join(s, ",") }
	// 跑步按步频：对不上的、没节拍的不放，没测过的照放
	if got := sorted(songs("id", "run", "cadence", "172")); got != "快歌,慢歌,没测过" {
		t.Fatalf("run: %v", got)
	}
	// 不按步频时按分数排（同名只留一版）
	if got := strings.Join(songs("id", "run"), ","); got != "快歌,慢歌,太慢,没节拍,没测过" {
		t.Fatalf("run by score: %v", got)
	}
	if got := songs("id", "healing", "count", "3"); strings.Join(got, ",") != "快歌,慢歌,太慢" {
		t.Fatalf("healing top: %v", got)
	}
	// 歌太少的（跑步 5 首）不列出
	ms := fmt.Sprint(f.call("getMixes"))
	if !strings.Contains(ms, "治愈") || strings.Contains(ms, "跑步") || !strings.Contains(ms, "coverArt:tr-1") {
		t.Fatalf("mixes: %v", ms)
	}
	src := fmt.Sprint(f.call("getMixSources", "id", "healing"))
	if strings.Index(src, "温柔") > strings.Index(src, "治愈系") {
		t.Fatalf("sources: %v", src)
	}
	if r := f.call("getOpenSubsonicExtensions"); !strings.Contains(fmt.Sprint(r), "mixes") {
		t.Fatal("mixes extension missing")
	}
}
