package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

const (
	// Longer than the interval of the task, so that a slow pass is never overtaken by the next.
	patchSchedulesUniqueWindow = 5 * time.Minute
	// The agent's request for the post-patch report is recorded just after the run ends.
	scheduleRebootSettle = 30 * time.Second
	// Past this age of the run, a restart would no longer be part of the maintenance window.
	scheduleRebootLatest       = 6 * time.Hour
	scheduleRebootDelaySeconds = 60
)

type agentMessenger interface {
	IsConnected(apiID string) bool
	SendJSON(apiID string, v any) error
}

type taskEnqueuer interface {
	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
}

// PatchScheduleSkip is a host that a schedule could not start a run on.
type PatchScheduleSkip struct {
	HostID   string `json:"host_id"`
	HostName string `json:"host_name"`
	Reason   string `json:"reason"`
}

// PatchScheduleResult says what a schedule did the last time it was due.
type PatchScheduleResult struct {
	Missed   bool                `json:"missed"`
	Started  int                 `json:"started"`
	UpToDate int                 `json:"up_to_date"`
	Skipped  []PatchScheduleSkip `json:"skipped"`
}

// PatchSchedulesHandler starts the runs of due patch schedules and restarts their hosts.
type PatchSchedulesHandler struct {
	agents          agentMessenger
	defaultDB       *database.DB
	poolCache       *hostctx.PoolCache
	tasks           taskEnqueuer
	resolveTimezone func(*string) string
	log             *slog.Logger
	now             func() time.Time
}

// NewPatchSchedulesHandler creates the handler.
func NewPatchSchedulesHandler(agents agentMessenger, defaultDB *database.DB, poolCache *hostctx.PoolCache, tasks taskEnqueuer, resolveTimezone func(*string) string, log *slog.Logger) *PatchSchedulesHandler {
	return &PatchSchedulesHandler{agents: agents, defaultDB: defaultDB, poolCache: poolCache, tasks: tasks, resolveTimezone: resolveTimezone, log: log, now: time.Now}
}

// ProcessTask implements asynq.Handler.
func (h *PatchSchedulesHandler) ProcessTask(ctx context.Context, _ *asynq.Task) error {
	forEachDB(ctx, h.defaultDB, h.poolCache, func(ctx context.Context, d *database.DB, tenantHost string) {
		if err := h.startDue(ctx, d, tenantHost); err != nil {
			h.log.Error("patch schedules: start due schedules", "context", tenantHost, "error", err)
		}
		if err := h.restartHosts(ctx, d); err != nil {
			h.log.Error("patch schedules: restart hosts", "context", tenantHost, "error", err)
		}
	})
	return nil
}

