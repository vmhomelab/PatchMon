package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxScriptSetName = 100

func roleHas(r *http.Request, permissions *store.PermissionsStore, allowed func(*models.RolePermission) bool) bool {
	if permissions == nil {
		return false
	}
	role, _ := r.Context().Value(middleware.UserRoleKey).(string)
	p, err := permissions.GetByRole(r.Context(), role)
	return err == nil && p != nil && allowed(p)
}

func mayRunScripts(r *http.Request, permissions *store.PermissionsStore) bool {
	return roleHas(r, permissions, func(p *models.RolePermission) bool { return p.CanRunScripts })
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// PatchScriptsHandler manages the scripts that patch runs can execute on a host before and
// after patching.
type PatchScriptsHandler struct {
	db          database.DBProvider
	permissions *store.PermissionsStore
	audit       *store.AuditLogsStore
	log         *slog.Logger
}

// NewPatchScriptsHandler creates the handler.
func NewPatchScriptsHandler(db database.DBProvider, permissions *store.PermissionsStore, audit *store.AuditLogsStore, log *slog.Logger) *PatchScriptsHandler {
	return &PatchScriptsHandler{db: db, permissions: permissions, audit: audit, log: log}
}

type patchScriptSetRequest struct {
	Name           string `json:"name"`
	UnixBefore     string `json:"unix_before"`
	UnixAfter      string `json:"unix_after"`
	WindowsBefore  string `json:"windows_before"`
	WindowsAfter   string `json:"windows_after"`
	TimeoutSeconds int32  `json:"timeout_seconds"`
}

// validate cleans the request up and returns what is wrong with it, or "".
func (req *patchScriptSetRequest) validate() string {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > maxScriptSetName {
		return "The name must have between 1 and 100 characters"
	}
	empty := true
	for _, script := range []*string{&req.UnixBefore, &req.UnixAfter, &req.WindowsBefore, &req.WindowsAfter} {
		switch {
		case strings.TrimSpace(*script) == "":
			*script = ""
			continue
		case len(*script) > maxScriptBytes:
			return "Each script may have at most 256 KB"
		case !utf8.ValidString(*script) || strings.ContainsRune(*script, 0):
			return "The script is not a text file"
		}
		empty = false
	}
	if empty {
		return "Enter at least one script"
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > maxScriptTimeout {
		return "The time limit must be between 1 second and 6 hours"
	}
	// A shell takes the carriage return of a Windows line ending for part of the command.
	for _, script := range []*string{&req.UnixBefore, &req.UnixAfter} {
		*script = strings.ReplaceAll(strings.TrimPrefix(*script, "\ufeff"), "\r\n", "\n")
	}
	return ""
}

// patchScriptSetResponse leaves the scripts out for roles that may not run them, because they
// may hold secrets.
func patchScriptSetResponse(s db.PatchScriptSet, withScripts bool) map[string]any {
	out := map[string]any{
		"id": s.ID, "name": s.Name, "timeout_seconds": s.TimeoutSeconds, "updated_at": pgTimeToISOPtr(s.UpdatedAt),
		"has_unix": s.UnixBefore != "" || s.UnixAfter != "", "has_windows": s.WindowsBefore != "" || s.WindowsAfter != "",
	}
	if withScripts {
		out["unix_before"], out["unix_after"] = s.UnixBefore, s.UnixAfter
		out["windows_before"], out["windows_after"] = s.WindowsBefore, s.WindowsAfter
	}
	return out
}

// List handles GET /patching/scripts.
func (h *PatchScriptsHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.DB(r.Context()).Queries.ListPatchScriptSets(r.Context())
	if err != nil {
		h.fail(w, "list", err)
		return
	}
	withScripts := mayRunScripts(r, h.permissions)
	out := make([]map[string]any, len(rows))
	for i, s := range rows {
		out[i] = patchScriptSetResponse(s, withScripts)
	}
	JSON(w, http.StatusOK, map[string]any{"script_sets": out})
}

// Create handles POST /patching/scripts.
func (h *PatchScriptsHandler) Create(w http.ResponseWriter, r *http.Request) {
	req, ok := h.read(w, r)
	if !ok {
		return
	}
	s, err := h.db.DB(r.Context()).Queries.CreatePatchScriptSet(r.Context(), db.CreatePatchScriptSetParams{
		ID: uuid.New().String(), Name: req.Name, UnixBefore: req.UnixBefore, UnixAfter: req.UnixAfter,
		WindowsBefore: req.WindowsBefore, WindowsAfter: req.WindowsAfter, TimeoutSeconds: req.TimeoutSeconds,
	})
	if err != nil {
		h.fail(w, "create", err)
		return
	}
	h.recordAudit(r, "patch_scripts_created", s)
	JSON(w, http.StatusCreated, patchScriptSetResponse(s, true))
}

// Update handles PUT /patching/scripts/{id}. Runs that exist already keep the scripts they
// were created with.
func (h *PatchScriptsHandler) Update(w http.ResponseWriter, r *http.Request) {
	req, ok := h.read(w, r)
	if !ok {
		return
	}
	s, err := h.db.DB(r.Context()).Queries.UpdatePatchScriptSet(r.Context(), db.UpdatePatchScriptSetParams{
		ID: chi.URLParam(r, "id"), Name: req.Name, UnixBefore: req.UnixBefore, UnixAfter: req.UnixAfter,
		WindowsBefore: req.WindowsBefore, WindowsAfter: req.WindowsAfter, TimeoutSeconds: req.TimeoutSeconds,
	})
	if err != nil {
		h.fail(w, "update", err)
		return
	}
	h.recordAudit(r, "patch_scripts_updated", s)
	JSON(w, http.StatusOK, patchScriptSetResponse(s, true))
}

// Delete handles DELETE /patching/scripts/{id}. A schedule must not silently lose its scripts,
// so scripts in use stay.
func (h *PatchScriptsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	s, err := q.GetPatchScriptSet(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load", err)
		return
	}
	_, err = q.DeletePatchScriptSet(r.Context(), s.ID)
	if isForeignKeyViolation(err) {
		Error(w, http.StatusConflict, "A schedule still uses these scripts. Remove them from the schedule first")
		return
	}
	if err != nil {
		h.fail(w, "delete", err)
		return
	}
	h.recordAudit(r, "patch_scripts_deleted", s)
	w.WriteHeader(http.StatusNoContent)
}

func (h *PatchScriptsHandler) read(w http.ResponseWriter, r *http.Request) (req patchScriptSetRequest, ok bool) {
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return req, false
	}
	if msg := req.validate(); msg != "" {
		Error(w, http.StatusBadRequest, msg)
		return req, false
	}
	return req, true
}

func (h *PatchScriptsHandler) fail(w http.ResponseWriter, action string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		Error(w, http.StatusNotFound, "Scripts not found")
		return
	}
	h.log.Error("patch scripts: "+action, "error", err)
	Error(w, http.StatusInternalServerError, "The scripts could not be processed")
}

