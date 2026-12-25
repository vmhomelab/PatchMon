package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

// Timing says how patiently a Watcher waits for services.
type Timing struct {
	Interval      time.Duration // between two looks at the services
	AfterPatch    time.Duration // how long services may take after a patch run
	AfterRestart  time.Duration // how long services may take after the host started
	Recheck       time.Duration // between two looks at services that are down
	BootTolerance time.Duration // by how much the boot time of one start may vary
}

// DefaultTiming is used outside of tests. Windows starts some services minutes after the others.
func DefaultTiming(windows bool) Timing {
	t := Timing{Interval: 5 * time.Second, AfterPatch: time.Minute, AfterRestart: 5 * time.Minute, Recheck: time.Minute, BootTolerance: time.Minute}
	if windows {
		t.AfterRestart = 10 * time.Minute
	}
	return t
}

// watchState is kept on disk, because the comparison has to survive a restart of the host.
type watchState struct {
	BootTime time.Time            `json:"boot_time"`
	Expected []Service            `json:"expected"`
	Down     []models.DownService `json:"down"`
}

// Watcher compares the running services with those that ran before a patch run or restart, and
// reports what is missing until it is back.
type Watcher struct {
	manager  Manager
	path     string
	timing   Timing
	bootTime func() time.Time
	report   func(context.Context, models.ServiceReport) error
	log      *logrus.Logger

	mu       sync.Mutex
	state    watchState
	loaded   bool
	patching int  // patch runs in progress, which stop and start services
	restart  bool // the services have not been checked since the host started
	unsent   bool // the server does not know the current list of down services
	version  int  // counts changes of the list
}

// NewWatcher creates a watcher that keeps its state in the file at path.
func NewWatcher(manager Manager, path string, timing Timing, bootTime func() time.Time, report func(context.Context, models.ServiceReport) error, log *logrus.Logger) *Watcher {
	return &Watcher{manager: manager, path: path, timing: timing, bootTime: bootTime, report: report, log: log}
}

// Run checks the services if the host was restarted, and then watches those that are down.
func (w *Watcher) Run(ctx context.Context) {
	w.mu.Lock()
	w.load()
	w.unsent = true // the server may have missed the last report
	restarted := w.restart
	w.mu.Unlock()
	if restarted {
		w.checkAfterRestart(ctx)
	} else {
		w.Remember(ctx)
	}
	w.send(ctx)

	ticker := time.NewTicker(w.timing.Recheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.recheck(ctx)
			w.send(ctx)
		}
	}
}

// load reads the state once and finds out whether the host has restarted since it was saved.
func (w *Watcher) load() {
	if w.loaded {
		return
	}
	w.loaded = true
	boot := w.bootTime()
	data, err := os.ReadFile(w.path)
	if err == nil {
		err = json.Unmarshal(data, &w.state)
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			w.log.WithError(err).Warn("Could not read the saved list of services")
		}
		w.state = watchState{}
	} else if !boot.IsZero() && !w.state.BootTime.IsZero() {
		w.restart = boot.Sub(w.state.BootTime).Abs() > w.timing.BootTolerance
	}
	w.state.BootTime = boot
}

func (w *Watcher) save() {
	data, err := json.Marshal(w.state)
	if err == nil {
		tmp := w.path + ".tmp"
		if err = os.WriteFile(tmp, data, 0o600); err == nil {
			err = os.Rename(tmp, w.path)
		}
	}
	if err != nil {
		w.log.WithError(err).WithField("file", filepath.Base(w.path)).Warn("Could not save the list of services")
	}
}

// Remember saves which services run now, so that they can be compared after a restart. While
// a check is outstanding, services that are missing stay on the list.
func (w *Watcher) Remember(ctx context.Context) {
	running, err := w.manager.Running(ctx)
	if err != nil {
		w.log.WithError(err).Debug("Could not list the running services")
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.load()
	w.remember(running)
}

func (w *Watcher) remember(running []Service) {
	if w.patching > 0 || w.restart {
		for _, s := range w.state.Expected {
			if !slices.ContainsFunc(running, func(r Service) bool { return r.Name == s.Name }) {
				running = append(running, s)
			}
		}
	}
	w.state.Expected = running
	w.save()
}

// PatchCheck compares the services before and after one patch run.
type PatchCheck struct {
	w    *Watcher
	id   string
	once sync.Once
}

// BeginPatch notes the running services before anything is installed. It returns nil when the
// services of this host cannot be read. The caller has to call Finish or Abort.
func (w *Watcher) BeginPatch(ctx context.Context, patchRunID string) *PatchCheck {
	running, err := w.manager.Running(ctx)
	if err != nil {
		w.log.WithError(err).Warn("Could not list the running services, they are not checked after patching")
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.load()
	w.remember(running)
	w.patching++
	return &PatchCheck{w: w, id: patchRunID}
}

// Abort ends the check without a result.
func (c *PatchCheck) Abort() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		c.w.mu.Lock()
		c.w.patching--
		c.w.mu.Unlock()
	})
}

// Finish waits until the services had time to start, reports those that are down and writes
// the outcome to output.
func (c *PatchCheck) Finish(ctx context.Context, output func(string)) {
	if c == nil {
		return
	}
	defer c.Abort()
	output("\n--- Checking that all services are running again ---\n")
	down, err := c.w.settle(ctx, models.ServiceTriggerPatch, c.id, c.w.timing.AfterPatch, nil)
	if err != nil {
		c.w.log.WithError(err).Warn("Could not check the services after patching")
		output("The services could not be checked: " + err.Error() + "\n")
		return
	}
	c.Abort()
	c.w.mu.Lock()
	c.w.restart = false
	c.w.mu.Unlock()
	c.w.Remember(ctx)
	c.w.send(ctx)
	if len(down) == 0 {
		output("All services that ran before are running.\n")
		return
	}
	output("WARNING: these services ran before patching and do not run now:\n")
	for _, d := range down {
		output("  " + Describe(d) + "\n")
	}
}

