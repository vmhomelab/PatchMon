package services

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

type fakeHost struct {
	mu      sync.Mutex
	states  map[string]State
	queries int
	onQuery func(n int, states map[string]State)
	reports [][]models.DownService
	offline bool
	boot    time.Time
	path    string
}

func newFakeHost(t *testing.T, names ...string) *fakeHost {
	h := &fakeHost{states: map[string]State{}, boot: time.Now().Add(-time.Hour), path: filepath.Join(t.TempDir(), "services.json")}
	for _, n := range names {
		h.states[n] = stateUp
	}
	return h
}

func (h *fakeHost) Running(context.Context) ([]Service, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Service
	for name, state := range h.states {
		if state == stateUp {
			out = append(out, Service{Name: name, KeepsRunning: !strings.HasPrefix(name, "job"), StartsAtBoot: !strings.HasPrefix(name, "manual")})
		}
	}
	return out, nil
}

func (h *fakeHost) States(_ context.Context, names []string) (map[string]State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queries++
	if h.onQuery != nil {
		h.onQuery(h.queries, h.states)
	}
	out := map[string]State{}
	for _, n := range names {
		out[n] = h.states[n]
	}
	return out, nil
}

func (h *fakeHost) set(name string, state State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.states[name] = state
}

func (h *fakeHost) report(_ context.Context, r models.ServiceReport) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.offline {
		return errors.New("offline")
	}
	h.reports = append(h.reports, r.Down)
	return nil
}

// last returns the services of the latest report as "name state trigger".
func (h *fakeHost) last() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.reports) == 0 {
		return []string{"no report"}
	}
	out := []string{}
	for _, d := range h.reports[len(h.reports)-1] {
		out = append(out, d.Name+" "+d.State+" "+d.Trigger)
	}
	slices.Sort(out)
	return out
}

func (h *fakeHost) watcher() *Watcher {
	log := logrus.New()
	log.SetOutput(io.Discard)
	timing := Timing{Interval: time.Millisecond, AfterPatch: 40 * time.Millisecond, AfterRestart: 40 * time.Millisecond, Recheck: 2 * time.Millisecond, BootTolerance: time.Minute}
	return NewWatcher(h, h.path, timing, func() time.Time { return h.boot }, h.report, log)
}

func (h *fakeHost) expect(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(h.last(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("last report = %v, want %v", h.last(), want)
		}
		time.Sleep(time.Millisecond)
	}
}

func finish(c *PatchCheck) string {
	var out strings.Builder
	c.Finish(context.Background(), func(s string) { out.WriteString(s) })
	return out.String()
}

func TestPatchCheck(t *testing.T) {
	h := newFakeHost(t, "nginx", "db", "job", "manual", "removed", "loop")
	h.set("old", models.ServiceFailed) // was down before
	w := h.watcher()
	c := w.BeginPatch(context.Background(), "run-1")
	h.set("nginx", models.ServiceFailed)
	h.set("job", models.ServiceStopped) // ends on its own
	h.set("manual", models.ServiceNotEnabled)
	h.set("removed", models.ServiceRemoved)
	h.onQuery = func(n int, states map[string]State) {
		states["loop"] = stateUp // comes up again and again, but never stays up
		if n%2 == 0 {
			states["loop"] = models.ServiceRestarting
		}
		states["db"] = models.ServiceStopped
		if n > 3 {
			states["db"] = stateUp // takes a moment to start
		}
	}
	out := finish(c)
	for _, want := range []string{"nginx: failed", "manual: stopped, and not set to start", "removed: no longer installed"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"db", "job", "old"} {
		if strings.Contains(out, "  "+not) {
			t.Errorf("output must not list %q:\n%s", not, out)
		}
	}
	got := h.last()
	if !slices.Contains(got, "nginx failed patch") || slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "db") }) {
		t.Errorf("report = %v", got)
	}
	if h.reports[0][0].PatchRunID != "run-1" {
		t.Errorf("patch run id = %q", h.reports[0][0].PatchRunID)
	}
}

func TestPatchCheck_AllRunning(t *testing.T) {
	h := newFakeHost(t, "nginx", "db")
	if out := finish(h.watcher().BeginPatch(context.Background(), "run-1")); !strings.Contains(out, "All services that ran before are running.") {
		t.Errorf("output:\n%s", out)
	}
	if h.queries != 2 {
		t.Errorf("looked %d times, want 2", h.queries)
	}
}

func TestWatcher_AfterRestart(t *testing.T) {
	h := newFakeHost(t, "nginx", "manual", "uninstalled", "disabled", "fine")
	h.watcher().Remember(context.Background())

	h.boot = time.Now()
	h.set("nginx", models.ServiceStopped)
	h.set("manual", models.ServiceNotEnabled) // nobody made it start with the host
	h.set("disabled", models.ServiceNotEnabled)
	h.set("uninstalled", models.ServiceRemoved)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.watcher().Run(ctx)
	h.expect(t, "manual not_enabled restart", "nginx stopped restart")

	h.set("nginx", stateUp)
	h.expect(t, "manual not_enabled restart")
	h.set("manual", stateIdle) // masked by an administrator
	h.expect(t)
}

func TestWatcher_RestartRightAfterRecovery(t *testing.T) {
	h := newFakeHost(t, "nginx")
	w := h.watcher()
	c := w.BeginPatch(context.Background(), "run-1")
	h.set("nginx", models.ServiceFailed)
	finish(c)
	h.set("nginx", stateUp)
	w.recheck(context.Background())

	h.boot = time.Now()
	h.set("nginx", models.ServiceStopped)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.watcher().Run(ctx)
	h.expect(t, "nginx stopped restart")
}

func TestWatcher_AgentRestartIsNoHostRestart(t *testing.T) {
	h := newFakeHost(t, "nginx")
	h.watcher().Remember(context.Background())
	h.set("nginx", models.ServiceStopped) // stopped by an administrator
	h.boot = h.boot.Add(2 * time.Second)  // the calculation is not exact
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.watcher().Run(ctx)
	h.expect(t)
}

func TestWatcher_ReportsAgainWhenServerWasAway(t *testing.T) {
	h := newFakeHost(t, "nginx")
	w := h.watcher()
	c := w.BeginPatch(context.Background(), "run-1")
	h.set("nginx", models.ServiceFailed)
	h.offline = true
	finish(c)
	if got := h.last(); got[0] != "no report" {
		t.Fatal(got)
	}
	h.mu.Lock()
	h.offline = false
	h.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.watcher().Run(ctx) // a new process knows it from the file
	h.expect(t, "nginx failed patch")
}

func TestWatcher_PatchDuringRestartCheck(t *testing.T) {
	h := newFakeHost(t, "nginx", "db")
	h.watcher().Remember(context.Background())
	h.boot = time.Now()
	h.set("nginx", models.ServiceStopped)

	w := h.watcher()
	c := w.BeginPatch(context.Background(), "run-1") // nginx was missing already
	if err := func() error {
		_, err := w.settle(context.Background(), models.ServiceTriggerRestart, "", time.Millisecond, func() bool { return w.patching > 0 })
		return err
	}(); !errors.Is(err, errPatchStarted) {
		t.Fatalf("err = %v", err)
	}
	if out := finish(c); !strings.Contains(out, "nginx: stopped") {
		t.Errorf("output:\n%s", out)
	}
}

func TestPatchCheck_NilIsSafe(t *testing.T) {
	var c *PatchCheck
	c.Finish(context.Background(), func(string) { t.Error("no output expected") })
	c.Abort()
}
