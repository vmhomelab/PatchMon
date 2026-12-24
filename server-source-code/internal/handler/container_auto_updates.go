package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/config"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ContainerAutoUpdatesHandler manages which containers are updated automatically, and when.
// The queue starts the updates.
type ContainerAutoUpdatesHandler struct {
	db       database.DBProvider
	docker   *store.DockerStore
	settings *store.SettingsStore
	audit    *store.AuditLogsStore
	cfg      *config.Config
	log      *slog.Logger
}

// NewContainerAutoUpdatesHandler creates the handler.
func NewContainerAutoUpdatesHandler(db database.DBProvider, docker *store.DockerStore, settings *store.SettingsStore, audit *store.AuditLogsStore, cfg *config.Config, log *slog.Logger) *ContainerAutoUpdatesHandler {
	return &ContainerAutoUpdatesHandler{db: db, docker: docker, settings: settings, audit: audit, cfg: cfg, log: log}
}

// Get handles GET /docker/auto-updates.
func (h *ContainerAutoUpdatesHandler) Get(w http.ResponseWriter, r *http.Request) {
	s, err := h.db.DB(r.Context()).Queries.GetContainerAutoUpdateSettings(r.Context())
	if err != nil {
		h.fail(w, "load", err)
		return
	}
	h.respond(w, r, s)
}

func (h *ContainerAutoUpdatesHandler) respond(w http.ResponseWriter, r *http.Request, s db.ContainerAutoUpdateSetting) {
	rows, err := h.docker.AutoUpdatedContainers(r.Context())
	if err != nil {
		h.fail(w, "list containers", err)
		return
	}
	containers := make([]map[string]any, len(rows))
	for i, c := range rows {
		containers[i] = map[string]any{"id": c.ID, "name": c.Name, "host_id": c.HostID, "host_name": c.HostName, "failed": c.AutoUpdateFailed}
	}
	JSON(w, http.StatusOK, map[string]any{
		"cron_expr": s.CronExpr, "remove_old_images": s.RemoveOldImages, "next_run_at": pgTimeToISOPtr(s.NextRunAt),
		"last_run_at": pgTimeToISOPtr(s.LastRunAt), "last_result": json.RawMessage(s.LastResult), "containers": containers,
	})
}

// Update handles PUT /docker/auto-updates.
func (h *ContainerAutoUpdatesHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CronExpr        string `json:"cron_expr"`
		RemoveOldImages bool   `json:"remove_old_images"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := notifications.ValidatePatchCron(req.CronExpr); err != nil {
		Error(w, http.StatusBadRequest, "Invalid schedule: "+err.Error())
		return
	}
	settings, err := h.settings.GetFirst(r.Context())
	if err != nil || settings == nil {
		h.fail(w, "load settings", err)
		return
	}
	tz := config.ResolveTimezone(settings.Timezone, h.cfg)
	next, err := notifications.NextPatchRun(req.CronExpr, tz, time.Now())
	if err != nil {
		h.fail(w, "next run", err)
		return
	}
	s, err := h.db.DB(r.Context()).Queries.UpdateContainerAutoUpdateSettings(r.Context(), db.UpdateContainerAutoUpdateSettingsParams{
		CronExpr: req.CronExpr, Timezone: tz, RemoveOldImages: req.RemoveOldImages, NextRunAt: pgtime.From(next),
	})
	if err != nil {
		h.fail(w, "save", err)
		return
	}
	h.recordAudit(r, "container_auto_updates_changed", map[string]any{"cron_expr": s.CronExpr, "remove_old_images": s.RemoveOldImages})
	h.respond(w, r, s)
}

// SetContainer handles PUT /docker/containers/{id}/auto-update.
func (h *ContainerAutoUpdatesHandler) SetContainer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	q := h.db.DB(r.Context()).Queries
	c, err := q.GetContainerByID(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, pgx.ErrNoRows) {
		Error(w, http.StatusNotFound, "Container not found")
		return
	}
	if err == nil {
		if req.Enabled {
			err = q.EnableContainerAutoUpdate(r.Context(), db.EnableContainerAutoUpdateParams{HostID: c.HostID, ContainerName: c.Name})
		} else {
			err = q.DisableContainerAutoUpdate(r.Context(), db.DisableContainerAutoUpdateParams{HostID: c.HostID, ContainerName: c.Name})
		}
	}
	if err != nil {
		h.fail(w, "switch", err)
		return
	}
	h.recordAudit(r, "container_auto_update_switched", map[string]any{"host_id": c.HostID, "container_name": c.Name, "enabled": req.Enabled})
	JSON(w, http.StatusOK, map[string]bool{"auto_update": req.Enabled})
}

func (h *ContainerAutoUpdatesHandler) fail(w http.ResponseWriter, action string, err error) {
	h.log.Error("container auto updates: "+action, "error", err)
	Error(w, http.StatusInternalServerError, "The automatic container updates could not be processed")
}

func (h *ContainerAutoUpdatesHandler) recordAudit(r *http.Request, event string, meta map[string]any) {
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("container auto updates: audit", "error", err)
	}
}