func (h *PatchSchedulesHandler) startDue(ctx context.Context, d *database.DB, tenantHost string) error {
	schedules, err := d.Queries.ListPatchSchedules(ctx)
	if err != nil || len(schedules) == 0 {
		return err
	}
	settings, err := d.Queries.GetFirstSettings(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	tz := h.resolveTimezone(settings.Timezone)
	for _, s := range schedules {
		if !s.Enabled {
			continue
		}
		if err := h.startIfDue(ctx, d, tenantHost, s, tz); err != nil {
			h.log.Error("patch schedules: start", "schedule_id", s.ID, "error", err)
		}
	}
	return nil
}

func (h *PatchSchedulesHandler) startIfDue(ctx context.Context, d *database.DB, tenantHost string, s db.PatchSchedule, tz string) error {
	now := h.now()
	next, err := notifications.NextPatchRun(s.CronExpr, tz, now)
	if err != nil {
		return err
	}
	due := s.NextRunAt.Time
	if due.After(now) {
		if s.Timezone == tz {
			return nil
		}
		// The organization timezone changed, so 03:00 is another moment now.
		return d.Queries.MovePatchSchedule(ctx, db.MovePatchScheduleParams{ID: s.ID, NextRunAt: pgtime.From(next), Timezone: tz})
	}
	claimed, err := d.Queries.ClaimPatchSchedule(ctx, db.ClaimPatchScheduleParams{
		ID: s.ID, DueAt: s.NextRunAt, NextRunAt: pgtime.From(next), LastRunAt: pgtime.From(now),
	})
	if err != nil || claimed == 0 {
		return err
	}
	startBefore := due.Add(time.Duration(s.StartWindowMinutes) * time.Minute)
	result := PatchScheduleResult{Skipped: []PatchScheduleSkip{}}
	if now.After(startBefore) {
		// The server was off at the time.
		result.Missed = true
	} else if err := h.startRuns(ctx, d, tenantHost, s, startBefore, &result); err != nil {
		return err
	}
	h.log.Info("patch schedules: schedule was due", "schedule_id", s.ID, "missed", result.Missed, "started", result.Started, "up_to_date", result.UpToDate, "skipped", len(result.Skipped))
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return d.Queries.SetPatchScheduleResult(ctx, db.SetPatchScheduleResultParams{ID: s.ID, LastResult: b})
}

func (h *PatchSchedulesHandler) startRuns(ctx context.Context, d *database.DB, tenantHost string, s db.PatchSchedule, startBefore time.Time, result *PatchScheduleResult) error {
	hosts, err := d.Queries.ListPatchScheduleHosts(ctx, db.ListPatchScheduleHostsParams{HostIds: s.HostIds, HostGroupIds: s.HostGroupIds})
	if err != nil {
		return err
	}
	for _, host := range hosts {
		started, reason := h.startRun(ctx, d, tenantHost, s, host, startBefore)
		switch {
		case started:
			result.Started++
		case reason == "":
			result.UpToDate++
		default:
			result.Skipped = append(result.Skipped, PatchScheduleSkip{HostID: host.ID, HostName: host.FriendlyName, Reason: reason})
		}
	}
	return nil
}

// startRun queues a run for one host. Without one it returns why, or "" when the host has
// nothing to install.
func (h *PatchSchedulesHandler) startRun(ctx context.Context, d *database.DB, tenantHost string, s db.PatchSchedule, host db.ListPatchScheduleHostsRow, startBefore time.Time) (bool, string) {
	const internalError = "The run could not be started, see the server log"
	fail := func(err error) (bool, string) {
		h.log.Error("patch schedules: start run", "schedule_id", s.ID, "host_id", host.ID, "error", err)
		return false, internalError
	}
	windows := store.IsWindowsOSType(host.OsType)
	if windows && !store.WindowsAgentCanPatch(host.AgentVersion) {
		return false, store.WindowsAgentTooOldMessage
	}
	runs := store.NewPatchRunsStore(d)
	var scripts *store.PatchRunScripts
	if s.ScriptSetID != nil {
		var err error
		if scripts, err = runs.ScriptsForHost(ctx, *s.ScriptSetID, host.OsType); err != nil {
			return fail(err)
		}
	}
	opts := store.CreateRunOpts{Scripts: scripts, ScheduleName: &s.Name, StartBefore: &startBefore, RebootIfNeeded: s.RebootIfNeeded, SnapshotKeepDays: s.SnapshotKeepDays, SnapshotOptional: !s.SnapshotRequired}
	payload := RunPatchPayload{HostID: host.ID, Host: tenantHost, ApiID: host.ApiID, PatchRunID: uuid.New().String(), PatchType: "patch_all"}
	switch {
	case s.SecurityOnly:
		payload.PatchType = "patch_package"
		if store.RefusesSelectedPatch(host.PackageManager, payload.PatchType) {
			return false, "Arch Linux cannot install security updates alone, because it does not support partial upgrades"
		}
		updates, err := d.Queries.ListPendingSecurityUpdates(ctx, host.ID)
		if err != nil {
			return fail(err)
		}
		var excluded []string
		if !windows {
			if excluded, err = runs.ExcludedPackages(ctx, host.ID); err != nil {
				return fail(err)
			}
		}
		for _, u := range updates {
			if store.PackageExcluded(excluded, u.Name) {
				continue
			}
			if windows {
				item, ok := windowsUpdateItem(u)
				if !ok {
					continue
				}
				opts.Items = append(opts.Items, item)
			}
			payload.PackageNames = append(payload.PackageNames, u.Name)
		}
		if len(payload.PackageNames) == 0 {
			return false, ""
		}
	case windows:
		updates := true
		opts.WindowsIncludeUpdates, opts.WindowsIncludeApps = &updates, &s.IncludeApps
	}

	task, err := NewRunPatchTask(payload)
	if err != nil {
		return fail(err)
	}
	snapshot, err := json.Marshal(map[string]string{"patch_delay_type": "schedule", "name": s.Name})
	if err != nil {
		return fail(err)
	}
	_, err = runs.CreateRun(ctx, payload.PatchRunID, host.ID, "patch-run-"+payload.PatchRunID, payload.PatchType, nil, payload.PackageNames, nil, false, nil, nil, nil, snapshot, &opts)
	if errors.Is(err, store.ErrHostHasActivePatchRun) {
		return false, "Another patch run was in progress on this host"
	}
	if err != nil {
		return fail(err)
	}
	if _, err := h.tasks.Enqueue(task); err != nil {
		if _, cancelErr := runs.Cancel(ctx, payload.PatchRunID, "Failed to queue patch run"); cancelErr != nil {
			h.log.Error("patch schedules: cancel unqueued run", "patch_run_id", payload.PatchRunID, "error", cancelErr)
		}
		return fail(err)
	}
	return true, ""
}

func windowsUpdateItem(u db.ListPendingSecurityUpdatesRow) (store.NewPatchRunItem, bool) {
	if u.WuaGuid == nil || !store.IsValidWUAGuid(*u.WuaGuid) {
		return store.NewPatchRunItem{}, false
	}
	item := store.NewPatchRunItem{Kind: store.PatchItemKindWUA, Identifier: strings.ToLower(*u.WuaGuid), Title: u.Name}
	if u.WuaRevisionNumber != nil {
		item.RevisionNumber = *u.WuaRevisionNumber
	}
	if u.WuaKb != nil {
		item.KB = *u.WuaKb
	}
	return item, true
}

// restartHosts restarts hosts whose scheduled run succeeded and left a restart pending.
func (h *PatchSchedulesHandler) restartHosts(ctx context.Context, d *database.DB) error {
	now := h.now()
	runs, err := d.Queries.ListPatchRunsForReboot(ctx, pgtime.From(now.Add(-scheduleRebootSettle)))
	if err != nil {
		return err
	}
	for _, run := range runs {
		tooLate := now.After(run.CreatedAt.Time.Add(scheduleRebootLatest))
		if !tooLate && (!run.ReportReceived || run.RebootNeeded && !h.agents.IsConnected(run.ApiID)) {
			continue
		}
		cleared, err := d.Queries.ClearPatchRunReboot(ctx, run.ID)
		if err != nil {
			return err
		}
		if cleared == 0 || !run.RebootNeeded {
			continue
		}
		if tooLate {
			h.log.Warn("patch schedules: host not restarted, the run is too long ago", "host_id", run.HostID, "patch_run_id", run.ID)
			continue
		}
		if err := h.restartHost(ctx, d, run); err != nil {
			h.log.Error("patch schedules: restart host", "host_id", run.HostID, "patch_run_id", run.ID, "error", err)
		}
	}
	return nil
}

func (h *PatchSchedulesHandler) restartHost(ctx context.Context, d *database.DB, run db.ListPatchRunsForRebootRow) error {
	commands := store.NewHostCommandsStore(d)
	id, err := commands.Create(ctx, run.HostID, store.NewHostCommand{
		Kind: store.HostCommandReboot, DelaySeconds: scheduleRebootDelaySeconds, TimeoutSeconds: store.RebootCommandTimeout,
	})
	if err != nil {
		return err
	}
	if err := h.agents.SendJSON(run.ApiID, map[string]string{"type": "run_command", "command_id": id}); err != nil {
		return errors.Join(err, commands.FailPending(ctx, id, "The agent could not be reached"))
	}
	h.log.Info("patch schedules: restart requested", "host_id", run.HostID, "patch_run_id", run.ID, "command_id", id)
	return nil
}
