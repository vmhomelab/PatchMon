package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
)

const (
	maxDownServices    = 200
	maxServiceNameSize = 256
)

// ErrInvalidServiceReport means an agent sent a report the server cannot use.
var ErrInvalidServiceReport = errors.New("invalid service report")

var (
	serviceStates   = []string{"failed", "restarting", "stopped", "not_enabled", "removed"}
	serviceTriggers = []string{"patch", "restart"}
)

// DownService is a service that ran before a patch run or restart and does not run now.
type DownService struct {
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
	State       string    `json:"state"`
	Trigger     string    `json:"trigger"`
	PatchRunID  string    `json:"patch_run_id"`
	DetectedAt  time.Time `json:"detected_at"`
}

// HostServicesStore records which services of a host are down.
type HostServicesStore struct {
	db database.DBProvider
}

// NewHostServicesStore creates the store.
func NewHostServicesStore(db database.DBProvider) *HostServicesStore {
	return &HostServicesStore{db: db}
}

// Replace stores the complete list an agent reported. It returns the current rows, and how
// many services are no longer down.
func (s *HostServicesStore) Replace(ctx context.Context, hostID string, down []DownService) (current []db.HostServiceIssue, recovered int64, err error) {
	if len(down) > maxDownServices {
		down = down[:maxDownServices]
	}
	names := make([]string, 0, len(down))
	for i := range down {
		d := &down[i]
		d.Name, d.DisplayName = limitText(d.Name), limitText(d.DisplayName)
		if d.Name == "" || !slices.Contains(serviceStates, d.State) || !slices.Contains(serviceTriggers, d.Trigger) || d.DetectedAt.IsZero() {
			return nil, 0, ErrInvalidServiceReport
		}
		names = append(names, d.Name)
	}

	tx, err := s.db.DB(ctx).Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.db.DB(ctx).Queries.WithTx(tx)
	if _, err := q.LockHostForServiceIssues(ctx, hostID); err != nil {
		return nil, 0, err
	}
	recovered, err = q.DeleteHostServiceIssuesExcept(ctx, db.DeleteHostServiceIssuesExceptParams{HostID: hostID, Names: names})
	if err != nil {
		return nil, 0, err
	}
	for _, d := range down {
		if err := q.UpsertHostServiceIssue(ctx, db.UpsertHostServiceIssueParams{
			HostID: hostID, Name: d.Name, DisplayName: d.DisplayName, State: d.State, Trigger: d.Trigger,
			PatchRunID: sanitizeText(d.PatchRunID), DetectedAt: pgtime.From(d.DetectedAt.UTC().Truncate(time.Millisecond)),
		}); err != nil {
			return nil, 0, err
		}
	}
	if current, err = q.ListHostServiceIssues(ctx, hostID); err != nil {
		return nil, 0, err
	}
	return current, recovered, tx.Commit(ctx)
}

// List returns the services of a host that are down and were not dismissed.
func (s *HostServicesStore) List(ctx context.Context, hostID string) ([]db.HostServiceIssue, error) {
	rows, err := s.db.DB(ctx).Queries.ListHostServiceIssues(ctx, hostID)
	return slices.DeleteFunc(rows, func(r db.HostServiceIssue) bool { return r.DismissedAt.Valid }), err
}

// Dismiss hides one service, or all with an empty name, until it goes down again.
func (s *HostServicesStore) Dismiss(ctx context.Context, hostID, name string) ([]string, error) {
	return s.db.DB(ctx).Queries.DismissHostServiceIssues(ctx, db.DismissHostServiceIssuesParams{HostID: hostID, Name: name})
}

// MarkNotified records that a warning about the services was sent.
func (s *HostServicesStore) MarkNotified(ctx context.Context, hostID string, names []string) error {
	return s.db.DB(ctx).Queries.MarkHostServiceIssuesNotified(ctx, db.MarkHostServiceIssuesNotifiedParams{HostID: hostID, Names: names})
}

func limitText(s string) string {
	if len(s) > maxServiceNameSize {
		s = s[:maxServiceNameSize]
	}
	return sanitizeText(s)
}