// Describe names a service and its state for people.
func Describe(d models.DownService) string {
	text := d.Name
	if d.DisplayName != "" && !strings.EqualFold(d.DisplayName, d.Name) {
		text += " (" + d.DisplayName + ")"
	}
	switch d.State {
	case models.ServiceFailed:
		return text + ": failed"
	case models.ServiceRestarting:
		return text + ": keeps restarting or has not finished starting"
	case models.ServiceNotEnabled:
		return text + ": stopped, and not set to start with the host"
	case models.ServiceRemoved:
		return text + ": no longer installed"
	}
	return text + ": stopped"
}

func (w *Watcher) checkAfterRestart(ctx context.Context) {
	w.log.Info("The host was restarted, checking that its services are running again")
	down, err := w.settle(ctx, models.ServiceTriggerRestart, "", w.timing.AfterRestart, func() bool { return w.patching > 0 })
	if err != nil {
		if !errors.Is(err, errPatchStarted) {
			w.log.WithError(err).Warn("Could not check the services after the restart")
		}
		return
	}
	for _, d := range down {
		w.log.Warn("Service does not run since the restart: " + Describe(d))
	}
	w.mu.Lock()
	w.restart = false
	w.mu.Unlock()
	w.Remember(ctx)
}

// errPatchStarted ends a check after a restart. The check after patching covers it.
var errPatchStarted = errors.New("a patch run started")

// settle looks at the expected services until each was up twice in a row, which a service that
// crashes after every start is not, or until the time is over. It returns the newly missing ones.
func (w *Watcher) settle(ctx context.Context, trigger, patchRunID string, limit time.Duration, stop func() bool) ([]models.DownService, error) {
	deadline := time.Now().Add(limit)
	w.mu.Lock()
	waiting := slices.Clone(w.state.Expected)
	w.mu.Unlock()
	good := map[string]int{}
	var states map[string]State
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(w.timing.Interval):
		}
		latest, err := w.manager.States(ctx, namesOf(waiting))
		last := !time.Now().Before(deadline)
		if err != nil {
			// The service manager may itself be updated or still starting.
			if last {
				return nil, err
			}
			continue
		}
		states = latest
		waiting = slices.DeleteFunc(waiting, func(s Service) bool {
			if isDown(s, states[s.Name], trigger) {
				good[s.Name] = 0
				return false
			}
			good[s.Name]++
			return good[s.Name] >= 2
		})
		if len(waiting) == 0 || last {
			break
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if stop != nil && stop() {
		return nil, errPatchStarted
	}
	var down []models.DownService
	for _, s := range waiting {
		if !isDown(s, states[s.Name], trigger) {
			continue
		}
		d := models.DownService{
			Name: s.Name, DisplayName: s.DisplayName, State: string(states[s.Name]),
			Trigger: trigger, PatchRunID: patchRunID, DetectedAt: time.Now().UTC(),
		}
		down = append(down, d)
		if i := slices.IndexFunc(w.state.Down, func(o models.DownService) bool { return o.Name == d.Name }); i >= 0 {
			w.state.Down[i] = d
		} else {
			w.state.Down = append(w.state.Down, d)
		}
	}
	if len(down) > 0 {
		w.changed()
	}
	return down, nil
}

func (w *Watcher) changed() {
	w.unsent = true
	w.version++
	w.save()
}

// recheck looks again at the services that are down.
func (w *Watcher) recheck(ctx context.Context) {
	w.mu.Lock()
	down := slices.Clone(w.state.Down)
	busy := w.patching > 0 || w.restart
	w.mu.Unlock()
	if len(down) == 0 || busy {
		return
	}
	names := make([]string, len(down))
	for i, d := range down {
		names[i] = d.Name
	}
	first, err := w.manager.States(ctx, names)
	if err != nil {
		w.log.WithError(err).Debug("Could not look at the services that are down")
		return
	}
	second := first
	for _, state := range first {
		if state == stateUp {
			// A service that crashes after every start is up for moments.
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.timing.Interval):
			}
			if second, err = w.manager.States(ctx, names); err != nil {
				return
			}
			break
		}
	}

	if w.updateDown(first, second) {
		// What runs again has to be compared after the next restart too.
		w.Remember(ctx)
	}
}

// updateDown applies two looks at the services that are down. It returns true when one is back.
func (w *Watcher) updateDown(first, second map[string]State) (recovered bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var left []models.DownService
	changed := false
	for _, d := range w.state.Down {
		now, known := second[d.Name]
		switch {
		case !known:
		case (now == stateUp && first[d.Name] == stateUp) || isSettled(d, now):
			changed = true
			recovered = recovered || now == stateUp
			continue
		case now != stateUp && now != models.ServiceRestarting && string(now) != d.State:
			d.State = string(now)
			changed = true
		}
		left = append(left, d)
	}
	if changed {
		w.state.Down = left
		w.changed()
	}
	return recovered
}

// send tells the server which services are down, unless it knows already. After a failure the
// next recheck tries again.
func (w *Watcher) send(ctx context.Context) {
	w.mu.Lock()
	unsent, version := w.unsent, w.version
	report := models.ServiceReport{Down: append([]models.DownService{}, w.state.Down...)}
	w.mu.Unlock()
	if !unsent {
		return
	}
	if err := w.report(ctx, report); err != nil {
		w.log.WithError(err).Debug("Could not report the services that are down")
		return
	}
	w.mu.Lock()
	if w.version == version {
		w.unsent = false
	}
	w.mu.Unlock()
}

func namesOf(services []Service) []string {
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	return names
}
