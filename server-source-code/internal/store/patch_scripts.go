package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/jackc/pgx/v5"
)

// When a script of a patch run is executed.
const (
	PatchScriptBefore = "before"
	PatchScriptAfter  = "after"
)

const patchScriptNoResult = "The agent did not report a result in time. The host may have restarted or gone offline while the script was running."

// ErrPatchScriptSetNotFound means the chosen scripts were deleted.
var ErrPatchScriptSetNotFound = errors.New("the selected scripts no longer exist")

// ErrPatchScriptsNotClaimable means the run is not active on the host that asks, has no
// scripts, or has handed them out already.
var ErrPatchScriptsNotClaimable = errors.New("no scripts to hand out for this patch run")

// PatchRunScripts are the scripts one run executes on its host.
type PatchRunScripts struct {
	SetName        string
	Before         string
	After          string
	TimeoutSeconds int32
}

// ScriptsForHost picks the scripts of a set for a host's operating system. It returns nil
// when the set has none for it.
func (s *PatchRunsStore) ScriptsForHost(ctx context.Context, setID, osType string) (*PatchRunScripts, error) {
	set, err := s.db.DB(ctx).Queries.GetPatchScriptSet(ctx, setID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPatchScriptSetNotFound
	}
	if err != nil {
		return nil, err
	}
	scripts := &PatchRunScripts{SetName: set.Name, Before: set.UnixBefore, After: set.UnixAfter, TimeoutSeconds: set.TimeoutSeconds}
	if IsWindowsOSType(osType) {
		scripts.Before, scripts.After = set.WindowsBefore, set.WindowsAfter
	}
	if scripts.Before == "" && scripts.After == "" {
		return nil, nil
	}
	return scripts, nil
}

func insertPatchRunScripts(ctx context.Context, q *db.Queries, runID string, scripts *PatchRunScripts) error {
	if scripts == nil {
		return nil
	}
	for _, s := range []struct{ phase, script string }{{PatchScriptBefore, scripts.Before}, {PatchScriptAfter, scripts.After}} {
		if s.script == "" {
			continue
		}
		if err := q.InsertPatchRunScript(ctx, db.InsertPatchRunScriptParams{
			PatchRunID: runID, Phase: s.phase, SetName: scripts.SetName, Script: s.script, TimeoutSeconds: scripts.TimeoutSeconds,
		}); err != nil {
			return err
		}
	}
	return nil
}

// HasScripts reports whether a run was created with scripts.
func (s *PatchRunsStore) HasScripts(ctx context.Context, runID string) (bool, error) {
	return s.db.DB(ctx).Queries.PatchRunHasScripts(ctx, runID)
}

// ListScripts returns the scripts of a run and their results, the one before patching first.
func (s *PatchRunsStore) ListScripts(ctx context.Context, runID string) ([]db.PatchRunScript, error) {
	rows, err := s.db.DB(ctx).Queries.ListPatchRunScripts(ctx, runID)
	for i := range rows {
		r := &rows[i]
		deadline := r.StartedAt.Time.Add(time.Duration(r.TimeoutSeconds)*time.Second + 10*time.Minute)
		if r.Status == HostCommandRunning && time.Now().After(deadline) {
			msg := patchScriptNoResult
			r.Status, r.ErrorMessage = HostCommandFailed, &msg
		}
	}
	return rows, err
}

// ClaimScripts hands the scripts of a running run to its host, once.
func (s *PatchRunsStore) ClaimScripts(ctx context.Context, runID, hostID string) ([]db.ClaimPatchRunScriptsRow, error) {
	rows, err := s.db.DB(ctx).Queries.ClaimPatchRunScripts(ctx, db.ClaimPatchRunScriptsParams{PatchRunID: runID, HostID: hostID})
	if err == nil && len(rows) == 0 {
		return nil, ErrPatchScriptsNotClaimable
	}
	return rows, err
}

// PatchScriptReport is what an agent says about one script of a run.
type PatchScriptReport struct {
	Stage        string
	Output       string
	ErrorMessage string
	ExitCode     *int64
}

// ErrInvalidPatchScriptStage means an agent sent a stage that does not exist.
var ErrInvalidPatchScriptStage = errors.New("invalid stage")

// RecordScript stores an agent's report. A report on a script that has already ended is ignored.
func (s *PatchRunsStore) RecordScript(ctx context.Context, runID, phase string, r PatchScriptReport) error {
	q := s.db.DB(ctx).Queries
	output := sanitizeText(r.Output)
	switch {
	case r.Stage == HostCommandRunning:
		_, err := q.StartPatchRunScript(ctx, db.StartPatchRunScriptParams{PatchRunID: runID, Phase: phase})
		return err
	case r.Stage == "progress":
		_, err := q.AppendPatchRunScriptOutput(ctx, db.AppendPatchRunScriptOutputParams{PatchRunID: runID, Phase: phase, Chunk: output, MaxLength: maxHostCommandOutput})
		return err
	case slices.Contains([]string{HostCommandCompleted, HostCommandFailed, HostCommandCancelled}, r.Stage):
		if len(output) > maxHostCommandOutput {
			output = sanitizeText(output[:maxHostCommandOutput])
		}
		_, err := q.FinishPatchRunScript(ctx, db.FinishPatchRunScriptParams{
			PatchRunID: runID, Phase: phase, Status: r.Stage, Output: output, ExitCode: r.ExitCode, ErrorMessage: nilIfEmpty(sanitizeText(r.ErrorMessage)),
		})
		return err
	}
	return ErrInvalidPatchScriptStage
}
