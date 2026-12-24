package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/safeconv"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
)

const (
	maxCommandHosts      = 100
	maxListedCommands    = 200
	maxContainerUpdates  = 100
	maxScriptBytes       = 256 * 1024
	defaultScriptTimeout = 10 * 60
	maxScriptTimeout     = 6 * 60 * 60
	uninstallTimeout     = 2 * 60 * 60
	unblockTimeout       = 30 * 60
	rebootTimeout        = store.RebootCommandTimeout
	defaultRebootDelay   = 30
	maxRebootDelay       = 60 * 60
)

var kbPattern = regexp.MustCompile(`^KB[0-9]{6,8}$`)

// agentMessenger is the part of the agent registry that host commands need.
type agentMessenger interface {
	IsConnected(apiID string) bool
	SendJSON(apiID string, v any) error
}

// HostCommandsHandler runs PowerShell scripts, restarts, Windows update removals and
// container updates on hosts.
type HostCommandsHandler struct {
	commands    *store.HostCommandsStore
	hosts       *store.HostsStore
	docker      *store.DockerStore
	permissions *store.PermissionsStore
	audit       *store.AuditLogsStore
	agents      agentMessenger
	db          database.DBProvider
	notify      *notifications.Emitter
	log         *slog.Logger
}

// NewHostCommandsHandler creates a new host commands handler.
func NewHostCommandsHandler(commands *store.HostCommandsStore, hosts *store.HostsStore, docker *store.DockerStore, permissions *store.PermissionsStore, audit *store.AuditLogsStore, agents agentMessenger, log *slog.Logger) *HostCommandsHandler {
	return &HostCommandsHandler{commands: commands, hosts: hosts, docker: docker, permissions: permissions, audit: audit, agents: agents, log: log}
}

// WithNotifications makes failed automatic container updates raise an event.
func (h *HostCommandsHandler) WithNotifications(db database.DBProvider, notify *notifications.Emitter) *HostCommandsHandler {
	h.db, h.notify = db, notify
	return h
}

// commandPermission is what a role needs to start or cancel each kind of command.
var commandPermission = map[string]func(*models.RolePermission) bool{
	store.HostCommandPowerShell:       func(p *models.RolePermission) bool { return p.CanRunScripts },
	store.HostCommandReboot:           func(p *models.RolePermission) bool { return p.CanManageHosts },
	store.HostCommandUninstallUpdate:  func(p *models.RolePermission) bool { return p.CanManagePatching },
	store.HostCommandUnblockUpdate:    func(p *models.RolePermission) bool { return p.CanManagePatching },
	store.HostCommandDockerUpdate:     func(p *models.RolePermission) bool { return p.CanManageDocker },
	store.HostCommandDockerAutoUpdate: func(p *models.RolePermission) bool { return p.CanManageDocker },
}

func (h *HostCommandsHandler) mayUse(r *http.Request, kind string) bool {
	role, _ := r.Context().Value(middleware.UserRoleKey).(string)
	p, err := h.permissions.GetByRole(r.Context(), role)
	allowed := commandPermission[kind]
	return err == nil && p != nil && allowed != nil && allowed(p)
}

// RunPowerShell handles POST /host-commands/powershell.
func (h *HostCommandsHandler) RunPowerShell(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HostIDs        []string `json:"host_ids"`
		Script         string   `json:"script"`
		TimeoutSeconds int      `json:"timeout_seconds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	switch {
	case strings.TrimSpace(req.Script) == "":
		Error(w, http.StatusBadRequest, "The script is empty")
		return
	case len(req.Script) > maxScriptBytes:
		Error(w, http.StatusBadRequest, "The script is larger than 256 KB")
		return
	case !utf8.ValidString(req.Script) || strings.ContainsRune(req.Script, 0):
		Error(w, http.StatusBadRequest, "The script is not a text file")
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = defaultScriptTimeout
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > maxScriptTimeout {
		Error(w, http.StatusBadRequest, "The time limit must be between 1 second and 6 hours")
		return
	}
	h.create(w, r, req.HostIDs, store.NewHostCommand{Kind: store.HostCommandPowerShell, Script: req.Script, TimeoutSeconds: int32(req.TimeoutSeconds)})
}

// Reboot handles POST /host-commands/reboot.
func (h *HostCommandsHandler) Reboot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HostIDs      []string `json:"host_ids"`
		DelaySeconds *int     `json:"delay_seconds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	delay := defaultRebootDelay
	if req.DelaySeconds != nil {
		delay = *req.DelaySeconds
	}
	if delay < 0 || delay > maxRebootDelay {
		Error(w, http.StatusBadRequest, "The delay must be between 0 seconds and 1 hour")
		return
	}
	h.create(w, r, req.HostIDs, store.NewHostCommand{Kind: store.HostCommandReboot, DelaySeconds: int32(delay), TimeoutSeconds: rebootTimeout})
}

