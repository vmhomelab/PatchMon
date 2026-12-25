package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PatchMon/PatchMon/server-source-code/internal/config"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxScheduleName    = 100
	maxScheduleTargets = 1000
	minStartWindow     = 5
	maxStartWindow     = 12 * 60
)

// PatchSchedulesHandler manages recurring patch schedules. The queue starts their runs.
type PatchSchedulesHandler struct {
	db          database.DBProvider
	settings    *store.SettingsStore
	permissions *store.PermissionsStore
	audit       *store.AuditLogsStore
	cfg         *config.Config
	log         *slog.Logger
}

// NewPatchSchedulesHandler creates the handler.
func NewPatchSchedulesHandler(db database.DBProvider, settings *store.SettingsStore, permissions *store.PermissionsStore, audit *store.AuditLogsStore, cfg *config.Config, log *slog.Logger) *PatchSchedulesHandler {
	return &PatchSchedulesHandler{db: db, settings: settings, permissions: permissions, audit: audit, cfg: cfg, log: log}
}

type patchScheduleRequest struct {
	Name               string   `json:"name"`
	Enabled            bool     `json:"enabled"`
	CronExpr           string   `json:"cron_expr"`
	HostIDs            []string `json:"host_ids"`
	HostGroupIDs       []string `json:"host_group_ids"`
	SecurityOnly       bool     `json:"security_only"`
	IncludeApps        bool     `json:"include_apps"`
	RebootIfNeeded     bool     `json:"reboot_if_needed"`
	StartWindowMinutes int32    `json:"start_window_minutes"`
	ScriptSetID        *string  `json:"script_set_id"`
	SnapshotKeepDays   *int32   `json:"snapshot_keep_days"`
	SnapshotOptional   bool     `json:"snapshot_optional"`
}

// validate cleans the request up and returns what is wrong with it, or "".
func (req *patchScheduleRequest) validate() string {
	req.Name = strings.TrimSpace(req.Name)
	req.HostIDs = uniqueSorted(req.HostIDs)
	req.HostGroupIDs = uniqueSorted(req.HostGroupIDs)
	if req.ScriptSetID != nil && *req.ScriptSetID == "" {
		req.ScriptSetID = nil
	}
	switch {
	case req.Name == "" || utf8.RuneCountInString(req.Name) > maxScheduleName:
		return "The name must have between 1 and 100 characters"
	case len(req.HostIDs)+len(req.HostGroupIDs) == 0:
		return "Select at least one host or host group"
	case len(req.HostIDs)+len(req.HostGroupIDs) > maxScheduleTargets:
		return "Too many hosts and host groups selected"
	case req.StartWindowMinutes < minStartWindow || req.StartWindowMinutes > maxStartWindow:
		return "The start window must be between 5 minutes and 12 hours"
	case !validSnapshotDays(req.SnapshotKeepDays):
		return invalidSnapshotDays
	}
	if err := notifications.ValidatePatchCron(req.CronExpr); err != nil {
		return "Invalid schedule: " + err.Error()
	}
	return ""
}

func uniqueSorted(ids []string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	out = slices.Compact(out)
	if out == nil {
		return []string{}
	}
	return out
}

func patchScheduleResponse(s db.PatchSchedule) map[string]any {
	return map[string]any{
		"id": s.ID, "name": s.Name, "enabled": s.Enabled, "cron_expr": s.CronExpr, "timezone": s.Timezone,
		"host_ids": s.HostIds, "host_group_ids": s.HostGroupIds,
		"security_only": s.SecurityOnly, "include_apps": s.IncludeApps, "reboot_if_needed": s.RebootIfNeeded,
		"start_window_minutes": s.StartWindowMinutes, "next_run_at": pgTimeToISOPtr(s.NextRunAt), "last_run_at": pgTimeToISOPtr(s.LastRunAt),
		"script_set_id": s.ScriptSetID, "snapshot_keep_days": s.SnapshotKeepDays, "snapshot_optional": !s.SnapshotRequired,
		"last_result": json.RawMessage(s.LastResult),
	}
}

// List handles GET /patching/schedules.
func (h *PatchSchedulesHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.DB(r.Context()).Queries.ListPatchSchedules(r.Context())
	if err != nil {
		h.fail(w, "list", err)
		return
	}
	out := make([]map[string]any, len(rows))
	for i, s := range rows {
		out[i] = patchScheduleResponse(s)
	}
	JSON(w, http.StatusOK, map[string]any{"schedules": out})
}

// Create handles POST /patching/schedules.
func (h *PatchSchedulesHandler) Create(w http.ResponseWriter, r *http.Request) {
	req, tz, next, ok := h.read(w, r)
	if !ok {
		return
	}
	s, err := h.db.DB(r.Context()).Queries.CreatePatchSchedule(r.Context(), db.CreatePatchScheduleParams{
		ID: uuid.New().String(), Name: req.Name, Enabled: req.Enabled, CronExpr: req.CronExpr, Timezone: tz,
		HostIds: req.HostIDs, HostGroupIds: req.HostGroupIDs, SecurityOnly: req.SecurityOnly, IncludeApps: req.IncludeApps,
		RebootIfNeeded: req.RebootIfNeeded, StartWindowMinutes: req.StartWindowMinutes, NextRunAt: pgtime.From(next), ScriptSetID: req.ScriptSetID,
		SnapshotKeepDays: req.SnapshotKeepDays, SnapshotRequired: !req.SnapshotOptional,
	})
	if err != nil {
		h.fail(w, "create", err)
		return
	}
	h.recordAudit(r, "patch_schedule_created", s)
	JSON(w, http.StatusCreated, patchScheduleResponse(s))
}

