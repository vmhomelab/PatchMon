package commands

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchmon-agent/internal/packages"
	"patchmon-agent/internal/services"
	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

// Tests must not wait for the services of the machine they run on.
func init() { serviceWatcher = func() *services.Watcher { return nil } }

type oneService struct{ state services.State }

func (s *oneService) Running(context.Context) ([]services.Service, error) {
	return []services.Service{{Name: "W3SVC", DisplayName: "World Wide Web", KeepsRunning: true}}, nil
}

func (s *oneService) States(context.Context, []string) (map[string]services.State, error) {
	return map[string]services.State{"W3SVC": s.state}, nil
}

func TestPatchRunNamesServicesThatStopped(t *testing.T) {
	f := newScriptFixture(t, true, packages.WindowsPatchResult{Stage: "completed"}, func(context.Context, string) (int64, error) { return 0, nil })
	log := logrus.New()
	log.SetOutput(io.Discard)
	var reported []models.DownService
	w := services.NewWatcher(&oneService{state: models.ServiceStopped}, filepath.Join(t.TempDir(), "services.json"),
		services.Timing{Interval: time.Millisecond, AfterPatch: 5 * time.Millisecond}, time.Now,
		func(_ context.Context, r models.ServiceReport) error { reported = r.Down; return nil }, log)
	previous := serviceWatcher
	serviceWatcher = func() *services.Watcher { return w }
	t.Cleanup(func() { serviceWatcher = previous })

	if err := f.run(); err != nil {
		t.Fatal(err)
	}
	// The updates are installed, so the run is not a failed one.
	if f.final.Stage != "completed" {
		t.Errorf("stage = %q", f.final.Stage)
	}
	if !strings.Contains(f.output, "W3SVC (World Wide Web): stopped") {
		t.Errorf("output:\n%s", f.output)
	}
	if len(reported) != 1 || reported[0].PatchRunID != scriptRunID {
		t.Errorf("reported = %+v", reported)
	}
}
