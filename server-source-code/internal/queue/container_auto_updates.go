package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/hibiken/asynq"
)

// Past this delay, for example because the server was off, the updates wait for the next time.
const containerAutoUpdatesLatest = time.Hour

// ContainerAutoUpdateSkip is a container that was not updated although it is due.
type ContainerAutoUpdateSkip struct {
	HostName      string `json:"host_name"`
	ContainerName string `json:"container_name"`
	Reason        string `json:"reason"`
}

// ContainerAutoUpdateResult says what happened the last time the updates were due.
type ContainerAutoUpdateResult struct {
	Missed   bool                      `json:"missed"`
	Started  int                       `json:"started"`
	UpToDate int                       `json:"up_to_date"`
	Skipped  []ContainerAutoUpdateSkip `json:"skipped"`
}

// ContainerAutoUpdatesHandler starts the automatic container updates when they are due.
type ContainerAutoUpdatesHandler struct {
	agents          agentMessenger
	defaultDB       *database.DB
	poolCache       *hostctx.PoolCache
	resolveTimezone func(*string) string
	log             *slog.Logger
	now             func() time.Time
}

// NewContainerAutoUpdatesHandler creates the handler.
func NewContainerAutoUpdatesHandler(agents agentMessenger, defaultDB *database.DB, poolCache *hostctx.PoolCache, resolveTimezone func(*string) string, log *slog.Logger) *ContainerAutoUpdatesHandler {
	return &ContainerAutoUpdatesHandler{agents: agents, defaultDB: defaultDB, poolCache: poolCache, resolveTimezone: resolveTimezone, log: log, now: time.Now}
}

// ProcessTask implements asynq.Handler.
func (h *ContainerAutoUpdatesHandler) ProcessTask(ctx context.Context, _ *asynq.Task) error {
	forEachDB(ctx, h.defaultDB, h.poolCache, func(ctx context.Context, d *database.DB, tenantHost string) {
		if err := h.runIfDue(ctx, d); err != nil {
			h.log.Error("container auto updates: run", "context", tenantHost, "error", err)
		}
	})
	return nil
}

func (h *ContainerAutoUpdatesHandler) runIfDue(ctx context.Context, d *database.DB) error {
	s, err := d.Queries.GetContainerAutoUpdateSettings(ctx)
	if err != nil {
		return err
	}
	settings, err := d.Queries.GetFirstSettings(ctx)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	now, tz := h.now(), h.resolveTimezone(settings.Timezone)
	next, err := notifications.NextPatchRun(s.CronExpr, tz, now)
	if err != nil {
		return err
	}
	if !s.NextRunAt.Valid || s.NextRunAt.Time.After(now) {
		if s.NextRunAt.Valid && s.Timezone == tz {
			return nil
		}
		return d.Queries.MoveContainerAutoUpdates(ctx, db.MoveContainerAutoUpdatesParams{NextRunAt: pgtime.From(next), Timezone: tz})
	}
	claimed, err := d.Queries.ClaimContainerAutoUpdates(ctx, db.ClaimContainerAutoUpdatesParams{
		DueAt: s.NextRunAt, NextRunAt: pgtime.From(next), LastRunAt: pgtime.From(now),
	})
	if err != nil || claimed == 0 {
		return err
	}
	containers, err := store.NewDockerStore(d).AutoUpdatedContainers(ctx)
	if err != nil || len(containers) == 0 {
		return err
	}
	result := ContainerAutoUpdateResult{Skipped: []ContainerAutoUpdateSkip{}}
	if now.After(s.NextRunAt.Time.Add(containerAutoUpdatesLatest)) {
		result.Missed = true
	} else {
		h.startUpdates(ctx, d, containers, s.RemoveOldImages, &result)
	}
	h.log.Info("container auto updates: were due", "missed", result.Missed, "started", result.Started, "up_to_date", result.UpToDate, "skipped", len(result.Skipped))
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return d.Queries.SetContainerAutoUpdateResult(ctx, b)
}

func (h *ContainerAutoUpdatesHandler) startUpdates(ctx context.Context, d *database.DB, containers []store.AutoUpdatedContainer, removeOldImages bool, result *ContainerAutoUpdateResult) {
	perHost := map[string]int{}
	for _, c := range containers {
		perHost[c.HostID]++
	}
	commands := store.NewHostCommandsStore(d)
	for _, c := range containers {
		reason := ""
		switch {
		case c.UpdateStatus == store.ImageStatusUnknown:
			reason = "The last check for updates failed"
		case c.UpdateStatus == store.ImageStatusNotChecked:
			reason = "Not checked for updates yet"
		case !store.ContainerUpdatable(c.UpdateStatus):
			result.UpToDate++
			continue
		case c.Status != "running":
			// Without starting it, nobody could tell whether the new version works.
			reason = "The container is not running"
		case !h.agents.IsConnected(c.ApiID):
			reason = "The host was offline"
		default:
			reason = h.startUpdate(ctx, commands, c, store.NewHostCommand{
				Kind: store.HostCommandDockerAutoUpdate, ContainerID: c.ContainerID, ContainerName: c.Name,
				RemoveOldImage: removeOldImages, SkipImageID: c.FailedImageID, TimeoutSeconds: store.ContainerUpdateTimeout(perHost[c.HostID]),
			})
		}
		if reason == "" {
			result.Started++
			continue
		}
		result.Skipped = append(result.Skipped, ContainerAutoUpdateSkip{HostName: c.HostName, ContainerName: c.Name, Reason: reason})
	}
}

// startUpdate hands an update to the host's agent, or returns why it could not.
func (h *ContainerAutoUpdatesHandler) startUpdate(ctx context.Context, commands *store.HostCommandsStore, c store.AutoUpdatedContainer, cmd store.NewHostCommand) string {
	active, err := commands.HasActiveContainerUpdate(ctx, c.HostID, c.Name)
	if active {
		return "The container was already being updated"
	}
	var id string
	if err == nil {
		id, err = commands.Create(ctx, c.HostID, cmd)
	}
	if err != nil {
		h.log.Error("container auto updates: start", "host_id", c.HostID, "container", c.Name, "error", err)
		return "The update could not be started, see the server log"
	}
	if err := h.agents.SendJSON(c.ApiID, map[string]string{"type": "run_command", "command_id": id}); err != nil {
		err = errors.Join(err, commands.FailPending(ctx, id, "The agent could not be reached"))
		h.log.Warn("container auto updates: agent not reached", "host_id", c.HostID, "command_id", id, "error", err)
		return "The agent could not be reached"
	}
	return ""
}