// UninstallUpdate handles POST /host-commands/uninstall-update.
func (h *HostCommandsHandler) UninstallUpdate(w http.ResponseWriter, r *http.Request) {
	h.updateCommand(w, r, store.HostCommandUninstallUpdate, uninstallTimeout)
}

// UnblockUpdate handles POST /host-commands/unblock-update.
func (h *HostCommandsHandler) UnblockUpdate(w http.ResponseWriter, r *http.Request) {
	h.updateCommand(w, r, store.HostCommandUnblockUpdate, unblockTimeout)
}

func (h *HostCommandsHandler) updateCommand(w http.ResponseWriter, r *http.Request, kind string, timeout int32) {
	var req struct {
		HostIDs        []string `json:"host_ids"`
		KB             string   `json:"kb"`
		BlockReinstall bool     `json:"block_reinstall"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	kb := strings.ToUpper(strings.TrimSpace(req.KB))
	if !kbPattern.MatchString(kb) {
		Error(w, http.StatusBadRequest, "A valid KB number such as KB5005565 is required")
		return
	}
	h.create(w, r, req.HostIDs, store.NewHostCommand{
		Kind: kind, KB: kb, TimeoutSeconds: timeout,
		BlockReinstall: req.BlockReinstall && kind == store.HostCommandUninstallUpdate,
	})
}

type rejectedHost struct {
	HostID        string `json:"host_id"`
	HostName      string `json:"host_name,omitempty"`
	ContainerName string `json:"container_name,omitempty"`
	Reason        string `json:"reason"`
}

// UpdateContainers handles POST /docker/containers/update.
func (h *HostCommandsHandler) UpdateContainers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContainerIDs   []string `json:"container_ids"`
		RemoveOldImage bool     `json:"remove_old_image"`
	}
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	ids := uniqueSorted(req.ContainerIDs)
	if len(ids) == 0 || len(ids) > maxContainerUpdates {
		Error(w, http.StatusBadRequest, "Select between 1 and 100 containers")
		return
	}
	containers, err := h.docker.ContainersByIDs(r.Context(), ids)
	if err != nil {
		h.log.Error("host commands: load containers", "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load the containers")
		return
	}
	created := []map[string]string{}
	rejected := []rejectedHost{}
	if gone := len(ids) - len(containers); gone > 0 {
		rejected = append(rejected, rejectedHost{Reason: fmt.Sprintf("Containers that no longer exist: %d. Reload the page", gone)})
	}
	perHost := map[string]int{}
	for _, c := range containers {
		perHost[c.HostID]++
	}
	hosts := map[string]*models.Host{}
	for _, c := range containers {
		host, ok := hosts[c.HostID]
		if !ok {
			if host, err = h.hosts.GetByID(r.Context(), c.HostID); err != nil {
				h.log.Error("host commands: load host", "host_id", c.HostID, "error", err)
			}
			hosts[c.HostID] = host
		}
		reject := func(reason string) {
			rej := rejectedHost{HostID: c.HostID, ContainerName: c.Name, Reason: reason}
			if host != nil {
				rej.HostName = host.FriendlyName
			}
			rejected = append(rejected, rej)
		}
		if host == nil {
			reject("The host could not be loaded")
			continue
		}
		if !store.ContainerUpdatable(c.UpdateStatus) {
			reject("No update is known for this container")
			continue
		}
		active, err := h.commands.HasActiveContainerUpdate(r.Context(), c.HostID, c.Name)
		if err != nil {
			h.log.Error("host commands: active updates", "host_id", c.HostID, "error", err)
			reject("The command could not be saved")
			continue
		}
		if active {
			reject("This container is already being updated")
			continue
		}
		id, reason := h.start(r, host, store.NewHostCommand{
			Kind: store.HostCommandDockerUpdate, ContainerID: c.ContainerID, ContainerName: c.Name,
			RemoveOldImage: req.RemoveOldImage, TimeoutSeconds: store.ContainerUpdateTimeout(perHost[c.HostID]),
		})
		if reason != "" {
			reject(reason)
			continue
		}
		created = append(created, map[string]string{"id": id, "host_id": host.ID, "host_name": host.FriendlyName, "container_name": c.Name})
	}
	writeCreated(w, created, rejected)
}

// create records the command for every host that can run it and tells their agents. Hosts
// that cannot are reported back instead of failing the others.
func (h *HostCommandsHandler) create(w http.ResponseWriter, r *http.Request, hostIDs []string, c store.NewHostCommand) {
	hostIDs = uniqueSorted(hostIDs)
	if len(hostIDs) == 0 || len(hostIDs) > maxCommandHosts {
		Error(w, http.StatusBadRequest, "Select between 1 and 100 hosts")
		return
	}
	created := []map[string]string{}
	rejected := []rejectedHost{}
	for _, hostID := range hostIDs {
		host, err := h.hosts.GetByID(r.Context(), hostID)
		if err != nil {
			h.log.Error("host commands: load host", "host_id", hostID, "error", err)
			rejected = append(rejected, rejectedHost{HostID: hostID, Reason: "The host could not be loaded"})
			continue
		}
		if host == nil {
			rejected = append(rejected, rejectedHost{HostID: hostID, Reason: "Host not found"})
			continue
		}
		id, reason := h.start(r, host, c)
		if reason != "" {
			rejected = append(rejected, rejectedHost{HostID: hostID, HostName: host.FriendlyName, Reason: reason})
			continue
		}
		created = append(created, map[string]string{"id": id, "host_id": hostID, "host_name": host.FriendlyName})
	}
	writeCreated(w, created, rejected)
}

func writeCreated(w http.ResponseWriter, created []map[string]string, rejected []rejectedHost) {
	status := http.StatusAccepted
	body := map[string]any{"commands": created, "rejected": rejected}
	if len(created) == 0 {
		status = http.StatusConflict
		body["error"] = rejected[0].Reason
	}
	JSON(w, status, body)
}

// start records a command and tells the host's agent. It returns the command's ID, or why
// the host cannot run it.
func (h *HostCommandsHandler) start(r *http.Request, host *models.Host, c store.NewHostCommand) (id, reason string) {
	c.UserID, _ = r.Context().Value(middleware.UserIDKey).(string)
	if c.Kind != store.HostCommandDockerUpdate && c.Kind != store.HostCommandReboot && !store.IsWindowsOSType(host.OSType) {
		return "", "This function is only available on Windows hosts"
	}
	if !h.agents.IsConnected(host.ApiID) {
		return "", "The host is offline"
	}
	id, err := h.commands.Create(r.Context(), host.ID, c)
	if err != nil {
		h.log.Error("host commands: create", "host_id", host.ID, "kind", c.Kind, "error", err)
		return "", "The command could not be saved"
	}
	h.recordAudit(r, "host_command_"+c.Kind, c, id, host)
	// Only the ID travels over the WebSocket. The agent fetches the command itself, which
	// also stops a message delivered twice from running it twice.
	if err := h.agents.SendJSON(host.ApiID, map[string]string{"type": "run_command", "command_id": id}); err != nil {
		h.log.Warn("host commands: agent not reached", "host_id", host.ID, "command_id", id, "error", err)
		if err := h.commands.FailPending(r.Context(), id, "The agent could not be reached"); err != nil {
			h.log.Error("host commands: mark undelivered", "command_id", id, "error", err)
		}
		return "", "The agent could not be reached"
	}
	return id, ""
}

func (h *HostCommandsHandler) notifyAutoUpdateFailed(r *http.Request, host *models.Host, c *db.HostCommand) {
	if h.notify == nil || h.db == nil {
		return
	}
	reason := ""
	if c.ErrorMessage != nil {
		reason = *c.ErrorMessage
	}
	h.notify.EmitEvent(r.Context(), h.db.DB(r.Context()), hostctx.TenantHostKey(r.Context()), notifications.Event{
		Type:          "container_auto_update_failed",
		Severity:      "error",
		Title:         fmt.Sprintf("Automatic update failed: %s", c.ContainerName),
		Message:       fmt.Sprintf("The automatic update of container \"%s\" on host \"%s\" failed: %s", c.ContainerName, host.FriendlyName, reason),
		ReferenceType: "host",
		ReferenceID:   host.ID,
		Metadata:      map[string]any{"host_id": host.ID, "host_name": host.FriendlyName, "container_name": c.ContainerName},
	})
}

func (h *HostCommandsHandler) recordAudit(r *http.Request, event string, c store.NewHostCommand, id string, host *models.Host) {
	meta := map[string]any{"command_id": id, "host_id": host.ID, "host_name": host.FriendlyName}
	if c.KB != "" {
		meta["kb"] = c.KB
		meta["block_reinstall"] = c.BlockReinstall
	}
	if c.ContainerID != "" {
		meta["container_id"] = c.ContainerID
		meta["container_name"] = c.ContainerName
		meta["remove_old_image"] = c.RemoveOldImage
	}
	if c.Script != "" {
		// The script may hold secrets, so the log only identifies it.
		sum := sha256.Sum256([]byte(c.Script))
		meta["script_sha256"] = hex.EncodeToString(sum[:])
	}
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("host commands: audit", "command_id", id, "error", err)
	}
}

// List handles GET /host-commands.
func (h *HostCommandsHandler) List(w http.ResponseWriter, r *http.Request) {
	limit := min(parseIntQuery(r, "limit", 25), maxListedCommands)
	rows, err := h.commands.List(r.Context(), r.URL.Query().Get("host_id"), safeconv.ClampToInt32(limit))
	if err != nil {
		h.log.Error("host commands: list", "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load commands")
		return
	}
	out := make([]map[string]any, len(rows))
	for i, c := range rows {
		out[i] = map[string]any{
			"id": c.ID, "host_id": c.HostID, "host_name": c.HostName, "kind": c.Kind, "status": c.Status,
			"kb": c.Kb, "block_reinstall": c.BlockReinstall, "container_name": c.ContainerName, "exit_code": c.ExitCode,
			"error_message": c.ErrorMessage, "reboot_required": c.RebootRequired, "triggered_by": c.TriggeredBy,
			"created_at": pgTimeToISOPtr(c.CreatedAt), "started_at": pgTimeToISOPtr(c.StartedAt), "completed_at": pgTimeToISOPtr(c.CompletedAt),
		}
	}
	JSON(w, http.StatusOK, map[string]any{"commands": out})
}

// Get handles GET /host-commands/{id}. A script, what it printed and the log lines of a
// failed container may hold secrets, so only roles that may start such a command see them.
func (h *HostCommandsHandler) Get(w http.ResponseWriter, r *http.Request) {
	row, ok := h.load(w, r)
	if !ok {
		return
	}
	c := row.HostCommand
	out := map[string]any{
		"id": c.ID, "host_id": c.HostID, "host_name": row.HostName, "kind": c.Kind, "status": c.Status,
		"kb": c.Kb, "block_reinstall": c.BlockReinstall, "container_name": c.ContainerName, "timeout_seconds": c.TimeoutSeconds, "delay_seconds": c.DelaySeconds,
		"script": c.Script, "output": c.Output, "output_hidden": false,
		"exit_code": c.ExitCode, "error_message": c.ErrorMessage, "reboot_required": c.RebootRequired, "triggered_by": row.TriggeredBy,
		"created_at": pgTimeToISOPtr(c.CreatedAt), "started_at": pgTimeToISOPtr(c.StartedAt), "completed_at": pgTimeToISOPtr(c.CompletedAt),
	}
	if (c.Kind == store.HostCommandPowerShell || store.IsContainerUpdate(c.Kind)) && !h.mayUse(r, c.Kind) {
		out["script"], out["output"], out["output_hidden"] = "", "", true
	}
	JSON(w, http.StatusOK, out)
}

func (h *HostCommandsHandler) load(w http.ResponseWriter, r *http.Request) (*db.GetHostCommandRow, bool) {
	row, err := h.commands.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.log.Error("host commands: get", "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load the command")
		return nil, false
	}
	if row == nil {
		Error(w, http.StatusNotFound, "Command not found")
		return nil, false
	}
	return row, true
}

// Cancel handles POST /host-commands/{id}/cancel.
func (h *HostCommandsHandler) Cancel(w http.ResponseWriter, r *http.Request) {
	row, ok := h.load(w, r)
	if !ok {
		return
	}
	c := row.HostCommand
	if !h.mayUse(r, c.Kind) {
		Error(w, http.StatusForbidden, "Insufficient permissions")
		return
	}
	cancelled, err := h.commands.CancelPending(r.Context(), c.ID)
	if err != nil {
		h.log.Error("host commands: cancel", "command_id", c.ID, "error", err)
		Error(w, http.StatusInternalServerError, "Failed to cancel the command")
		return
	}
	if !cancelled {
		switch {
		case c.Status != store.HostCommandPending && c.Status != store.HostCommandRunning:
			Error(w, http.StatusConflict, "The command has already ended")
			return
		case store.IsContainerUpdate(c.Kind):
			Error(w, http.StatusConflict, "The update is already running, so it cannot be stopped safely")
			return
		case c.Kind != store.HostCommandPowerShell:
			Error(w, http.StatusConflict, "The host is already carrying this out, so it cannot be stopped safely")
			return
		}
		if err := h.agents.SendJSON(row.ApiID, map[string]string{"type": "command_stop", "command_id": c.ID}); err != nil {
			Error(w, http.StatusConflict, "The host is offline")
			return
		}
	}
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	if err := h.audit.Record(r.Context(), newAuditEntry(r, "host_command_cancelled", actor, "", true, map[string]any{"command_id": c.ID, "host_id": c.HostID, "kind": c.Kind})); err != nil {
		h.log.Error("host commands: audit", "command_id", c.ID, "error", err)
	}
	JSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

// InstalledUpdates handles GET /hosts/{hostId}/installed-updates.
func (h *HostCommandsHandler) InstalledUpdates(w http.ResponseWriter, r *http.Request) {
	host, ok := loadHost(w, r, h.hosts, chi.URLParam(r, "hostId"))
	if !ok {
		return
	}
	installed, blocked, err := h.commands.InstalledUpdates(r.Context(), host.ID)
	if err != nil {
		h.log.Error("host commands: installed updates", "host_id", host.ID, "error", err)
		Error(w, http.StatusInternalServerError, "Failed to load installed updates")
		return
	}
	updates := make([]map[string]any, len(installed))
	for i, u := range installed {
		updates[i] = map[string]any{"package_id": u.PackageID, "kb": u.Kb, "is_security_update": u.IsSecurityUpdate, "installed_at": installDate(u.InstalledAt)}
	}
	blockedOut := make([]map[string]any, len(blocked))
	for i, b := range blocked {
		blockedOut[i] = map[string]any{"kb": b.Kb, "blocked_at": pgTimeToISOPtr(b.CreatedAt)}
	}
	JSON(w, http.StatusOK, map[string]any{"updates": updates, "blocked": blockedOut})
}

// AgentClaim handles POST /agent-commands/{id}/claim (API key auth). A command is handed
// out once, and only to the host it was created for.
func (h *HostCommandsHandler) AgentClaim(w http.ResponseWriter, r *http.Request) {
	host, ok := authenticateAgentRequest(w, r, h.hosts)
	if !ok {
		return
	}
	c, err := h.commands.Claim(r.Context(), chi.URLParam(r, "id"), host.ID)
	if errors.Is(err, store.ErrHostCommandNotActive) {
		Error(w, http.StatusConflict, "The command is not pending")
		return
	}
	if err != nil {
		h.log.Error("host commands: claim", "host_id", host.ID, "error", err)
		Error(w, http.StatusInternalServerError, "Failed to claim the command")
		return
	}
	JSON(w, http.StatusOK, map[string]any{
		"id": c.ID, "kind": c.Kind, "script": c.Script, "kb": c.Kb, "block_reinstall": c.BlockReinstall, "container_id": c.ContainerID,
		"remove_old_image": c.RemoveOldImage, "skip_image_id": c.SkipImageID, "timeout_seconds": c.TimeoutSeconds, "delay_seconds": c.DelaySeconds,
	})
}

// AgentOutput handles POST /agent-commands/{id}/output (API key auth).
func (h *HostCommandsHandler) AgentOutput(w http.ResponseWriter, r *http.Request) {
	host, ok := authenticateAgentRequest(w, r, h.hosts)
	if !ok {
		return
	}
	var body struct {
		Stage          string `json:"stage"`
		Output         string `json:"output"`
		ErrorMessage   string `json:"error_message"`
		ExitCode       *int64 `json:"exit_code"`
		RebootRequired *bool  `json:"reboot_required"`
		FailedImageID  string `json:"failed_image_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		Error(w, http.StatusBadRequest, "Invalid JSON")
		return
	}
	id := chi.URLParam(r, "id")
	var err error
	switch body.Stage {
	case "progress":
		err = h.commands.AppendOutput(r.Context(), id, host.ID, body.Output)
	case store.HostCommandCompleted, store.HostCommandFailed, store.HostCommandCancelled:
		var c *db.HostCommand
		c, err = h.commands.Finish(r.Context(), id, host.ID, store.HostCommandResult{
			Status: body.Stage, Output: body.Output, ErrorMessage: body.ErrorMessage, ExitCode: body.ExitCode, RebootRequired: body.RebootRequired,
			FailedImageID: body.FailedImageID,
		})
		if err == nil && c.Kind == store.HostCommandDockerAutoUpdate && c.Status == store.HostCommandFailed {
			h.notifyAutoUpdateFailed(r, host, c)
		}
	default:
		Error(w, http.StatusBadRequest, "Invalid stage")
		return
	}
	// A repeated final report is normal: the agent retries when it missed the first answer.
	if err != nil && !errors.Is(err, store.ErrHostCommandNotActive) {
		h.log.Error("host commands: save output", "command_id", truncateForLog(id, 64), "error", err)
		Error(w, http.StatusInternalServerError, "Failed to save the command output")
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
