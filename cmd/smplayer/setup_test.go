package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"smplayer/internal/auth"
	"smplayer/internal/store"
)

func TestEnvBootstrapSkipsSetupCodeAndCleansStaleFile(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "smplayer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := auth.New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	codePath := filepath.Join(dir, "setup-code.txt")
	if err := os.WriteFile(codePath, []byte("OLD-CODE\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SMPLAYER_ADMIN_USER", "envadmin")
	t.Setenv("SMPLAYER_ADMIN_PASSWORD", "StrongPass123")

	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx := context.Background()
	if err := bootstrapFirstAdmin(ctx, a, log); err != nil {
		t.Fatal(err)
	}
	_, code, err := auth.InitSetup(ctx, a, codePath)
	if err != nil {
		t.Fatal(err)
	}
	if code != "" {
		t.Fatalf("expected no setup code after env bootstrap, got %q", code)
	}
	logSetupCode(log, code, codePath)
	if strings.Contains(buf.String(), "打开网页") {
		t.Fatalf("setup code log should not be emitted when env bootstrap created admin: %s", buf.String())
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale setup-code.txt not removed: %v", err)
	}
}

func TestLogSetupCodeSingleBilingualLine(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logSetupCode(log, "ABCD-EFGH-JKMN-PQRT", "/data/setup-code.txt")
	out := strings.TrimSpace(buf.String())
	if strings.Count(out, "\n") != 0 {
		t.Fatalf("expected single log line, got:\n%s", out)
	}
	for _, want := range []string{"打开网页 → 输入设置码", "First-time admin setup", "ABCD-EFGH-JKMN-PQRT", "/data/setup-code.txt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log line missing %q: %s", want, out)
		}
	}
}
