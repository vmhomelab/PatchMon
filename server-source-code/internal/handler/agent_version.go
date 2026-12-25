package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
)

// AgentVersionHandler handles agent version routes.
//
// Version sources:
//   - currentVersion:  the Linux agent binary this server ships on disk. This is
//     also what the server will hand to Windows/FreeBSD/Darwin agents (all
//     platform binaries are built from the same commit), so it is the
//     authoritative "latest the agent can receive from this server".
//   - upstreamVersion: the newest published release, used as an "is there a
//     newer release than this server has" signal for the admin UI. It is NOT
//     the agent's update target: agents only get the binaries of this server.
type AgentVersionHandler struct {
	agentsDir string
	log       *slog.Logger
	// Cached values (in-memory, same as Node agentVersionService)
	currentVersion  string
	upstreamVersion string
	lastChecked     *time.Time
}

// NewAgentVersionHandler creates a new agent version handler.
func NewAgentVersionHandler(log *slog.Logger) *AgentVersionHandler {
	agentsDir := os.Getenv("AGENT_BINARIES_DIR")
	if agentsDir == "" {
		agentsDir = os.Getenv("AGENTS_DIR")
	}
	if agentsDir == "" {
		agentsDir = "agents"
	}
	return &AgentVersionHandler{agentsDir: agentsDir, log: log}
}

// getCurrentAgentVersion returns the version of the Linux agent binary bundled
// for the server's own architecture. Detection lives in util so this and the
// agent-facing /hosts/agent/version endpoint cannot drift apart.
func (h *AgentVersionHandler) getCurrentAgentVersion(ctx context.Context) string {
	version := util.GetCurrentAgentVersionFromBinary(ctx, h.agentsDir)
	if version == "" {
		h.log.Debug("agent version: could not determine bundled agent version", "dir", h.agentsDir)
		return ""
	}
	h.log.Info("agent version: current from binary", "version", version)
	return version
}

// GetVersionInfo returns:
//   - currentVersion: the agent version this server has bundled on disk.
//   - latestVersion:  what the agent should consider "latest" — the bundled
//     binary version. It is never the published release: agents can
//     only get what this server has.
//   - upstreamVersion: newest published release (when it can be looked up),
//     for the admin UI to flag "your Patchhaven server is out of date".
//   - hasUpdate / updateStatus: whether the server itself is behind upstream.
func (h *AgentVersionHandler) GetVersionInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Lazy-load current version from binary if not yet cached
	if h.currentVersion == "" {
		h.currentVersion = h.getCurrentAgentVersion(ctx)
	}

	// Published release - refresh if stale or never checked.
	noRelease := false
	now := time.Now()
	if h.upstreamVersion == "" || h.lastChecked == nil || now.Sub(*h.lastChecked) > 5*time.Minute {
		v, err := util.LatestReleaseVersion(ctx)
		switch {
		case err == nil:
			h.upstreamVersion = v
			h.lastChecked = &now
		case errors.Is(err, util.ErrNoRelease):
			noRelease = true
			h.upstreamVersion = ""
			h.lastChecked = &now
		default:
			h.log.Warn("agent version: release lookup failed, falling back to bundled binary version", "error", err)
		}
	}

	// latestVersion returned to agents is always the bundled binary — never the
	// published release, which this server may not have yet.
	latestVersion := h.currentVersion

	// Server-vs-upstream staleness, for the admin UI.
	var hasUpdate bool
	var updateStatus string
	switch {
	case h.currentVersion != "" && h.upstreamVersion != "":
		cmp := util.CompareVersions(h.currentVersion, h.upstreamVersion)
		switch {
		case cmp < 0:
			hasUpdate = true
			updateStatus = "update-available"
		case cmp > 0:
			updateStatus = "newer-version"
		default:
			updateStatus = "up-to-date"
		}
	case h.upstreamVersion != "" && h.currentVersion == "":
		hasUpdate = true
		updateStatus = "no-agent"
	case h.currentVersion != "" && noRelease:
		updateStatus = "no-release"
	case h.currentVersion != "" && h.upstreamVersion == "":
		// "github-unavailable" is kept for wire compat with the shipped frontend
		// bundle (AgentManagementTab.jsx keys on this exact string). It no longer
		// reflects the true source, but the user-facing semantics —
		// "we can't compare to upstream right now" — still hold.
		updateStatus = "github-unavailable"
	default:
		updateStatus = "no-data"
	}

	resp := map[string]interface{}{
		"currentVersion":         h.currentVersion,
		"latestVersion":          latestVersion,
		"upstreamVersion":        h.upstreamVersion,
		"hasUpdate":              hasUpdate,
		"updateStatus":           updateStatus,
		"lastChecked":            h.lastChecked,
		"supportedArchitectures": util.SupportedAgentTargets(),
		"status":                 "ready",
	}
	if latestVersion == "" {
		resp["status"] = "no-version"
	}
	JSON(w, http.StatusOK, resp)
}

