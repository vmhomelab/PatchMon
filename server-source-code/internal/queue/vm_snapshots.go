package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/alerts"
	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/vmsnapshot"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
)

const (
	vmSnapshotsTimeout = 10 * time.Minute
	// Longer than a pass can take, so that a slow one is never overtaken by the next.
	vmSnapshotsUniqueWindow = vmSnapshotsTimeout + time.Minute
	snapshotPollInterval    = 10 * time.Second
)

// VMSnapshotsHandler deletes the snapshots taken before patching when their time is up.
type VMSnapshotsHandler struct {
	defaultDB *database.DB
	poolCache *hostctx.PoolCache
	snapshots *vmsnapshot.Service
	log       *slog.Logger
}

// NewVMSnapshotsHandler creates the handler.
func NewVMSnapshotsHandler(defaultDB *database.DB, poolCache *hostctx.PoolCache, snapshots *vmsnapshot.Service, log *slog.Logger) *VMSnapshotsHandler {
	return &VMSnapshotsHandler{defaultDB: defaultDB, poolCache: poolCache, snapshots: snapshots, log: log}
}

// ProcessTask implements asynq.Handler.
func (h *VMSnapshotsHandler) ProcessTask(ctx context.Context, _ *asynq.Task) error {
	forEachDB(ctx, h.defaultDB, h.poolCache, func(ctx context.Context, d *database.DB, tenantHost string) {
		if err := h.snapshots.Tend(ctx, d); err != nil {
			h.log.Error("vm snapshots: clean up", "context", tenantHost, "error", err)
		}
	})
	return nil
}

func (h *RunPatchHandler) snapshotInProgress(ctx context.Context, run *db.GetPatchRunByIDRow) (bool, error) {
	if run.SnapshotKeepDays == nil {
		return false, nil
	}
	snap, err := h.db.DB(ctx).Queries.GetVMSnapshotByRun(ctx, run.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && snap.Status == vmsnapshot.StatusCreating, err
}

// takeSnapshot reports whether patching can start. While the snapshot is being created the run
// stays queued and is looked at again shortly, so that no worker is held up.
func (h *RunPatchHandler) takeSnapshot(ctx context.Context, p RunPatchPayload, run *db.GetPatchRunByIDRow) (bool, error) {
	progress, message, err := h.snapshots.Prepare(ctx, h.db.DB(ctx), run)
	if err != nil {
		return false, err
	}
	switch {
	case progress == vmsnapshot.Waiting:
		currentTaskID, _ := asynq.GetTaskID(ctx)
		task, err := NewRunPatchRetryTask(p, NextRunPatchRetryTaskID(p.PatchRunID, currentTaskID))
		if err != nil {
			return false, err
		}
		_, err = h.queueClient.Enqueue(task, asynq.ProcessIn(snapshotPollInterval))
		if errors.Is(err, asynq.ErrTaskIDConflict) {
			err = nil
		}
		return false, err
	case progress == vmsnapshot.Failed && run.SnapshotRequired:
		reason := "Nothing was installed, because no snapshot could be taken: " + message
		if err := h.patchRuns.FailRun(ctx, p.PatchRunID, reason); err != nil {
			return false, err
		}
		h.log.Warn("run_patch: no snapshot, marked failed", "patch_run_id", p.PatchRunID, "error", message)
		h.notifySnapshotFailed(ctx, p, run, reason)
		return false, nil
	}
	// Talking to the hypervisor takes a while, and the run may have been stopped meanwhile.
	current, err := h.patchRuns.GetByID(ctx, p.PatchRunID)
	return err == nil && current != nil && current.Status == "queued", err
}

func (h *RunPatchHandler) notifySnapshotFailed(ctx context.Context, p RunPatchPayload, run *db.GetPatchRunByIDRow, reason string) {
	if h.emit == nil {
		return
	}
	d := h.db.DB(ctx)
	hostName := run.HostID
	if run.HostFriendlyName != nil && *run.HostFriendlyName != "" {
		hostName = *run.HostFriendlyName
	}
	h.emit.EmitEvent(ctx, d, p.Host, notifications.Event{
		Type:          "patch_run_failed",
		Severity:      alerts.ResolveSeverity(ctx, d, "patch_run_failed", "error"),
		Title:         "Patch Run Failed - " + hostName,
		Message:       fmt.Sprintf("Patch run failed on host %s.\nError: %s", hostName, reason),
		ReferenceType: "patch_run",
		ReferenceID:   run.ID,
		Metadata: map[string]any{
			"host_id": run.HostID, "host_name": hostName, "patch_type": run.PatchType, "dry_run": false, "stage": "failed", "error_message": reason,
		},
	})
}
