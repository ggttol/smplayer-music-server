package stream

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"smplayer/internal/storage"
)

func TestLocalStreamRangeAndTranscode(t *testing.T) {
	dir := t.TempDir()
	musicDir := filepath.Join(dir, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("0123456789ABCDEF"), 64)
	if err := os.WriteFile(filepath.Join(musicDir, "song.mp3"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	loc, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}
	s := New(loc, "ffmpeg", filepath.Join(dir, "cache"), 1, nil)
	src := Source{Key: "f:1", Path: "0/song.mp3", Ext: "mp3"}

	// Range request
	r := httptest.NewRequest("GET", "/api/stream/1", nil)
	r.Header.Set("Range", "bytes=10-25")
	w := httptest.NewRecorder()
	s.Serve(w, r, src, QOrig)
	if w.Code != http.StatusPartialContent {
		t.Fatalf("range status = %d, want 206", w.Code)
	}
	if !bytes.Equal(w.Body.Bytes(), payload[10:26]) {
		t.Fatalf("range body mismatch: got %q", w.Body.Bytes())
	}

	// Path escape must return 404
	w2 := httptest.NewRecorder()
	s.Serve(w2, httptest.NewRequest("GET", "/api/stream/bad", nil), Source{Key: "bad", Path: "0/../etc/passwd", Ext: "mp3"}, QOrig)
	if w2.Code != http.StatusNotFound {
		t.Fatalf("escape status = %d, want 404", w2.Code)
	}

	// Local WAV transcoding to FLAC (QLossless) if ffmpeg is available
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		wavPath := filepath.Join(musicDir, "tone.wav")
		if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", wavPath).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg tone: %v: %s", err, out)
		}
		wavSrc := Source{Key: "f:wav1", Path: "0/tone.wav", Ext: "wav"}
		req := httptest.NewRequest("GET", "/api/stream/2", nil)
		req.Header.Set("Range", "bytes=0-3")
		rec := httptest.NewRecorder()
		s.Serve(rec, req, wavSrc, QLossless)
		if rec.Code != http.StatusPartialContent || rec.Body.String() != "fLaC" {
			t.Fatalf("transcoded wav->flac: status=%d body=%q", rec.Code, rec.Body.Bytes())
		}
	}
}

// buildSyntheticFlac creates a minimal synthetic FLAC byte stream with
// STREAMINFO + optional PICTURE block + trailing audio bytes.
func buildSyntheticFlac(withPicture bool, audioFill byte, audioLen int) []byte {
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	// STREAMINFO block (type 0, length 34)
	siFlag := byte(0x00)
	if !withPicture {
		siFlag = 0x80 // last metadata block
	}
	buf.Write([]byte{siFlag, 0x00, 0x00, 34})
	buf.Write(make([]byte, 34))
	if withPicture {
		// PICTURE block (type 6, last=1 -> 0x86, length 16) at offset 4+4+34 = 42
		buf.Write([]byte{0x80 | flacPicture, 0x00, 0x00, 16})
		buf.Write(bytes.Repeat([]byte{0xAA}, 16))
	}
	buf.Write(bytes.Repeat([]byte{audioFill}, audioLen))
	return buf.Bytes()
}

