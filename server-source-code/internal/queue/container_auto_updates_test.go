package queue

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
)

type autoUpdateFixture struct {
	*scheduleFixture
	auto *ContainerAutoUpdatesHandler
}

func newAutoUpdateFixture(t *testing.T) *autoUpdateFixture {
	f := newScheduleFixture(t)
	h := NewContainerAutoUpdatesHandler(f.agents, f.d, nil, func(*string) string { return f.tz }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.now = func() time.Time { return f.now }
	return &autoUpdateFixture{scheduleFixture: f, auto: h}
}

func (f *autoUpdateFixture) container(host, name, status string, stale, auto bool) {
	f.t.Helper()
	f.exec(`INSERT INTO docker_containers (id, host_id, container_id, name, image_name, status, created_at, updated_at, image_stale) VALUES ($1, $2, $1, $3, 'nginx', $4, NOW(), NOW(), $5)`,
		uuid.New().String(), host, name, status, stale)
	if auto {
		f.exec(`INSERT INTO container_auto_updates (host_id, container_name) VALUES ($1, $2)`, host, name)
	}
}

func (f *autoUpdateFixture) run() (result *ContainerAutoUpdateResult, next time.Time) {
	f.t.Helper()
	if err := f.auto.ProcessTask(context.Background(), nil); err != nil {
		f.t.Fatal(err)
	}
	s, err := f.d.Queries.GetContainerAutoUpdateSettings(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	if s.LastResult != nil {
		if err := json.Unmarshal(s.LastResult, &result); err != nil {
			f.t.Fatal(err)
		}
	}
	return result, s.NextRunAt.Time
}

func TestContainerAutoUpdatesStartOnlyWhatIsSwitchedOn(t *testing.T) {
	f := newAutoUpdateFixture(t)
	host, offline := f.host("Ubuntu", "apt", "2.2.0"), f.host("Debian", "apt", "2.2.0")
	f.agents.offline[offline] = true
	f.container(host, "web", "running", true, true)
	f.container(host, "manual", "running", true, false)
	f.container(host, "stopped", "exited", true, true)
	f.container(host, "unchecked", "running", false, true)
	f.container(offline, "away", "running", true, true)
	f.exec(`UPDATE container_auto_updates SET failed_image_id = 'sha256:bad' WHERE container_name = 'web'`)

	// The first pass only works out the time: 04:00 in Berlin.
	due := time.Date(2027, 1, 10, 3, 0, 0, 0, time.UTC)
	if result, next := f.run(); result != nil || !next.Equal(due) || len(f.agents.sent) != 0 {
		t.Fatalf("first pass: %+v, next = %v, sent = %v", result, next, f.agents.sent)
	}

	f.now = due.Add(20 * time.Second)
	result, next := f.run()
	if result == nil || result.Missed || result.Started != 1 || len(result.Skipped) != 3 || !next.Equal(due.Add(24*time.Hour)) {
		t.Fatalf("result = %+v, next = %v", result, next)
	}
	if len(f.agents.sent) != 1 || f.agents.sent[0] != host {
		t.Errorf("sent = %v", f.agents.sent)
	}
	var kind, name, skip string
	var remove bool
	if err := f.d.RawQueryRow(context.Background(), `SELECT kind, container_name, skip_image_id, remove_old_image FROM host_commands`).Scan(&kind, &name, &skip, &remove); err != nil {
		t.Fatal(err)
	}
	if kind != "docker_auto_update" || name != "web" || skip != "sha256:bad" || !remove {
		t.Errorf("command = %s %s %s %v", kind, name, skip, remove)
	}

	f.now = f.now.Add(time.Minute)
	if f.run(); len(f.agents.sent) != 1 {
		t.Errorf("started twice: %v", f.agents.sent)
	}
}

func TestContainerAutoUpdatesWaitWhenTheServerWasOff(t *testing.T) {
	f := newAutoUpdateFixture(t)
	f.container(f.host("Ubuntu", "apt", "2.2.0"), "web", "running", true, true)
	f.run()
	f.now = time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	if result, _ := f.run(); result == nil || !result.Missed || len(f.agents.sent) != 0 {
		t.Errorf("result = %+v, sent = %v", result, f.agents.sent)
	}
}

func TestContainerAutoUpdatesFollowTheTimezone(t *testing.T) {
	f := newAutoUpdateFixture(t)
	f.run()
	f.tz = "UTC"
	if _, next := f.run(); !next.Equal(time.Date(2027, 1, 10, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("next = %v", next)
	}
}
