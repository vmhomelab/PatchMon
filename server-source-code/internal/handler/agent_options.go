package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/PatchMon/PatchMon/server-source-code/internal/agentregistry"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const (
	maxDockerUpdateCheckHours = 168
	maxAgentOptionsError      = 500
)

var agentLogLevels = []string{"debug", "info", "warn", "error"}

// agentOptions are the config.yml settings an agent reports. The agent is the only source:
// the server stores what it last heard and never assumes that a change was applied.
type agentOptions struct {
	RemoteConfig           bool     `json:"remote_config"`
	Available              []string `json:"available"`
	SSHProxy               bool     `json:"ssh_proxy"`
	RDPProxy               bool     `json:"rdp_proxy"`
	PowerShell             bool     `json:"powershell"`
	PatchScripts           bool     `json:"patch_scripts"`
	LogLevel               string   `json:"log_level"`
	DockerUpdateCheck      bool     `json:"docker_update_check"`
	DockerUpdateCheckHours int      `json:"docker_update_check_hours"`
	APKSecDB               bool     `json:"apk_secdb"`
	Error                  string   `json:"error"`
}

// agentOptionsChange leaves out what stays as it is.
type agentOptionsChange struct {
	SSHProxy               *bool   `json:"ssh_proxy,omitempty"`
	RDPProxy               *bool   `json:"rdp_proxy,omitempty"`
	PowerShell             *bool   `json:"powershell,omitempty"`
	PatchScripts           *bool   `json:"patch_scripts,omitempty"`
	LogLevel               *string `json:"log_level,omitempty"`
	DockerUpdateCheck      *bool   `json:"docker_update_check,omitempty"`
	DockerUpdateCheckHours *int    `json:"docker_update_check_hours,omitempty"`
	APKSecDB               *bool   `json:"apk_secdb,omitempty"`
}

// protected reports whether the change needs the permission of the host's administrator.
func (c agentOptionsChange) protected() bool {
	return c.SSHProxy != nil || c.RDPProxy != nil || c.PowerShell != nil || c.PatchScripts != nil
}

func (c agentOptionsChange) invalid() string {
	switch {
	case c == agentOptionsChange{}:
		return "No changes"
	case c.LogLevel != nil && !slices.Contains(agentLogLevels, *c.LogLevel):
		return "Invalid log level"
	case c.DockerUpdateCheckHours != nil && (*c.DockerUpdateCheckHours < 1 || *c.DockerUpdateCheckHours > maxDockerUpdateCheckHours):
		return "The Docker update check interval must be 1 to 168 hours"
	}
	return ""
}

// AgentOptionsHandler shows and changes the settings in the config.yml of a host's agent.
type AgentOptionsHandler struct {
	db       database.DBProvider
	hosts    *store.HostsStore
	audit    *store.AuditLogsStore
	registry *agentregistry.Registry
	log      *slog.Logger
}

// NewAgentOptionsHandler creates the handler.
func NewAgentOptionsHandler(db database.DBProvider, hosts *store.HostsStore, audit *store.AuditLogsStore, registry *agentregistry.Registry, log *slog.Logger) *AgentOptionsHandler {
	return &AgentOptionsHandler{db: db, hosts: hosts, audit: audit, registry: registry, log: log}
}

// AgentReport handles POST /hosts/agent-options (API key auth).
func (h *AgentOptionsHandler) AgentReport(w http.ResponseWriter, r *http.Request) {
	host, ok := authenticateAgentRequest(w, r, h.hosts)
	if !ok {
		return
	}
	var o agentOptions
	if err := decodeJSON(r, &o); err != nil {
		Error(w, http.StatusBadRequest, "Invalid JSON")
		return
	}
	if len(o.Available) > 50 || len(o.LogLevel) > 32 {
		Error(w, http.StatusBadRequest, "Invalid agent options")
		return
	}
	if e := []rune(o.Error); len(e) > maxAgentOptionsError {
		o.Error = string(e[:maxAgentOptionsError])
	}
	data, err := json.Marshal(o)
	if err == nil {
		err = h.db.DB(r.Context()).Queries.UpsertHostAgentOptions(r.Context(), db.UpsertHostAgentOptionsParams{HostID: host.ID, Options: data})
	}
	if err != nil {
		h.log.Error("agent options: save report", "host_id", host.ID, "error", err)
		Error(w, http.StatusInternalServerError, "The report could not be saved")
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// load returns the last report, or nil when the agent never sent one.
func (h *AgentOptionsHandler) load(r *http.Request, hostID string) (*agentOptions, *string, error) {
	row, err := h.db.DB(r.Context()).Queries.GetHostAgentOptions(r.Context(), hostID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var o agentOptions
	if err := json.Unmarshal(row.Options, &o); err != nil {
		return nil, nil, err
	}
	return &o, pgTimeToISOPtr(row.ReportedAt), nil
}

// Get handles GET /hosts/{hostId}/agent-options.
func (h *AgentOptionsHandler) Get(w http.ResponseWriter, r *http.Request) {
	options, reportedAt, err := h.load(r, chi.URLParam(r, "hostId"))
	if err != nil {
		h.log.Error("agent options: load", "error", err)
		Error(w, http.StatusInternalServerError, "The agent settings could not be loaded")
		return
	}
	JSON(w, http.StatusOK, map[string]any{"options": options, "reported_at": reportedAt})
}

// Update handles PUT /hosts/{hostId}/agent-options. It hands the change to the agent, which
// checks the permission itself and reports its settings again.
func (h *AgentOptionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	var change agentOptionsChange
	if err := decodeJSON(r, &change); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if msg := change.invalid(); msg != "" {
		Error(w, http.StatusBadRequest, msg)
		return
	}
	ctx := r.Context()
	host, err := h.hosts.GetByID(ctx, chi.URLParam(r, "hostId"))
	if err != nil || host == nil {
		Error(w, http.StatusNotFound, "Host not found")
		return
	}
	options, _, err := h.load(r, host.ID)
	if err != nil {
		h.log.Error("agent options: load", "host_id", host.ID, "error", err)
		Error(w, http.StatusInternalServerError, "The agent settings could not be loaded")
		return
	}
	if options == nil {
		Error(w, http.StatusConflict, "This agent cannot be configured from here yet. Update the agent first.")
		return
	}
	if change.protected() && !options.RemoteConfig {
		Error(w, http.StatusConflict, "This host does not allow the server to change these switches")
		return
	}

	actor, _ := ctx.Value(middleware.UserIDKey).(string)
	sendErr := h.registry.SendJSON(host.ApiID, map[string]any{"type": "agent_options", "options": change})
	if err := h.audit.Record(ctx, newAuditEntry(r, "host_agent_options_changed", actor, "", sendErr == nil, map[string]any{"host_id": host.ID, "changes": change})); err != nil {
		h.log.Error("agent options: audit", "host_id", host.ID, "error", err)
	}
	if sendErr != nil {
		Error(w, http.StatusServiceUnavailable, "The agent is not connected")
		return
	}
	JSON(w, http.StatusAccepted, map[string]bool{"sent": true})
}