func TestLocalFlacInPlaceReplaceDoesNotCorrupt(t *testing.T) {
	dir := t.TempDir()
	musicDir := filepath.Join(dir, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	flacPath := filepath.Join(musicDir, "track.flac")
	// File 1 has a PICTURE block at offset 42 (0x86 -> patched to 0x81).
	flac1 := buildSyntheticFlac(true, 0x55, 128)
	if err := os.WriteFile(flacPath, flac1, 0o644); err != nil {
		t.Fatal(err)
	}
	loc, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}
	s := New(loc, "ffmpeg", filepath.Join(dir, "cache"), 1, nil)
	src := Source{Key: "f:inplace-flac", Path: "0/track.flac", Ext: "flac"}

	// First request populates picOffsets for file 1 and verifies PICTURE byte at 42 is patched to PADDING (0x81).
	r1 := httptest.NewRequest("GET", "/api/stream/1", nil)
	r1.Header.Set("Range", "bytes=40-65")
	w1 := httptest.NewRecorder()
	s.Serve(w1, r1, src, QOrig)
	if w1.Code != http.StatusPartialContent {
		t.Fatalf("first range status=%d, want 206", w1.Code)
	}
	if w1.Body.Bytes()[2] != (0x80 | flacPadding) {
		t.Fatalf("file 1 offset 42 = 0x%02x, want patched PADDING 0x%02x", w1.Body.Bytes()[2], 0x80|flacPadding)
	}

	// Replace the EXACT SAME path (same src.Key!) with file 2 that has NO PICTURE block,
	// so audio bytes start right at offset 42 — including byte 0x86 (which looks like a PICTURE header)
	// AND a different length & mtime!
	flac2 := buildSyntheticFlac(false, 0x86, 200)
	if err := os.WriteFile(flacPath, flac2, 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(flacPath, future, future); err != nil {
		t.Fatal(err)
	}

	// Mid-file Range covering old offset 42 MUST match flac2 byte-for-byte (no stale offset patching!).
	r2 := httptest.NewRequest("GET", "/api/stream/1", nil)
	r2.Header.Set("Range", "bytes=38-90")
	w2 := httptest.NewRecorder()
	s.Serve(w2, r2, src, QOrig)
	if w2.Code != http.StatusPartialContent {
		t.Fatalf("second range status=%d, want 206", w2.Code)
	}
	if !bytes.Equal(w2.Body.Bytes(), flac2[38:91]) {
		t.Fatalf("replaced FLAC Range corrupted! byte@42 got 0x%02x, want 0x%02x", w2.Body.Bytes()[4], flac2[42])
	}

	// Full request also matches flac2 verbatim.
	r3 := httptest.NewRequest("GET", "/api/stream/1", nil)
	w3 := httptest.NewRecorder()
	s.Serve(w3, r3, src, QOrig)
	if w3.Code != http.StatusOK || !bytes.Equal(w3.Body.Bytes(), flac2) {
		t.Fatalf("replaced FLAC full body mismatch (status=%d, len=%d vs %d)", w3.Code, w3.Body.Len(), len(flac2))
	}
}

func TestLocalTranscodeCacheInvalidatedOnInPlaceReplace(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	dir := t.TempDir()
	musicDir := filepath.Join(dir, "music")
	if err := os.MkdirAll(musicDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wavPath := filepath.Join(musicDir, "replace.wav")
	if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", wavPath).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg wav1: %v: %s", err, out)
	}
	loc, err := storage.NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}
	s := New(loc, "ffmpeg", filepath.Join(dir, "cache"), 1, nil)
	src := Source{Key: "f:wav-inplace", Path: "0/replace.wav", Ext: "wav"}

	// First transcode caches WAV #1 -> FLAC
	w1 := httptest.NewRecorder()
	s.Serve(w1, httptest.NewRequest("GET", "/api/stream/wav", nil), src, QLossless)
	if w1.Code != http.StatusOK || w1.Body.Len() == 0 {
		t.Fatalf("first transcode failed: status=%d len=%d", w1.Code, w1.Body.Len())
	}
	body1 := append([]byte(nil), w1.Body.Bytes()...)

	// Replace replace.wav in place with a longer WAV #2 (different size & mtime)
	if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=880:duration=2", wavPath).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg wav2: %v: %s", err, out)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(wavPath, future, future); err != nil {
		t.Fatal(err)
	}

	w2 := httptest.NewRecorder()
	s.Serve(w2, httptest.NewRequest("GET", "/api/stream/wav", nil), src, QLossless)
	if w2.Code != http.StatusOK || w2.Body.Len() == 0 {
		t.Fatalf("second transcode failed: status=%d len=%d", w2.Code, w2.Body.Len())
	}
	if bytes.Equal(body1, w2.Body.Bytes()) {
		t.Fatalf("transcode cache returned stale bytes after local file replacement (len=%d)", w2.Body.Len())
	}
}
