package localscan

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func genTone(t *testing.T, outPath string, durSec string, meta map[string]string, extraArgs ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=" + durSec}
	for k, v := range meta {
		args = append(args, "-metadata", k+"="+v)
	}
	args = append(args, extraArgs...)
	args = append(args, outPath)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %s: %v: %s", outPath, err, out)
	}
}

func writeJPEG(t *testing.T, p string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
}

func TestLocalScanStableIDsMoveDeleteAndMountLoss(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}

	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	outsideDir := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Tagged album with cover.jpg and .lrc sidecar
	alb1 := filepath.Join(musicDir, "样例歌手甲", "示例专辑")
	genTone(t, filepath.Join(alb1, "01 晨风.flac"), "1.5", map[string]string{
		"title": "晨风", "artist": "样例歌手甲", "album_artist": "样例歌手甲",
		"album": "示例专辑", "date": "2024", "track": "1", "disc": "1",
	})
	genTone(t, filepath.Join(alb1, "02 21 Guns.mp3"), "1.2", map[string]string{
		"title": "21 Guns", "artist": "样例歌手甲", "album_artist": "样例歌手甲",
		"album": "示例专辑", "date": "2024", "track": "2", "disc": "1",
	})
	writeJPEG(t, filepath.Join(alb1, "cover.jpg"))
	if err := os.WriteFile(filepath.Join(alb1, "01 晨风.lrc"), []byte("[00:00.10]第一行示例歌词\n[00:01.00]第二行示例歌词\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Untagged folder inferred from "艺人/专辑/01 歌名"
	alb2 := filepath.Join(musicDir, "样例歌手乙", "无标签专辑")
	genTone(t, filepath.Join(alb2, "01 漫步.wav"), "1.0", nil)

	// 3. Compilation (Various Artists)
	compDir := filepath.Join(musicDir, "Various Artists", "示例合辑")
	genTone(t, filepath.Join(compDir, "01 曲目一.m4a"), "1.0", map[string]string{
		"title": "曲目一", "artist": "样例歌手丙", "album_artist": "Various Artists", "album": "示例合辑", "track": "1",
	})
	genTone(t, filepath.Join(compDir, "02 曲目二.ogg"), "1.0", map[string]string{
		"title": "曲目二", "artist": "样例歌手丁", "album_artist": "Various Artists", "album": "示例合辑", "track": "2",
	})

	// 4. Whole-disc FLAC + CUE sheet (2 tracks)
	cueDir := filepath.Join(musicDir, "样例歌手甲", "整轨专辑")
	genTone(t, filepath.Join(cueDir, "disc.flac"), "4.0", nil)
	cueBody := `PERFORMER "样例歌手甲"
TITLE "整轨专辑"
FILE "disc.flac" WAVE
  TRACK 01 AUDIO
    TITLE "序曲"
    PERFORMER "样例歌手甲"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "尾声"
    PERFORMER "样例歌手甲"
    INDEX 01 00:02:00
`
	if err := os.WriteFile(filepath.Join(cueDir, "disc.cue"), []byte(cueBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// 5. Corrupt audio file (must not abort scan)
	if err := os.WriteFile(filepath.Join(alb1, "99 broken.mp3"), []byte("not real audio data"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 6. Symlink escaping outside musicDir (must be ignored!)
	outsideAudio := filepath.Join(outsideDir, "secret.mp3")
	genTone(t, outsideAudio, "1.0", map[string]string{"title": "Secret", "artist": "Leak"})
	if err := os.Symlink(outsideAudio, filepath.Join(alb1, "leak.mp3")); err != nil {
		t.Fatal(err)
	}

	// 7. Empty subdirectory (must not cause error)
	if err := os.MkdirAll(filepath.Join(musicDir, "empty-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(tmp, "smplayer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	opts := Options{Dirs: []string{musicDir}, FFprobe: "ffprobe", Workers: 2, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	// --- First Scan ---
	stats1, err := Scan(ctx, st, opts)
	if err != nil {
		t.Fatalf("first scan: %v", err)
	}
	if stats1.Errors < 1 {
		t.Fatalf("expected corrupt file probe error to be counted, got errors=%d", stats1.Errors)
	}

	// Verify symlink escape was ignored
	var leaked int
	st.DB.QueryRow(`SELECT count(*) FROM files WHERE name='leak.mp3'`).Scan(&leaked)
	if leaked != 0 {
		t.Fatal("symlink escaping music_dir was scanned into library")
	}

	// Verify title "21 Guns" preserved without stripping leading "21"
	var gunsID int64
	if err := st.DB.QueryRow(`SELECT id FROM tracks WHERE title='21 Guns' AND present=1`).Scan(&gunsID); err != nil {
		t.Fatalf("track '21 Guns' missing: %v", err)
	}

	// Verify untagged fallback inference ("样例歌手乙" / "无标签专辑" / "漫步")
	var walkID int64
	var walkArtist string
	if err := st.DB.QueryRow(`SELECT t.id, t.artist FROM tracks t JOIN albums a ON a.id=t.album_id WHERE t.title='漫步' AND a.title='无标签专辑' AND t.present=1`).Scan(&walkID, &walkArtist); err != nil || walkArtist != "样例歌手乙" {
		t.Fatalf("untagged inference failed: id=%d artist=%q err=%v", walkID, walkArtist, err)
	}

	// Verify compilation album has kind='compilation' and NULL artist_id, while tracks keep their own artists
	var compKind string
	var compArtistID any
	if err := st.DB.QueryRow(`SELECT kind, artist_id FROM albums WHERE title='示例合辑' AND present=1`).Scan(&compKind, &compArtistID); err != nil {
		t.Fatalf("compilation album missing: %v", err)
	}
	if compKind != "compilation" || compArtistID != nil {
		t.Fatalf("compilation album: kind=%q artist_id=%v, want compilation / nil", compKind, compArtistID)
	}

	// Verify CUE tracks were split
	var cueTracks int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE cue_index IS NOT NULL AND present=1`).Scan(&cueTracks)
	if cueTracks != 2 {
		t.Fatalf("cue tracks = %d, want 2", cueTracks)
	}

	// Verify cover_fid picked for 示例专辑
	var coverFID string
	st.DB.QueryRow(`SELECT COALESCE(cover_fid,'') FROM albums WHERE title='示例专辑'`).Scan(&coverFID)
	if coverFID == "" {
		t.Fatal("expected cover_fid for 示例专辑")
	}

	// Snapshot all IDs before rescan
	trackIDs := map[string]int64{}
	rows, _ := st.DB.Query(`SELECT key, id FROM tracks WHERE present=1`)
	for rows.Next() {
		var k string
		var id int64
		rows.Scan(&k, &id)
		trackIDs[k] = id
	}
	rows.Close()

	// --- Second Scan (Incremental, unchanged): IDs must stay identical and files skipped ---
	stats2, err := Scan(ctx, st, opts)
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if stats2.Probed != 0 {
		t.Fatalf("incremental scan re-probed %d files, want 0", stats2.Probed)
	}
	if stats2.Skipped == 0 {
		t.Fatal("incremental scan skipped 0 files")
	}
	rows, _ = st.DB.Query(`SELECT key, id FROM tracks WHERE present=1`)
	for rows.Next() {
		var k string
		var id int64
		rows.Scan(&k, &id)
		if trackIDs[k] != id {
			t.Fatalf("track %s changed id: %d -> %d", k, trackIDs[k], id)
		}
	}
	rows.Close()

	// --- Move/Rename a file: ID must be preserved via size+fingerprint ---
	oldPath := filepath.Join(alb1, "02 21 Guns.mp3")
	newPath := filepath.Join(alb1, "02 21 Guns (Renamed).mp3")
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	stats3, err := Scan(ctx, st, opts)
	if err != nil {
		t.Fatalf("move scan: %v", err)
	}
	if stats3.Moved < 1 {
		t.Fatalf("expected moved >= 1, got %d", stats3.Moved)
	}
	var gunsIDAfterMove int64
	if err := st.DB.QueryRow(`SELECT id FROM tracks WHERE title='21 Guns' AND present=1`).Scan(&gunsIDAfterMove); err != nil {
		t.Fatalf("moved track missing: %v", err)
	}
	if gunsIDAfterMove != gunsID {
		t.Fatalf("moved track id changed: %d -> %d", gunsID, gunsIDAfterMove)
	}

	// --- Delete one file: marked present=0 ---
	if err := os.Remove(filepath.Join(alb2, "01 漫步.wav")); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("delete scan: %v", err)
	}
	var walkPresent int
	st.DB.QueryRow(`SELECT present FROM tracks WHERE id=?`, walkID).Scan(&walkPresent)
	if walkPresent != 0 {
		t.Fatalf("deleted track still present=%d", walkPresent)
	}

	var beforeLoss int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&beforeLoss)
	if beforeLoss == 0 {
		t.Fatal("expected remaining tracks > 0")
	}

	// --- Mount-point loss Case 1: musicDir becomes empty (unmounted bind mount) ---
	emptyDir := filepath.Join(tmp, "empty-mount")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(musicDir, filepath.Join(tmp, "music-backup")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(emptyDir, musicDir); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(ctx, st, opts); err == nil {
		t.Fatal("expected error when music_dir becomes empty while library has tracks")
	}
	var afterEmpty int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&afterEmpty)
	if afterEmpty != beforeLoss {
		t.Fatalf("empty mount wiped library: had %d tracks, now %d", beforeLoss, afterEmpty)
	}

	// --- Mount-point loss Case 2: musicDir disappears completely ---
	if err := os.RemoveAll(musicDir); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(ctx, st, opts); err == nil {
		t.Fatal("expected error when music_dir does not exist")
	}
	var afterMissing int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&afterMissing)
	if afterMissing != beforeLoss {
		t.Fatalf("missing mount wiped library: had %d tracks, now %d", beforeLoss, afterMissing)
	}
}

func TestSanitizeDisplayNonUTF8(t *testing.T) {
	// Raw GBK bytes for "中文" (0xD6 0xD0 0xCE 0xC4) and invalid trailing byte
	gbk := string([]byte{0xD6, 0xD0, 0xCE, 0xC4})
	got := SanitizeDisplay(gbk)
	if got != "中文" {
		t.Fatalf("GBK decode: got %q, want 中文", got)
	}
	// Pure invalid bytes should never panic and should return valid UTF-8
	bad := string([]byte{0xff, 0xfe, 0x80})
	if out := SanitizeDisplay(bad); out == "" {
		t.Fatal("SanitizeDisplay returned empty on invalid bytes")
	}
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}
}

func silentOpts(dirs ...string) Options {
	return Options{Dirs: dirs, FFprobe: "ffprobe", Workers: 2, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// TestLocalScanSubtreePermissionDenied verifies that an unreadable subdir (chmod 000)
// keeps all existing tracks present with unchanged IDs and excludes them from move matching.
func TestLocalScanSubtreePermissionDenied(t *testing.T) {
	requireFFmpeg(t)
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses chmod 000")
	}
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	lockedDir := filepath.Join(musicDir, "歌手甲", "受限专辑")
	openDir := filepath.Join(musicDir, "歌手乙", "正常专辑")
	genTone(t, filepath.Join(lockedDir, "01 锁定.flac"), "1.0", map[string]string{
		"title": "锁定", "artist": "歌手甲", "album_artist": "歌手甲", "album": "受限专辑", "track": "1",
	})
	genTone(t, filepath.Join(openDir, "01 正常.flac"), "1.0", map[string]string{
		"title": "正常", "artist": "歌手乙", "album_artist": "歌手乙", "album": "正常专辑", "track": "1",
	})
	// Save a byte-identical copy before locking to verify move-matching won't steal locked fid!
	lockedBytes, err := os.ReadFile(filepath.Join(lockedDir, "01 锁定.flac"))
	if err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("initial scan: %v", err)
	}

	var lockedID int64
	var lockedFID string
	if err := st.DB.QueryRow(`SELECT id, fid FROM tracks WHERE title='锁定' AND present=1`).Scan(&lockedID, &lockedFID); err != nil {
		t.Fatalf("locked track missing: %v", err)
	}

	// Lock the subdir and drop an identical copy elsewhere
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(lockedDir, 0o755)
	copyDir := filepath.Join(musicDir, "歌手丙", "副本专辑")
	if err := os.MkdirAll(copyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copyDir, "01 副本.flac"), lockedBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	stats, err := Scan(ctx, st, opts)
	if err != nil {
		t.Fatalf("scan with chmod 000 subdir: %v", err)
	}
	if stats.Preserved < 1 || stats.Errors < 1 {
		t.Fatalf("expected preserved>=1 and errors>=1, got preserved=%d errors=%d", stats.Preserved, stats.Errors)
	}

	// Locked track MUST stay present=1 with identical ID and FID, and copy gets a NEW fid.
	var afterPresent int
	var afterFID string
	if err := st.DB.QueryRow(`SELECT present, fid FROM tracks WHERE id=?`, lockedID).Scan(&afterPresent, &afterFID); err != nil {
		t.Fatal(err)
	}
	if afterPresent != 1 || afterFID != lockedFID {
		t.Fatalf("locked track altered: present=%d fid=%q (want 1, %q)", afterPresent, afterFID, lockedFID)
	}
	var copyFID string
	if err := st.DB.QueryRow(`SELECT fid FROM files WHERE path LIKE '%副本.flac' AND present=1`).Scan(&copyFID); err != nil {
		t.Fatalf("copy file missing: %v", err)
	}
	if copyFID == lockedFID {
		t.Fatalf("move-matching stole fid %q from protected chmod 000 subtree!", lockedFID)
	}
}

// TestLocalScanEmptyRootWithJunkFiles verifies that a root containing only
// non-audio junk (.DS_Store, lost+found, @eaDir, readme.txt) triggers mount-loss guard.
func TestLocalScanEmptyRootWithJunkFiles(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	alb := filepath.Join(musicDir, "歌手", "专辑")
	genTone(t, filepath.Join(alb, "01 曲目.flac"), "1.0", map[string]string{
		"title": "曲目", "artist": "歌手", "album_artist": "歌手", "album": "专辑", "track": "1",
	})
	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatal(err)
	}

	// Remove all audio and leave junk files/dirs behind
	if err := os.RemoveAll(alb); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(musicDir, "歌手"))
	os.WriteFile(filepath.Join(musicDir, ".DS_Store"), []byte("junk"), 0o644)
	os.WriteFile(filepath.Join(musicDir, "readme.txt"), []byte("not audio"), 0o644)
	os.MkdirAll(filepath.Join(musicDir, "lost+found"), 0o755)
	os.MkdirAll(filepath.Join(musicDir, "@eaDir"), 0o755)

	if _, err := Scan(ctx, st, opts); err == nil {
		t.Fatal("expected error when root has 0 audio files (only junk) while library has tracks")
	}
	var present int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&present)
	if present != 1 {
		t.Fatalf("empty root with junk wiped tracks: present=%d, want 1", present)
	}
}

// TestLocalScanNestedEmptyDir verifies that an unmounted nested mount point
// (e.g. /music/diskA becoming empty) preserves diskA's tracks while diskB scans normally.
func TestLocalScanNestedEmptyDir(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	diskA := filepath.Join(musicDir, "diskA")
	diskB := filepath.Join(musicDir, "diskB")
	genTone(t, filepath.Join(diskA, "歌手A", "专辑A", "01 歌A1.flac"), "1.0", map[string]string{
		"title": "歌A1", "artist": "歌手A", "album_artist": "歌手A", "album": "专辑A", "track": "1",
	})
	genTone(t, filepath.Join(diskA, "歌手A", "专辑A", "02 歌A2.flac"), "1.0", map[string]string{
		"title": "歌A2", "artist": "歌手A", "album_artist": "歌手A", "album": "专辑A", "track": "2",
	})
	genTone(t, filepath.Join(diskB, "歌手B", "专辑B", "01 歌B1.flac"), "1.0", map[string]string{
		"title": "歌B1", "artist": "歌手B", "album_artist": "歌手B", "album": "专辑B", "track": "1",
	})

	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatal(err)
	}

	// Simulate /music/diskA unmount: empty its contents, leave diskA directory + .DS_Store
	if err := os.RemoveAll(filepath.Join(diskA, "歌手A")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(diskA, ".DS_Store"), []byte("junk"), 0o644)
	// Add a new track under diskB to verify diskB still scans cleanly
	genTone(t, filepath.Join(diskB, "歌手B", "专辑B", "02 歌B2.flac"), "1.0", map[string]string{
		"title": "歌B2", "artist": "歌手B", "album_artist": "歌手B", "album": "专辑B", "track": "2",
	})

	stats, err := Scan(ctx, st, opts)
	if err != nil {
		t.Fatalf("nested empty dir scan failed: %v", err)
	}
	if stats.Preserved < 2 || len(stats.Warnings) == 0 {
		t.Fatalf("expected preserved>=2 and warning for emptied diskA, got preserved=%d warnings=%v", stats.Preserved, stats.Warnings)
	}
	var diskACount, diskBCount int
	st.DB.QueryRow(`SELECT count(*) FROM files WHERE path LIKE '0/diskA/%' AND present=1 AND kind='audio'`).Scan(&diskACount)
	st.DB.QueryRow(`SELECT count(*) FROM files WHERE path LIKE '0/diskB/%' AND present=1 AND kind='audio'`).Scan(&diskBCount)
	if diskACount != 2 {
		t.Fatalf("diskA tracks preserved = %d, want 2", diskACount)
	}
	if diskBCount != 2 {
		t.Fatalf("diskB tracks scanned = %d, want 2", diskBCount)
	}

	// confirmed by the user: the emptied folder may go
	opts.AllowRemovals = true
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatal(err)
	}
	st.DB.QueryRow(`SELECT count(*) FROM files WHERE path LIKE '0/diskA/%' AND present=1 AND kind='audio'`).Scan(&diskACount)
	if diskACount != 0 {
		t.Fatalf("diskA tracks after AllowRemovals = %d, want 0", diskACount)
	}
}

// TestLocalScanMassRemovalGuardAndAllowRemovals verifies that removing >50% and >20
// existing audio files in a root is refused by default and succeeds with AllowRemovals.
func TestLocalScanMassRemovalGuardAndAllowRemovals(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	// Generate one base FLAC and clone it into 25 album folders (fast, deterministic).
	seed := filepath.Join(tmp, "seed.flac")
	genTone(t, seed, "0.4", map[string]string{"artist": "歌手批量", "album_artist": "歌手批量"})
	seedBytes, err := os.ReadFile(seed)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 25; i++ {
		dir := filepath.Join(musicDir, fmt.Sprintf("歌手%02d", i), fmt.Sprintf("专辑%02d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d 歌曲.flac", i)), seedBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("initial scan: %v", err)
	}

	// Delete 21 of 25 folders (>50% and >20)
	for i := 1; i <= 21; i++ {
		if err := os.RemoveAll(filepath.Join(musicDir, fmt.Sprintf("歌手%02d", i))); err != nil {
			t.Fatal(err)
		}
	}

	// Default scan must refuse with *MassRemovalError and keep all 25 tracks present=1
	_, err = Scan(ctx, st, opts)
	var mre *MassRemovalError
	if !errors.As(err, &mre) {
		t.Fatalf("expected *MassRemovalError, got %v", err)
	}
	var beforeConfirm int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&beforeConfirm)
	if beforeConfirm != 25 {
		t.Fatalf("mass-removal guard did not preserve tracks: present=%d, want 25", beforeConfirm)
	}

	// Re-run with AllowRemovals=true -> deletes the 21 removed tracks cleanly
	opts.AllowRemovals = true
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("scan with AllowRemovals failed: %v", err)
	}
	var afterConfirm int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE present=1`).Scan(&afterConfirm)
	if afterConfirm != 4 {
		t.Fatalf("after AllowRemovals: present=%d, want 4", afterConfirm)
	}
}

// TestLocalScanNormalDeleteSingleAlbum verifies that deleting one album folder
// (even an artist's only album) marks it deleted cleanly without triggering guards.
func TestLocalScanNormalDeleteSingleAlbum(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	alb1 := filepath.Join(musicDir, "歌手甲", "保留专辑")
	alb2 := filepath.Join(musicDir, "歌手乙", "要删的专辑")
	for i := 1; i <= 3; i++ {
		genTone(t, filepath.Join(alb1, fmt.Sprintf("%02d 保留%d.flac", i, i)), "0.5", map[string]string{
			"title": fmt.Sprintf("保留%d", i), "artist": "歌手甲", "album_artist": "歌手甲", "album": "保留专辑", "track": fmt.Sprintf("%d", i),
		})
		genTone(t, filepath.Join(alb2, fmt.Sprintf("%02d 删除%d.flac", i, i)), "0.5", map[string]string{
			"title": fmt.Sprintf("删除%d", i), "artist": "歌手乙", "album_artist": "歌手乙", "album": "要删的专辑", "track": fmt.Sprintf("%d", i),
		})
	}

	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatal(err)
	}

	// Delete the entire album folder (leaving empty 歌手乙 directory behind)
	if err := os.RemoveAll(alb2); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("normal delete album scan failed: %v", err)
	}
	var kept, deleted int
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE title LIKE '保留%' AND present=1`).Scan(&kept)
	st.DB.QueryRow(`SELECT count(*) FROM tracks WHERE title LIKE '删除%' AND present=1`).Scan(&deleted)
	if kept != 3 || deleted != 0 {
		t.Fatalf("after deleting single album: kept=%d (want 3), deleted_still_present=%d (want 0)", kept, deleted)
	}
}

// TestLocalScanCompilationsDistinctByDirAndMovePreserved verifies that two same-titled
// compilations in different directories stay separate albums, CD1/CD2 under the same
// compilation stay merged, and moving a compilation folder preserves its album ID.
func TestLocalScanCompilationsDistinctByDirAndMovePreserved(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")

	// Compilation A with CD1 + CD2 subdirs
	compA := filepath.Join(musicDir, "CompA", "精选集")
	genTone(t, filepath.Join(compA, "CD1", "01 曲A1.flac"), "0.6", map[string]string{
		"title": "曲A1", "artist": "歌手一", "album_artist": "Various Artists", "album": "精选集", "disc": "1", "track": "1",
	})
	genTone(t, filepath.Join(compA, "CD2", "01 曲A2.flac"), "0.6", map[string]string{
		"title": "曲A2", "artist": "歌手二", "album_artist": "Various Artists", "album": "精选集", "disc": "2", "track": "1",
	})

	// Compilation B in a different folder with the EXACT SAME title "精选集"
	compB := filepath.Join(musicDir, "CompB", "精选集")
	genTone(t, filepath.Join(compB, "01 曲B1.flac"), "0.7", map[string]string{
		"title": "曲B1", "artist": "歌手三", "album_artist": "Various Artists", "album": "精选集", "track": "1",
	})
	genTone(t, filepath.Join(compB, "02 曲B2.flac"), "0.8", map[string]string{
		"title": "曲B2", "artist": "歌手四", "album_artist": "Various Artists", "album": "精选集", "track": "2",
	})

	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	if _, err := Scan(ctx, st, opts); err != nil {
		t.Fatalf("first scan: %v", err)
	}

	var albCount int
	st.DB.QueryRow(`SELECT count(*) FROM albums WHERE title='精选集' AND present=1`).Scan(&albCount)
	if albCount != 2 {
		t.Fatalf("same-titled compilations in different folders merged! album count = %d, want 2", albCount)
	}

	var idA1, idA2, idB1 int64
	st.DB.QueryRow(`SELECT album_id FROM tracks WHERE title='曲A1' AND present=1`).Scan(&idA1)
	st.DB.QueryRow(`SELECT album_id FROM tracks WHERE title='曲A2' AND present=1`).Scan(&idA2)
	st.DB.QueryRow(`SELECT album_id FROM tracks WHERE title='曲B1' AND present=1`).Scan(&idB1)
	if idA1 == 0 || idA1 != idA2 {
		t.Fatalf("CD1/CD2 of compilation A were not merged: idA1=%d idA2=%d", idA1, idA2)
	}
	if idB1 == 0 || idB1 == idA1 {
		t.Fatalf("compilation B collided with compilation A: idA1=%d idB1=%d", idA1, idB1)
	}

	// Move compilation B to a completely new folder path and rescan TWICE -> album ID must stay idB1!
	movedB := filepath.Join(musicDir, "Archive", "精选集_移动后")
	if err := os.MkdirAll(filepath.Dir(movedB), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(compB, movedB); err != nil {
		t.Fatal(err)
	}
	for round := 1; round <= 2; round++ {
		if _, err := Scan(ctx, st, opts); err != nil {
			t.Fatalf("post-move scan %d: %v", round, err)
		}
		var gotB int64
		st.DB.QueryRow(`SELECT album_id FROM tracks WHERE title='曲B1' AND present=1`).Scan(&gotB)
		if gotB != idB1 {
			t.Fatalf("post-move scan %d changed compilation B album_id: %d -> %d", round, idB1, gotB)
		}
	}
}

// TestLocalScanNewLRCForgetsCachedLyrics: an .lrc added or edited later must be read again.
func TestLocalScanNewLRCForgetsCachedLyrics(t *testing.T) {
	requireFFmpeg(t)
	tmp := t.TempDir()
	musicDir := filepath.Join(tmp, "music")
	genTone(t, filepath.Join(musicDir, "歌手", "专辑", "01 歌.flac"), "1.0", map[string]string{"title": "歌", "artist": "歌手", "album": "专辑"})
	st, err := store.Open(filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	opts := silentOpts(musicDir)
	scan := func() {
		t.Helper()
		if _, err := Scan(ctx, st, opts); err != nil {
			t.Fatal(err)
		}
	}
	cached := func(source string) (n int) {
		st.DB.Exec(`DELETE FROM lyrics_cache`)
		if _, err := st.DB.Exec(`INSERT INTO lyrics_cache(track_id,source,lrc,fetched_at) SELECT id,?,'','' FROM tracks`, source); err != nil {
			t.Fatal(err)
		}
		scan()
		st.DB.QueryRow(`SELECT count(*) FROM lyrics_cache`).Scan(&n)
		return
	}
	scan()
	if n := cached("none"); n != 1 {
		t.Fatalf("unchanged: %d rows, want 1", n)
	}
	lrc := filepath.Join(musicDir, "歌手", "专辑", "01 歌.lrc")
	os.WriteFile(lrc, []byte("[00:01.00]a"), 0o644)
	if n := cached("none"); n != 0 {
		t.Fatalf("new .lrc: %d rows, want 0", n)
	}
	if n := cached("file"); n != 1 {
		t.Fatalf("unchanged .lrc: %d rows, want 1", n)
	}
	os.WriteFile(lrc, []byte("[00:01.00]edited"), 0o644)
	if n := cached("file"); n != 0 {
		t.Fatalf("edited .lrc: %d rows, want 0", n)
	}
}
