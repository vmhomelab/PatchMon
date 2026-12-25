package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/alerts"
	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
)

// HostServicesHandler records which services stopped running after patching or a restart.
type HostServicesHandler struct {
	db       database.DBProvider
	hosts    *store.HostsStore
	services *store.HostServicesStore
	audit    *store.AuditLogsStore
	notify   *notifications.Emitter
	log      *slog.Logger
}

// NewHostServicesHandler creates the handler.
func NewHostServicesHandler(db database.DBProvider, hosts *store.HostsStore, audit *store.AuditLogsStore, notify *notifications.Emitter, log *slog.Logger) *HostServicesHandler {
	return &HostServicesHandler{db: db, hosts: hosts, services: store.NewHostServicesStore(db), audit: audit, notify: notify, log: log}
}

// AgentReport handles POST /hosts/services (API key auth). The agent sends the complete list of
// services that are down, and sends it again until it gets a 200.
func (h *HostServicesHandler) AgentReport(w http.ResponseWriter, r *http.Request) {
	host, ok := authenticateAgentRequest(w, r, h.hosts)
	if !ok {
		return
	}
	var body struct {
		Down []store.DownService `json:"down"`
	}
	if err := decodeJSON(r, &body); err != nil {
		Error(w, http.StatusBadRequest, "Invalid JSON")
		return
	}
	issues, recovered, err := h.services.Replace(r.Context(), host.ID, body.Down)
	if errors.Is(err, store.ErrInvalidServiceReport) {
		Error(w, http.StatusBadRequest, "Invalid service report")
		return
	}
	if err != nil {
		h.log.Error("host services: save report", "host_id", host.ID, "error", err)
		Error(w, http.StatusInternalServerError, "The report could not be saved")
		return
	}

	name := host.FriendlyName
	if name == "" && host.Hostname != nil {
		name = *host.Hostname
	}
	handled, sent, err := alerts.ProcessHostServices(r.Context(), h.db.DB(r.Context()), hostctx.TenantHostKey(r.Context()), h.notify, host.ID, name, issues, recovered > 0)
	if err == nil && len(handled) > 0 {
		err = h.services.MarkNotified(r.Context(), host.ID, handled)
	}
	if err != nil {
		h.log.Error("host services: warn", "host_id", host.ID, "error", err)
	}
	if err != nil || !sent {
		Error(w, http.StatusServiceUnavailable, "The warning could not be sent, report again")
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// List handles GET /hosts/{hostId}/services-down.
func (h *HostServicesHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.services.List(r.Context(), chi.URLParam(r, "hostId"))
	if err != nil {
		h.log.Error("host services: list", "error", err)
		Error(w, http.StatusInternalServerError, "The services could not be loaded")
		return
	}
	out := make([]map[string]any, len(rows))
	for i, s := range rows {
		out[i] = map[string]any{
			"name": s.Name, "display_name": s.DisplayName, "state": s.State, "trigger": s.Trigger,
			"patch_run_id": s.PatchRunID, "detected_at": pgTimeToISOPtr(s.DetectedAt),
		}
	}
	JSON(w, http.StatusOK, map[string]any{"services": out})
}

// Dismiss handles POST /hosts/{hostId}/services-down/dismiss. Without a name it dismisses all.
func (h *HostServicesHandler) Dismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	ctx, hostID := r.Context(), chi.URLParam(r, "hostId")
	names, err := h.services.Dismiss(ctx, hostID, body.Name)
	if err != nil {
		h.log.Error("host services: dismiss", "error", err)
		Error(w, http.StatusInternalServerError, "The services could not be dismissed")
		return
	}
	if len(names) == 0 {
		Error(w, http.StatusNotFound, "Service not found")
		return
	}
	actor, _ := ctx.Value(middleware.UserIDKey).(string)
	if left, err := h.services.List(ctx, hostID); err == nil && len(left) == 0 {
		if _, err := alerts.ResolveHostServices(ctx, h.db.DB(ctx), hostID, nilIfBlank(actor), "Dismissed by a user"); err != nil {
			h.log.Error("host services: resolve alert", "host_id", hostID, "error", err)
		}
	}
	if err := h.audit.Record(ctx, newAuditEntry(r, "host_services_dismissed", actor, "", true, map[string]any{"host_id": hostID, "services": strings.Join(names, ", ")})); err != nil {
		h.log.Error("host services: audit", "host_id", hostID, "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func nilIfBlank(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