func (h *PatchScriptsHandler) recordAudit(r *http.Request, event string, s db.PatchScriptSet) {
	meta := map[string]any{"script_set_id": s.ID, "name": s.Name}
	for name, script := range map[string]string{"unix_before": s.UnixBefore, "unix_after": s.UnixAfter, "windows_before": s.WindowsBefore, "windows_after": s.WindowsAfter} {
		if script != "" {
			// The script may hold secrets, so the log only identifies it.
			sum := sha256.Sum256([]byte(script))
			meta[name+"_sha256"] = hex.EncodeToString(sum[:])
		}
	}
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("patch scripts: audit", "script_set_id", s.ID, "error", err)
	}
}

// scriptsForRun checks that the user may run scripts and loads the chosen ones for a host.
func (h *PatchingHandler) scriptsForRun(w http.ResponseWriter, r *http.Request, setID, osType string) (*store.PatchRunScripts, bool) {
	if !mayRunScripts(r, h.permissions) {
		Error(w, http.StatusForbidden, scriptsNotAllowed)
		return nil, false
	}
	scripts, err := h.patchRuns.ScriptsForHost(r.Context(), setID, osType)
	if errors.Is(err, store.ErrPatchScriptSetNotFound) {
		Error(w, http.StatusBadRequest, "The selected scripts no longer exist")
		return nil, false
	}
	if err != nil {
		h.log.Error("patching: load scripts", "script_set_id", truncateForLog(setID, 64), "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load the scripts")
		return nil, false
	}
	return scripts, true
}

func patchRunScriptsToResponse(scripts []db.PatchRunScript, visible bool) []map[string]any {
	out := make([]map[string]any, len(scripts))
	for i, s := range scripts {
		out[i] = map[string]any{
			"phase": s.Phase, "set_name": s.SetName, "status": s.Status, "exit_code": s.ExitCode, "error_message": s.ErrorMessage,
			"timeout_seconds": s.TimeoutSeconds, "started_at": pgTimeToISOPtr(s.StartedAt), "completed_at": pgTimeToISOPtr(s.CompletedAt),
			"script": "", "output": "", "output_hidden": !visible,
		}
		if visible {
			out[i]["script"], out[i]["output"] = s.Script, s.Output
		}
	}
	return out
}

// AgentClaimScripts handles POST /patching/runs/{id}/scripts/claim (API key auth). The scripts
// are handed out once, and only to the host of the run.
func (h *PatchingHandler) AgentClaimScripts(w http.ResponseWriter, r *http.Request) {
	host, ok := h.authenticateAgent(w, r)
	if !ok {
		return
	}
	run, ok := h.agentRunFromRequest(w, r, host)
	if !ok {
		return
	}
	scripts, err := h.patchRuns.ClaimScripts(r.Context(), run.ID, host.ID)
	if errors.Is(err, store.ErrPatchScriptsNotClaimable) {
		Error(w, http.StatusConflict, "This patch run has no scripts to hand out")
		return
	}
	if err != nil {
		h.log.Error("patching: claim scripts", "patch_run_id", run.ID, "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load the scripts")
		return
	}
	JSON(w, http.StatusOK, map[string]any{"scripts": scripts})
}

// AgentScriptOutput handles POST /patching/runs/{id}/scripts/{phase} (API key auth).
func (h *PatchingHandler) AgentScriptOutput(w http.ResponseWriter, r *http.Request) {
	host, ok := h.authenticateAgent(w, r)
	if !ok {
		return
	}
	var body struct {
		Stage        string `json:"stage"`
		Output       string `json:"output"`
		ErrorMessage string `json:"error_message"`
		ExitCode     *int64 `json:"exit_code"`
	}
	if err := decodeJSON(r, &body); err != nil {
		Error(w, http.StatusBadRequest, "Invalid JSON")
		return
	}
	run, ok := h.agentRunFromRequest(w, r, host)
	if !ok {
		return
	}
	err := h.patchRuns.RecordScript(r.Context(), run.ID, chi.URLParam(r, "phase"), store.PatchScriptReport{
		Stage: body.Stage, Output: body.Output, ErrorMessage: body.ErrorMessage, ExitCode: body.ExitCode,
	})
	if errors.Is(err, store.ErrInvalidPatchScriptStage) {
		Error(w, http.StatusBadRequest, "Invalid stage")
		return
	}
	if err != nil {
		h.log.Error("patching: save script output", "patch_run_id", run.ID, "error", err)
		Error(w, http.StatusInternalServerError, "Failed to save the script output")
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
