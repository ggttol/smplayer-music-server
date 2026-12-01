package jobs

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"smplayer/internal/art"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

type countingTransport struct {
	hits atomic.Int64
}

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.hits.Add(1)
	return nil, errors.New("unexpected outbound HTTP request: " + req.URL.String())
}

// ADD-2: when online_metadata is disabled (Finder == nil, Online == nil),
// NO job may emit any outbound HTTP request to third-party services, while
// local .lrc sidecar lyrics and local artwork still work.
func TestOnlineMetadataDisabledMakesZeroThirdPartyRequests(t *testing.T) {
	ct := &countingTransport{}
	orig := http.DefaultTransport
	http.DefaultTransport = ct
	defer func() { http.DefaultTransport = orig }()

	dir := t.TempDir()
	musicDir := filepath.Join(dir, "music")
	if err := os.MkdirAll(filepath.Join(musicDir, "示例艺人", "示例专辑"), 0o755); err != nil {
		t.Fatal(err)
	}
	lrcPath := filepath.Join(musicDir, "示例艺人", "示例专辑", "01 歌名.lrc")
	if err := os.WriteFile(lrcPath, []byte("[00:01.00]本地歌词第一句\n[00:05.00]本地歌词第二句\n[00:10.00]本地歌词第三句\n[00:15.00]本地歌词第四句\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dummy := range []string{"01 歌名.mp3", "02 无歌词.mp3", "mv.mp4"} {
		if err := os.WriteFile(filepath.Join(musicDir, "示例艺人", "示例专辑", dummy), []byte("not-a-media-file"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}
	artwork := art.New(src, filepath.Join(dir, "art"))

	// Seed artist, album, audio + lrc + video + second track with no local lyrics
	db := st.DB
	db.Exec(`INSERT INTO artists(id, name, region, netease_id, n_tracks, present) VALUES(1, '示例艺人', '华语', 12345, 2, 1)`)
	db.Exec(`INSERT INTO albums(id, folder_cid, artist_id, title, kind, added_at, present) VALUES(1, 'la:1', 1, '示例专辑', 'album', '2026-01-01T00:00:00Z', 1)`)
	db.Exec(`INSERT INTO files(fid, path, name, ext, kind, parent_cid, artist_id, album_id, duration_ms, present) VALUES
		('1001', '0/示例艺人/示例专辑/01 歌名.mp3', '01 歌名.mp3', 'mp3', 'audio', 'ld:1', 1, 1, 60000, 1),
		('1002', '0/示例艺人/示例专辑/01 歌名.lrc', '01 歌名.lrc', 'lrc', 'sidecar', 'ld:1', 1, 1, 0, 1),
		('1003', '0/示例艺人/示例专辑/02 无歌词.mp3', '02 无歌词.mp3', 'mp3', 'audio', 'ld:1', 1, 1, 60000, 1),
		('1004', '0/示例艺人/示例专辑/mv.mp4', 'mv.mp4', 'mp4', 'video', 'ld:1', 1, 1, 0, 1)`)
	db.Exec(`INSERT INTO tracks(id, key, fid, title, artist, artist_id, album_id, duration_ms, present, added_at) VALUES
		(1, 'f:1001', '1001', '歌名', '示例艺人', 1, 1, 60000, 1, '2026-01-01T00:00:00Z'),
		(2, 'f:1003', '1003', '无歌词', '示例艺人', 1, 1, 60000, 1, '2026-01-01T00:00:00Z')`)

	ctx := context.Background()

	// Online-only jobs with Finder == nil must report 0 pending and do nothing
	for _, j := range []Job{
		&ArtistImageJob{S: st, Art: artwork, Finder: nil},
		&HitsJob{S: st, Finder: nil},
		&MixJob{S: st, Finder: nil},
	} {
		if p := j.Pending(ctx); p != 0 {
			t.Errorf("%s Pending with Finder=nil = %d, want 0", j.Name(), p)
		}
		if more, err := j.Step(ctx, &Status{}); more || err != nil {
			t.Errorf("%s Step with Finder=nil = (%v, %v), want (false, nil)", j.Name(), more, err)
		}
	}

	// AlbumCoverJob & VideoCoverJob with Finder == nil must still run locally without HTTP
	acj := &AlbumCoverJob{S: st, Art: artwork, Finder: nil, Src: src, FFmpeg: "ffmpeg"}
	if _, err := acj.Step(ctx, &Status{}); err != nil {
		t.Fatalf("AlbumCoverJob offline: %v", err)
	}
	vcj := &VideoCoverJob{S: st, Art: artwork, Finder: nil, Src: src, FFmpeg: "ffmpeg"}
	if _, err := vcj.Step(ctx, &Status{}); err != nil {
		t.Fatalf("VideoCoverJob offline: %v", err)
	}

	// LyricsJob with Online == nil must read local .lrc and skip online for missing lyrics
	lj := &LyricsJob{S: st, Src: src, Online: nil}
	if _, err := lj.Step(ctx, &Status{}); err != nil {
		t.Fatalf("LyricsJob offline: %v", err)
	}
	var src1, src2 string
	db.QueryRow(`SELECT source FROM lyrics_cache WHERE track_id=1`).Scan(&src1)
	db.QueryRow(`SELECT source FROM lyrics_cache WHERE track_id=2`).Scan(&src2)
	if src1 != "file" {
		t.Fatalf("track 1 lyrics source = %q, want file", src1)
	}
	if src2 != "none" {
		t.Fatalf("track 2 lyrics source = %q, want none", src2)
	}

	if hits := ct.hits.Load(); hits != 0 {
		t.Fatalf("expected 0 outbound HTTP requests when online_metadata=false, got %d", hits)
	}
}
