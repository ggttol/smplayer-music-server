package auth

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestGenerateSetupCodeFormatAndEntropy(t *testing.T) {
	entropy := float64(setupCodeGroups*setupCodeGroupLen) * math.Log2(float64(len(setupCodeChars)))
	if entropy < 60 {
		t.Fatalf("setup code entropy %.2f bits < 60 bits", entropy)
	}
	seen := make(map[string]bool, 32)
	for i := 0; i < 32; i++ {
		code, err := GenerateSetupCode()
		if err != nil {
			t.Fatal(err)
		}
		if seen[code] {
			t.Fatalf("duplicate setup code generated: %s", code)
		}
		seen[code] = true
		parts := strings.Split(code, "-")
		if len(parts) != setupCodeGroups {
			t.Fatalf("code %q: got %d groups, want %d", code, len(parts), setupCodeGroups)
		}
		for _, p := range parts {
			if len(p) != setupCodeGroupLen {
				t.Fatalf("code %q: group %q length %d, want %d", code, p, len(p), setupCodeGroupLen)
			}
			for _, ch := range p {
				if !strings.ContainsRune(setupCodeChars, ch) {
					t.Fatalf("code %q contains unexpected char %q", code, ch)
				}
				if strings.ContainsRune("0O1IL5S", ch) {
					t.Fatalf("code %q contains ambiguous char %q", code, ch)
				}
			}
		}
	}
}

func TestInitSetupLifecycleAndFilePermissions(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	codePath := filepath.Join(t.TempDir(), "setup-code.txt")

	// Pre-create a world-readable stale file to ensure InitSetup fixes mode to 0600.
	if err := os.WriteFile(codePath, []byte("STALE-CODE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st1, code1, err := InitSetup(ctx, a, codePath)
	if err != nil {
		t.Fatal(err)
	}
	if code1 == "" {
		t.Fatal("expected setup code when 0 users exist")
	}
	fi, err := os.Stat(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("setup-code.txt mode = %04o, want 0600", perm)
	}
	raw, err := os.ReadFile(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(raw)); got != code1 {
		t.Fatalf("setup-code.txt content = %q, want %q", got, code1)
	}
	if err := st1.Verify(code1); err != nil {
		t.Fatalf("verify code1: %v", err)
	}

	// Simulate restart with still 0 users: generates a fresh code and replaces the file.
	st2, code2, err := InitSetup(ctx, a, codePath)
	if err != nil {
		t.Fatal(err)
	}
	if code2 == "" || code2 == code1 {
		t.Fatalf("restart should issue a fresh code, got %q (prev %q)", code2, code1)
	}
	if err := st2.Verify(code1); !errors.Is(err, ErrBadSetupCode) {
		t.Fatalf("old code after restart: got %v, want ErrBadSetupCode", err)
	}
	if err := st2.Verify(code2); err != nil {
		t.Fatalf("new code after restart: %v", err)
	}
	fi, err = os.Stat(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("setup-code.txt mode after restart = %04o, want 0600", perm)
	}
	raw, err = os.ReadFile(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(raw)); got != code2 {
		t.Fatalf("setup-code.txt after restart = %q, want %q", got, code2)
	}

	// Once a user exists, InitSetup must not generate a code and must delete any stale file.
	if _, err := a.CreateUser(ctx, "existing", "StrongPass123", true); err != nil {
		t.Fatal(err)
	}
	st3, code3, err := InitSetup(ctx, a, codePath)
	if err != nil {
		t.Fatal(err)
	}
	if code3 != "" {
		t.Fatalf("expected no setup code when users exist, got %q", code3)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale setup-code.txt was not removed: %v", err)
	}
	if err := st3.Verify(code2); !errors.Is(err, ErrSetupUnavailable) {
		t.Fatalf("verify on inactive state: got %v, want ErrSetupUnavailable", err)
	}
}

func TestSetupVerifyNormalizationAndExhaustion(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	codePath := filepath.Join(t.TempDir(), "setup-code.txt")

	st, code, err := InitSetup(ctx, a, codePath)
	if err != nil {
		t.Fatal(err)
	}
	// Accept grouped, lowercase, stripped-dash, and padded whitespace forms.
	for _, variant := range []string{
		code,
		strings.ToLower(code),
		strings.ReplaceAll(code, "-", ""),
		"  " + strings.ReplaceAll(strings.ToLower(code), "-", " ") + "\n",
	} {
		if err := st.Verify(variant); err != nil {
			t.Fatalf("valid variant %q rejected: %v", variant, err)
		}
	}

	// Construct a near-miss code differing by only 1 character.
	near := []byte(code)
	if near[0] == 'A' {
		near[0] = 'B'
	} else {
		near[0] = 'A'
	}
	// Wrong attempts 1..MaxSetupFailures-1 all yield the exact same ErrBadSetupCode.
	wrongs := []string{"", string(near), "ZZZZ-ZZZZ-ZZZZ-ZZZZ"}
	for i := 0; i < MaxSetupFailures-1; i++ {
		if err := st.Verify(wrongs[i%len(wrongs)]); !errors.Is(err, ErrBadSetupCode) {
			t.Fatalf("attempt %d: got %v, want ErrBadSetupCode", i+1, err)
		}
		if st.Exhausted() {
			t.Fatalf("exhausted prematurely at attempt %d", i+1)
		}
	}
	// The 20th wrong attempt exhausts the process code and deletes the file.
	if err := st.Verify("WRONG"); !errors.Is(err, ErrSetupExhausted) {
		t.Fatalf("attempt %d: got %v, want ErrSetupExhausted", MaxSetupFailures, err)
	}
	if !st.Exhausted() {
		t.Fatal("expected Exhausted() == true")
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup-code.txt should be deleted on exhaustion: %v", err)
	}
	// Even the real code must now fail.
	if err := st.Verify(code); !errors.Is(err, ErrSetupExhausted) {
		t.Fatalf("real code after exhaustion: got %v, want ErrSetupExhausted", err)
	}
}

func TestSetupAdminConcurrentOnlyOneSucceeds(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()

	const workers = 4
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, workers)
	toks := make([]string, workers)
	users := make([]*User, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			name := "admin" + string(rune('a'+idx))
			toks[idx], users[idx], errs[idx] = a.SetupAdmin(ctx, name, "StrongPass123", "test-ua")
		}(i)
	}
	close(start)
	wg.Wait()

	okCount := 0
	alreadyCount := 0
	for i := 0; i < workers; i++ {
		switch {
		case errs[i] == nil:
			okCount++
			if toks[i] == "" || users[i] == nil || !users[i].IsAdmin {
				t.Fatalf("winner %d missing session or admin flag: tok=%q user=%+v", i, toks[i], users[i])
			}
			u, err := a.Session(ctx, toks[i])
			if err != nil || !u.IsAdmin {
				t.Fatalf("winner session invalid: u=%+v err=%v", u, err)
			}
		case errors.Is(errs[i], ErrAlreadySetup):
			alreadyCount++
		default:
			t.Fatalf("worker %d unexpected error: %v", i, errs[i])
		}
	}
	if okCount != 1 || alreadyCount != workers-1 {
		t.Fatalf("got ok=%d already=%d, want ok=1 already=%d", okCount, alreadyCount, workers-1)
	}
	n, err := a.UserCount(ctx)
	if err != nil || n != 1 {
		t.Fatalf("user count = %d (err=%v), want 1", n, err)
	}
}
