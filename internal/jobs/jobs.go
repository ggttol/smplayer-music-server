// Package jobs runs Music's background work (CUE parsing, header scanning,
// cover warming). Every job touching 115 is paced through cd2.Client.Pace,
// runs one item at a time and can be paused from the admin page.
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"smplayer/internal/store"
)

type Status struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Running  bool   `json:"running"`
	Paused   bool   `json:"paused"`
	Done     int    `json:"done"`
	Failed   int    `json:"failed"`
	Pending  int    `json:"pending"`
	LastErr  string `json:"last_error,omitempty"`
	LastItem string `json:"last_item,omitempty"`
	Updated  string `json:"updated"`
	stepErr  string // the last error a Step returned, cleared once a step succeeds
	fails    []Failure
}

// Failure is one item a job could not do, kept (the last maxFailures, since the
// server started) for the admin page.
type Failure struct {
	At   string `json:"at"`
	Item string `json:"item"`
	Err  string `json:"error"`
}

const maxFailures = 100

// note records a failure; call with progressMu held.
func (s *Status) note(item string, err error) {
	msg := "失败"
	if err != nil {
		msg = err.Error()
	}
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300]) + "…"
	}
	if n := len(s.fails); n > 0 && s.fails[n-1].Item == item && s.fails[n-1].Err == msg {
		s.fails[n-1].At = store.Now() // the same thing failing again: one line
		return
	}
	s.fails = append(s.fails, Failure{At: store.Now(), Item: item, Err: msg})
	if len(s.fails) > maxFailures {
		s.fails = s.fails[len(s.fails)-maxFailures:]
	}
}

// progressMu guards the fields a running Step updates (LastItem, Done, Failed)
// against Statuses copying them for the admin page.
var progressMu sync.Mutex

func (s *Status) setItem(v string) { progressMu.Lock(); s.LastItem = v; progressMu.Unlock() }
func (s *Status) addDone()         { progressMu.Lock(); s.Done++; progressMu.Unlock() }
func (s *Status) addFailed(err error) {
	progressMu.Lock()
	s.Failed++
	s.note(s.LastItem, err)
	progressMu.Unlock()
}

// Job processes one batch per call and returns how many items remain;
// it should return quickly when ctx is cancelled.
type Job interface {
	Name() string
	Title() string
	Pending(ctx context.Context) int
	Step(ctx context.Context, st *Status) (more bool, err error)
}

type Runner struct {
	S   *store.Store
	Log *slog.Logger

	mu     sync.Mutex
	jobs   []Job
	solo   []Job // independent of the shared 115 pace: own loop each
	status map[string]*Status
	wake   map[string]chan struct{}
	stop   map[string]context.CancelFunc // running step of each job
}

func NewRunner(s *store.Store, log *slog.Logger) *Runner {
	return &Runner{S: s, Log: log, status: map[string]*Status{}, wake: map[string]chan struct{}{}, stop: map[string]context.CancelFunc{}}
}

func (r *Runner) Add(j Job) {
	r.mu.Lock()
	r.jobs = append(r.jobs, j)
	r.mu.Unlock()
	r.register(j)
}

// AddSolo adds a job that does not touch 115 and runs in its own loop.
func (r *Runner) AddSolo(j Job) {
	r.mu.Lock()
	r.solo = append(r.solo, j)
	r.mu.Unlock()
	r.register(j)
}

func (r *Runner) register(j Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status[j.Name()] = &Status{Name: j.Name(), Title: j.Title()}
	r.wake[j.Name()] = make(chan struct{}, 1)
}

func (r *Runner) paused(ctx context.Context, name string) bool {
	return r.S.Meta(ctx, "job_paused_"+name) == "1"
}

func (r *Runner) Has(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status[name] != nil
}

// SetPaused pauses or resumes a job (persisted across restarts).
func (r *Runner) SetPaused(ctx context.Context, name string, p bool) error {
	v := "0"
	if p {
		v = "1"
	}
	if err := r.S.SetMeta(ctx, "job_paused_"+name, v); err != nil {
		return err
	}
	if p {
		// stop the batch in flight now, not after its last item
		r.mu.Lock()
		if cancel := r.stop[name]; cancel != nil {
			cancel()
		}
		r.mu.Unlock()
	}
	r.Kick(name)
	return nil
}