// Update handles PUT /patching/schedules/{id}.
func (h *PatchSchedulesHandler) Update(w http.ResponseWriter, r *http.Request) {
	req, tz, next, ok := h.read(w, r)
	if !ok {
		return
	}
	s, err := h.db.DB(r.Context()).Queries.UpdatePatchSchedule(r.Context(), db.UpdatePatchScheduleParams{
		ID: chi.URLParam(r, "id"), Name: req.Name, Enabled: req.Enabled, CronExpr: req.CronExpr, Timezone: tz,
		HostIds: req.HostIDs, HostGroupIds: req.HostGroupIDs, SecurityOnly: req.SecurityOnly, IncludeApps: req.IncludeApps,
		RebootIfNeeded: req.RebootIfNeeded, StartWindowMinutes: req.StartWindowMinutes, NextRunAt: pgtime.From(next), ScriptSetID: req.ScriptSetID,
		SnapshotKeepDays: req.SnapshotKeepDays, SnapshotRequired: !req.SnapshotOptional,
	})
	if err != nil {
		h.fail(w, "update", err)
		return
	}
	h.recordAudit(r, "patch_schedule_updated", s)
	JSON(w, http.StatusOK, patchScheduleResponse(s))
}

// Delete handles DELETE /patching/schedules/{id}.
func (h *PatchSchedulesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	s, ok := h.load(w, r)
	if !ok {
		return
	}
	if _, err := h.db.DB(r.Context()).Queries.DeletePatchSchedule(r.Context(), s.ID); err != nil {
		h.fail(w, "delete", err)
		return
	}
	h.recordAudit(r, "patch_schedule_deleted", s)
	w.WriteHeader(http.StatusNoContent)
}

// RunNow handles POST /patching/schedules/{id}/run. It makes the schedule due, and the queue
// picks it up within a minute.
func (h *PatchSchedulesHandler) RunNow(w http.ResponseWriter, r *http.Request) {
	s, ok := h.load(w, r)
	if !ok {
		return
	}
	if !s.Enabled {
		Error(w, http.StatusConflict, "Switch the schedule on first")
		return
	}
	if msg := h.forbidden(r, s.RebootIfNeeded, s.ScriptSetID != nil); msg != "" {
		Error(w, http.StatusForbidden, msg)
		return
	}
	if err := h.db.DB(r.Context()).Queries.MovePatchSchedule(r.Context(), db.MovePatchScheduleParams{ID: s.ID, NextRunAt: pgtime.Now(), Timezone: s.Timezone}); err != nil {
		h.fail(w, "run", err)
		return
	}
	h.recordAudit(r, "patch_schedule_run", s)
	JSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

const (
	rebootNotAllowed  = "Restarting hosts needs the permission to manage hosts"
	scriptsNotAllowed = "Patching with scripts needs the permission to run scripts"
)

// read parses and checks a schedule and works out when it runs next.
func (h *PatchSchedulesHandler) read(w http.ResponseWriter, r *http.Request) (req patchScheduleRequest, tz string, next time.Time, ok bool) {
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if msg := req.validate(); msg != "" {
		Error(w, http.StatusBadRequest, msg)
		return
	}
	if msg := h.forbidden(r, req.RebootIfNeeded, req.ScriptSetID != nil); msg != "" {
		Error(w, http.StatusForbidden, msg)
		return
	}
	settings, err := h.settings.GetFirst(r.Context())
	if err != nil || settings == nil {
		h.fail(w, "load settings", err)
		return
	}
	tz = config.ResolveTimezone(settings.Timezone, h.cfg)
	if next, err = notifications.NextPatchRun(req.CronExpr, tz, time.Now()); err != nil {
		h.fail(w, "next run", err)
		return
	}
	return req, tz, next, true
}

func (h *PatchSchedulesHandler) load(w http.ResponseWriter, r *http.Request) (db.PatchSchedule, bool) {
	s, err := h.db.DB(r.Context()).Queries.GetPatchSchedule(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load", err)
		return s, false
	}
	return s, true
}

// forbidden returns why the user may not set up or start a schedule that restarts hosts or
// runs scripts on them, or "".
func (h *PatchSchedulesHandler) forbidden(r *http.Request, reboot, scripts bool) string {
	switch {
	case reboot && !roleHas(r, h.permissions, func(p *models.RolePermission) bool { return p.CanManageHosts }):
		return rebootNotAllowed
	case scripts && !mayRunScripts(r, h.permissions):
		return scriptsNotAllowed
	}
	return ""
}

func (h *PatchSchedulesHandler) fail(w http.ResponseWriter, action string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		Error(w, http.StatusNotFound, "Schedule not found")
		return
	}
	if isForeignKeyViolation(err) {
		Error(w, http.StatusBadRequest, "The selected scripts no longer exist")
		return
	}
	h.log.Error("patch schedules: "+action, "error", err)
	Error(w, http.StatusInternalServerError, "The patch schedule could not be processed")
}

func (h *PatchSchedulesHandler) recordAudit(r *http.Request, event string, s db.PatchSchedule) {
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	meta := map[string]any{"schedule_id": s.ID, "name": s.Name, "enabled": s.Enabled, "cron_expr": s.CronExpr, "security_only": s.SecurityOnly, "reboot_if_needed": s.RebootIfNeeded, "script_set_id": s.ScriptSetID, "snapshot_keep_days": s.SnapshotKeepDays}
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("patch schedules: audit", "schedule_id", s.ID, "error", err)
	}
}