// RefreshCurrentVersion re-runs binary version detection.
func (h *AgentVersionHandler) RefreshCurrentVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := h.getCurrentAgentVersion(ctx)
	h.currentVersion = v
	var msg string
	if v != "" {
		msg = fmt.Sprintf("Current version refreshed: %s", v)
	} else {
		msg = "No agent binary found"
	}
	JSON(w, http.StatusOK, map[string]interface{}{
		"success":        v != "",
		"currentVersion": v,
		"message":        msg,
	})
}

// ServeAgentDownload handles GET /api/v1/agent/download?arch=X&os=Y for authenticated users.
// Serves the agent binary. Requires session auth (route is under auth middleware).
func (h *AgentVersionHandler) ServeAgentDownload(w http.ResponseWriter, r *http.Request) {
	architecture := r.URL.Query().Get("arch")
	if architecture == "" {
		architecture = "amd64"
	}
	osParam := r.URL.Query().Get("os")
	if osParam == "" {
		osParam = "linux"
	}
	validOss := map[string]bool{"linux": true, "freebsd": true, "windows": true}
	if !validOss[osParam] {
		JSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid os. Must be one of: linux, freebsd, windows"})
		return
	}
	binaryName, supported := util.AgentBinaryName(osParam, architecture)
	if !supported {
		JSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("Invalid architecture for %s. Must be one of: %s",
				osParam, strings.Join(util.SupportedAgentArches(osParam), ", ")),
		})
		return
	}
	binaryPath, err := util.SafePathUnderBase(h.agentsDir, binaryName)
	if err != nil {
		h.log.Warn("agent binary path validation failed", "name", binaryName, "error", err)
		JSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("Agent binary not found for %s/%s.", osParam, architecture),
		})
		return
	}
	info, err := os.Stat(binaryPath)
	if err != nil || info.IsDir() {
		h.log.Warn("agent binary not found for user download", "path", binaryPath, "error", err)
		JSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("Agent binary not found for %s/%s.", osParam, architecture),
		})
		return
	}
	f, err := os.Open(binaryPath)
	if err != nil {
		h.log.Error("failed to open agent binary", "path", binaryPath, "error", err)
		JSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to serve agent binary"})
		return
	}
	defer func() { _ = f.Close() }()
	serveAgentBinary(w, r, binaryPath, info, f)
}

// CheckForUpdates refreshes the published version and reports whether
// this server's bundled binary is behind upstream. Agents get the bundled
// binary regardless, so `latestVersion` in the response is always the bundled
// version (what the agent will receive on download).
func (h *AgentVersionHandler) CheckForUpdates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := util.LatestReleaseVersion(ctx)
	now := time.Now()
	if err != nil {
		if errors.Is(err, util.ErrNoRelease) {
			h.upstreamVersion = ""
			h.lastChecked = &now
		} else {
			h.log.Warn("agent version: release lookup failed", "error", err)
		}
		JSON(w, http.StatusOK, map[string]interface{}{
			"latestVersion":   h.currentVersion,
			"upstreamVersion": h.upstreamVersion,
			"currentVersion":  h.currentVersion,
			"hasUpdate":       false,
			"lastChecked":     h.lastChecked,
		})
		return
	}
	h.upstreamVersion = v
	h.lastChecked = &now
	hasUpdate := h.currentVersion != "" && util.CompareVersions(h.currentVersion, v) < 0
	JSON(w, http.StatusOK, map[string]interface{}{
		"latestVersion":   h.currentVersion,
		"upstreamVersion": v,
		"currentVersion":  h.currentVersion,
		"hasUpdate":       hasUpdate,
		"lastChecked":     now,
	})
}
