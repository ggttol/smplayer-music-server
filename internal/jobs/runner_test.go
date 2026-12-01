package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"smplayer/internal/store"
)

type fakeJob struct {
	name  string
	steps atomic.Int32
	more  bool
	err   error
}

func (j *fakeJob) Name() string                { return j.name }
func (j *fakeJob) Title() string               { return j.name }
func (j *fakeJob) Pending(context.Context) int { return 1 }
func (j *fakeJob) Step(context.Context, *Status) (bool, error) {
	j.steps.Add(1)
	return j.more, j.err
}

// 审计 M9：出错的任务要退避，不能毫秒级空转；报告“没有更多”时 Pending 仍大于 0 也不空转；别的任务照常运行
func TestRunnerBacksOff(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	failing := &fakeJob{name: "failing", err: errors.New("boom")}
	stuck := &fakeJob{name: "stuck", more: false}
	healthy := &fakeJob{name: "healthy", more: true}
	r.Add(failing)
	r.Add(stuck)
	r.Add(healthy)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second) // loop starts after 5 s
	defer cancel()
	r.Start(ctx)
	<-ctx.Done()
	if n := failing.steps.Load(); n != 1 {
		t.Errorf("failing job stepped %d times, want 1 (then back off)", n)
	}
	if n := stuck.steps.Load(); n != 1 {
		t.Errorf("job reporting no more stepped %d times, want 1", n)
	}
	if healthy.steps.Load() < 2 {
		t.Errorf("healthy job starved: %d steps", healthy.steps.Load())
	}
}

// 审计 M10：瞬时失败先重试几次，到上限才算失败
func TestRetriesGiveUpAfterLimit(t *testing.T) {
	var r retries
	for i := 1; i < maxTries; i++ {
		if r.fail("x") {
			t.Fatalf("gave up after %d failures", i)
		}
	}
	if !r.fail("x") {
		t.Fatal("never gives up")
	}
	r.fail("y")
	r.ok("y")
	if r.fail("y") {
		t.Fatal("success did not reset the count")
	}
}