// Kick wakes a job early (after an import, or resume).
func (r *Runner) Kick(name string) {
	r.mu.Lock()
	ch := r.wake[name]
	r.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (r *Runner) Statuses(ctx context.Context) []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Status, 0, len(r.jobs)+len(r.solo))
	for _, j := range append(append([]Job{}, r.jobs...), r.solo...) {
		progressMu.Lock()
		s := *r.status[j.Name()]
		progressMu.Unlock()
		s.Paused = r.paused(ctx, j.Name())
		out = append(out, s)
	}
	return out
}

// Failures lists what a job could not do since the server started, newest first.
func (r *Runner) Failures(name string) []Failure {
	r.mu.Lock()
	st := r.status[name]
	r.mu.Unlock()
	out := []Failure{}
	if st == nil {
		return out
	}
	progressMu.Lock()
	for i := len(st.fails) - 1; i >= 0; i-- {
		out = append(out, st.fails[i])
	}
	progressMu.Unlock()
	return out
}

// Start runs the jobs one at a time in priority order (the order they were
// added): all of them share the same 115 pace, so finishing covers before
// CUE splitting before header scanning gets visible results sooner.
func (r *Runner) Start(ctx context.Context) {
	go r.loop(ctx, r.jobs)
	for _, j := range r.solo {
		go r.loop(ctx, []Job{j})
	}
}

// wakeAny fires when any job in list is kicked; its goroutines exit when stop is
// closed, so a later Kick isn't swallowed by a listener nobody reads any more.
func (r *Runner) wakeAny(list []Job, stop <-chan struct{}) <-chan struct{} {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	ws := make([]chan struct{}, 0, len(list))
	for _, j := range list {
		ws = append(ws, r.wake[j.Name()])
	}
	r.mu.Unlock()
	for _, w := range ws {
		go func(w chan struct{}) {
			select {
			case <-w:
				select {
				case ch <- struct{}{}:
				default:
				}
			case <-stop:
			}
		}(w)
	}
	return ch
}

func (r *Runner) loop(ctx context.Context, list []Job) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Second):
	}
	// A job whose step failed, or that said it has nothing more while Pending still
	// counts something, is left alone until skip[name] (failures back off 1, 2, 4 …
	// 32 minutes); the loop meanwhile runs the other jobs instead of spinning.
	skip := map[string]time.Time{}
	fails := map[string]int{}
	for ctx.Err() == nil {
		var active Job
		var soonest time.Time
		now := time.Now()
		for _, j := range list {
			st := r.status[j.Name()]
			pending := j.Pending(ctx)
			r.mu.Lock()
			st.Pending = pending
			st.Running = false
			r.mu.Unlock()
			if pending == 0 || r.paused(ctx, j.Name()) {
				continue
			}
			if until, ok := skip[j.Name()]; ok && now.Before(until) {
				if soonest.IsZero() || until.Before(soonest) {
					soonest = until
				}
				continue
			}
			if active == nil {
				active = j
			}
		}
		if active == nil {
			wait := 10 * time.Minute
			if !soonest.IsZero() {
				wait = min(wait, time.Until(soonest))
			}
			stop := make(chan struct{})
			select {
			case <-ctx.Done():
				close(stop)
				return
			case <-r.wakeAny(list, stop):
				clear(skip) // new work or a job resumed: try everything again
			case <-time.After(wait):
			}
			close(stop)
			continue
		}
		name := active.Name()
		st := r.status[name]
		stepCtx, cancel := context.WithCancel(ctx)
		r.mu.Lock()
		st.Running = true
		r.stop[name] = cancel
		r.mu.Unlock()
		more, err := active.Step(stepCtx, st)
		interrupted := stepCtx.Err() != nil // read before cancel() below makes it always true
		cancel()
		r.mu.Lock()
		delete(r.stop, name)
		st.Updated = store.Now()
		if err != nil && !interrupted {
			st.LastErr = err.Error()
			st.stepErr = st.LastErr
			progressMu.Lock()
			st.note(st.LastItem, err)
			progressMu.Unlock()
		} else if err == nil && st.stepErr != "" && st.LastErr == st.stepErr {
			// a passing failure (the database busy during an import): clear it
			st.LastErr, st.stepErr = "", ""
		}
		r.mu.Unlock()
		if interrupted {
			continue // paused mid-batch, or shutting down
		}
		switch {
		case err != nil:
			fails[name]++
			backoff := time.Minute << min(fails[name]-1, 5)
			skip[name] = time.Now().Add(backoff)
			r.Log.Warn("job step failed", "job", name, "err", err, "retry_in", backoff.String())
		case !more:
			delete(fails, name)
			skip[name] = time.Now().Add(10 * time.Minute)
		default:
			delete(fails, name)
			delete(skip, name)
		}
	}
}
