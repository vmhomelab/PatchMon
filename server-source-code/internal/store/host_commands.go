package store

import (
	"context"
	"errors"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Kinds of host command.
const (
	HostCommandPowerShell      = "powershell"
	HostCommandReboot          = "reboot"
	HostCommandUninstallUpdate = "uninstall_update"
	HostCommandUnblockUpdate   = "unblock_update"
	HostCommandDockerUpdate    = "docker_update"
)

// Statuses of a host command.
const (
	HostCommandPending   = "pending"
	HostCommandRunning   = "running"
	HostCommandCompleted = "completed"
	HostCommandFailed    = "failed"
	HostCommandCancelled = "cancelled"
)

// RebootCommandTimeout is how long an agent may take to schedule a restart, in seconds.
const RebootCommandTimeout = 5 * 60

const (
	maxHostCommandOutput = 512 * 1024
	keptHostCommands     = 200

	hostCommandNotPickedUp = "The agent did not pick the command up. The host may have gone offline, or its agent is too old for this function and needs an update."
	hostCommandNoResult    = "The agent did not report a result in time. The host may have restarted or gone offline while the command was running."
)

// ErrHostCommandNotActive means the command is not in the state the caller needs, for
// example because it was cancelled or has already been picked up.
var ErrHostCommandNotActive = errors.New("host command is not in the required state")

// HostCommandsStore records commands sent to agents and their results.
type HostCommandsStore struct {
	db database.DBProvider
}

// NewHostCommandsStore creates a new host commands store.
func NewHostCommandsStore(db database.DBProvider) *HostCommandsStore {
	return &HostCommandsStore{db: db}
}

// NewHostCommand is a command to record for one host.
type NewHostCommand struct {
	Kind           string
	Script         string
	KB             string
	BlockReinstall bool
	ContainerID    string
	ContainerName  string
	TimeoutSeconds int32
	DelaySeconds   int32
	UserID         string
}

// Create records a pending command and returns its ID.
func (s *HostCommandsStore) Create(ctx context.Context, hostID string, c NewHostCommand) (string, error) {
	q := s.db.DB(ctx).Queries
	id := uuid.New().String()
	if err := q.InsertHostCommand(ctx, db.InsertHostCommandParams{
		ID:                id,
		HostID:            hostID,
		Kind:              c.Kind,
		Script:            sanitizeText(c.Script),
		Kb:                c.KB,
		BlockReinstall:    c.BlockReinstall,
		TimeoutSeconds:    c.TimeoutSeconds,
		DelaySeconds:      c.DelaySeconds,
		TriggeredByUserID: nilIfEmpty(c.UserID),
		ContainerID:       c.ContainerID,
		ContainerName:     c.ContainerName,
	}); err != nil {
		return "", err
	}
	return id, q.PruneHostCommands(ctx, db.PruneHostCommandsParams{HostID: hostID, Keep: keptHostCommands})
}

// Claim hands a pending command to its host, once.
func (s *HostCommandsStore) Claim(ctx context.Context, id, hostID string) (*db.HostCommand, error) {
	c, err := s.db.DB(ctx).Queries.ClaimHostCommand(ctx, db.ClaimHostCommandParams{ID: id, HostID: hostID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrHostCommandNotActive
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// AppendOutput adds live output to a running command.
func (s *HostCommandsStore) AppendOutput(ctx context.Context, id, hostID, chunk string) error {
	n, err := s.db.DB(ctx).Queries.AppendHostCommandOutput(ctx, db.AppendHostCommandOutputParams{
		ID: id, HostID: hostID, Chunk: sanitizeText(chunk), MaxLength: maxHostCommandOutput,
	})
	if err == nil && n == 0 {
		return ErrHostCommandNotActive
	}
	return err
}

// HostCommandResult is the final report of an agent on a command.
type HostCommandResult struct {
	Status         string
	Output         string
	ErrorMessage   string
	ExitCode       *int64
	RebootRequired *bool
}

// Finish stores the result of a running command and keeps the host's list of blocked
// updates in step with it.
func (s *HostCommandsStore) Finish(ctx context.Context, id, hostID string, r HostCommandResult) error {
	d := s.db.DB(ctx)
	tx, err := d.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := d.Queries.WithTx(tx)
	output := sanitizeText(r.Output)
	if len(output) > maxHostCommandOutput {
		output = sanitizeText(output[:maxHostCommandOutput])
	}
	c, err := q.FinishHostCommand(ctx, db.FinishHostCommandParams{
		ID:             id,
		HostID:         hostID,
		Status:         r.Status,
		Output:         output,
		ExitCode:       r.ExitCode,
		ErrorMessage:   nilIfEmpty(sanitizeText(r.ErrorMessage)),
		RebootRequired: r.RebootRequired,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrHostCommandNotActive
	}
	if err != nil {
		return err
	}
	if r.Status == HostCommandCompleted {
		switch {
		case c.Kind == HostCommandUninstallUpdate && c.BlockReinstall:
			err = q.BlockHostUpdate(ctx, db.BlockHostUpdateParams{HostID: hostID, Kb: c.Kb})
		case c.Kind == HostCommandUnblockUpdate:
			err = q.UnblockHostUpdate(ctx, db.UnblockHostUpdateParams{HostID: hostID, Kb: c.Kb})
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// FailPending marks a command that could not be delivered as failed.
func (s *HostCommandsStore) FailPending(ctx context.Context, id, reason string) error {
	_, err := s.db.DB(ctx).Queries.FailPendingHostCommand(ctx, db.FailPendingHostCommandParams{ID: id, ErrorMessage: reason})
	return err
}

// CancelPending cancels a command no agent has picked up, and reports whether it did.
func (s *HostCommandsStore) CancelPending(ctx context.Context, id string) (bool, error) {
	n, err := s.db.DB(ctx).Queries.CancelPendingHostCommand(ctx, id)
	return n > 0, err
}

func (s *HostCommandsStore) failStale(ctx context.Context) error {
	return s.db.DB(ctx).Queries.FailStaleHostCommands(ctx, db.FailStaleHostCommandsParams{
		NotPickedUp: hostCommandNotPickedUp, NoResult: hostCommandNoResult,
	})
}

// List returns the newest commands without scripts and output. An empty hostID means all hosts.
func (s *HostCommandsStore) List(ctx context.Context, hostID string, limit int32) ([]db.ListHostCommandsRow, error) {
	if err := s.failStale(ctx); err != nil {
		return nil, err
	}
	return s.db.DB(ctx).Queries.ListHostCommands(ctx, db.ListHostCommandsParams{HostID: hostID, MaxRows: limit})
}

// Get returns one command, or nil when there is none with that ID.
func (s *HostCommandsStore) Get(ctx context.Context, id string) (*db.GetHostCommandRow, error) {
	if err := s.failStale(ctx); err != nil {
		return nil, err
	}
	c, err := s.db.DB(ctx).Queries.GetHostCommand(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// InstalledUpdates returns the Windows updates installed on a host and the blocked ones.
func (s *HostCommandsStore) InstalledUpdates(ctx context.Context, hostID string) ([]db.ListInstalledHostUpdatesRow, []db.ListHostBlockedUpdatesRow, error) {
	q := s.db.DB(ctx).Queries
	installed, err := q.ListInstalledHostUpdates(ctx, hostID)
	if err != nil {
		return nil, nil, err
	}
	blocked, err := q.ListHostBlockedUpdates(ctx, hostID)
	return installed, blocked, err
}
