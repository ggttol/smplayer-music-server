package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalPathEscapeAndSymlinks(t *testing.T) {
	base := t.TempDir()
	musicDir := filepath.Join(base, "music")
	outsideDir := filepath.Join(base, "secret")
	if err := os.MkdirAll(filepath.Join(musicDir, "Artist", "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goodFile := filepath.Join(musicDir, "Artist", "Album", "01.flac")
	if err := os.WriteFile(goodFile, []byte("hello flac"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Symlink escaping outside musicDir
	escapeLink := filepath.Join(musicDir, "Artist", "escape.flac")
	if err := os.Symlink(secretFile, escapeLink); err != nil {
		t.Fatal(err)
	}
	// Symlink directory escaping outside musicDir
	escapeDirLink := filepath.Join(musicDir, "outside_dir")
	if err := os.Symlink(outsideDir, escapeDirLink); err != nil {
		t.Fatal(err)
	}
	// Valid symlink staying inside musicDir
	insideLink := filepath.Join(musicDir, "Artist", "alias.flac")
	if err := os.Symlink(goodFile, insideLink); err != nil {
		t.Fatal(err)
	}

	loc, err := NewLocal([]string{musicDir})
	if err != nil {
		t.Fatal(err)
	}

	// Valid file works
	got, err := loc.Resolve("0/Artist/Album/01.flac")
	if err != nil {
		t.Fatalf("valid file refused: %v", err)
	}
	data, err := loc.Read(context.Background(), "0/Artist/Album/01.flac", 1024, true)
	if err != nil || string(data) != "hello flac" {
		t.Fatalf("Read valid file: %v %q", err, data)
	}
	if got == "" {
		t.Fatal("empty resolved path")
	}

	// Valid inside symlink works
	if _, err := loc.Resolve("0/Artist/alias.flac"); err != nil {
		t.Fatalf("valid internal symlink refused: %v", err)
	}

	// Every path escape attempt must be rejected
	badPaths := []string{
		"",
		"0",
		"0/",
		"1/Artist/Album/01.flac",
		"-1/Artist/Album/01.flac",
		"abc/Artist/Album/01.flac",
		"0/../secret/secret.txt",
		"0/Artist/../../secret/secret.txt",
		"0/./Artist/Album/01.flac",
		"0//Artist/Album/01.flac",
		"0/Artist\\Album\\01.flac",
		"0/Artist/Album/01.flac\x00.mp3",
		"/etc/passwd",
		"0/etc/passwd",
		"0/Artist/escape.flac",
		"0/outside_dir/secret.txt",
		"0/Artist/Album", // directory, not regular file
	}
	for _, p := range badPaths {
		if resolved, err := loc.Resolve(p); err == nil {
			t.Errorf("escape path %q unexpectedly resolved to %q", p, resolved)
		}
		if f, err := loc.OpenLocal(p); err == nil {
			f.Close()
			t.Errorf("OpenLocal unexpectedly allowed %q", p)
		}
		if _, err := loc.Read(context.Background(), p, 1024, false); err == nil {
			t.Errorf("Read unexpectedly allowed %q", p)
		}
	}

	// Explicit ErrPathEscape check for traversal & symlink escape
	for _, p := range []string{"0/../secret/secret.txt", "0/Artist/escape.flac", "0/outside_dir/secret.txt"} {
		if _, err := loc.Resolve(p); !errors.Is(err, ErrPathEscape) {
			t.Errorf("Resolve(%q) err = %v, want ErrPathEscape", p, err)
		}
	}

	// Missing file inside valid dir returns os.ErrNotExist
	if _, err := loc.Resolve("0/Artist/Album/missing.flac"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file err = %v, want os.ErrNotExist", err)
	}
}
