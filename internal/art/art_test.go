package art

import (
	"context"
	"errors"
	"os"
	"testing"
)

// 审计 M8：瞬时失败不能写成 7 天的“没有封面”，恢复后要能取到
func TestTransientFailureNotCached(t *testing.T) {
	a := &Art{Dir: t.TempDir(), pending: map[string]*call{}, tokens: make(chan struct{}, 1)}
	a.tokens <- struct{}{}
	fail := func(context.Context) ([]byte, error) { return nil, errors.New("CD2 not ready") }
	if _, err := a.Get(context.Background(), "ab12", 300, "", fail, false); err == nil || errors.Is(err, ErrNoArt) {
		t.Fatalf("want transient error, got %v", err)
	}
	if _, err := os.Stat(a.missPath("ab12")); err == nil {
		t.Fatal("transient failure written as .miss")
	}
	a.tokens <- struct{}{}
	none := func(context.Context) ([]byte, error) { return nil, ErrNoArt }
	if _, err := a.Get(context.Background(), "cd34", 300, "", none, false); !errors.Is(err, ErrNoArt) {
		t.Fatalf("want ErrNoArt, got %v", err)
	}
	if b, err := os.ReadFile(a.missPath("cd34")); err != nil || string(b) != "no artwork" {
		t.Fatalf("definite miss not remembered: %v %q", err, b)
	}
}
