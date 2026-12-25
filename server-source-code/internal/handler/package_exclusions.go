package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxExclusionName     = 100
	maxExclusionPatterns = 100
)

// PackageExclusionsHandler manages the rules that keep packages from being updated by patch runs.
type PackageExclusionsHandler struct {
	db    database.DBProvider
	audit *store.AuditLogsStore
	log   *slog.Logger
}

// NewPackageExclusionsHandler creates the handler.
func NewPackageExclusionsHandler(db database.DBProvider, audit *store.AuditLogsStore, log *slog.Logger) *PackageExclusionsHandler {
	return &PackageExclusionsHandler{db: db, audit: audit, log: log}
}

type packageExclusionRequest struct {
	Name         string   `json:"name"`
	Patterns     []string `json:"patterns"`
	AllHosts     bool     `json:"all_hosts"`
	HostIDs      []string `json:"host_ids"`
	HostGroupIDs []string `json:"host_group_ids"`
}

// validate cleans the request up and returns what is wrong with it, or "".
func (req *packageExclusionRequest) validate() string {
	req.Name = strings.TrimSpace(req.Name)
	for i, p := range req.Patterns {
		req.Patterns[i] = strings.TrimSpace(p)
	}
	req.Patterns = uniqueSorted(req.Patterns)
	req.HostIDs = uniqueSorted(req.HostIDs)
	req.HostGroupIDs = uniqueSorted(req.HostGroupIDs)
	if req.AllHosts {
		req.HostIDs, req.HostGroupIDs = []string{}, []string{}
	}
	switch {
	case req.Name == "" || utf8.RuneCountInString(req.Name) > maxExclusionName:
		return "The name must have between 1 and 100 characters"
	case len(req.Patterns) == 0:
		return "Enter at least one package"
	case len(req.Patterns) > maxExclusionPatterns:
		return "Enter at most 100 packages"
	case !req.AllHosts && len(req.HostIDs)+len(req.HostGroupIDs) == 0:
		return "Select at least one host or host group"
	case len(req.HostIDs)+len(req.HostGroupIDs) > maxScheduleTargets:
		return "Too many hosts and host groups selected"
	}
	for _, p := range req.Patterns {
		if !store.ValidPackagePattern(p) {
			return "Not a package name: " + p
		}
	}
	return ""
}

func packageExclusionResponse(e db.PackageExclusion) map[string]any {
	return map[string]any{
		"id": e.ID, "name": e.Name, "patterns": e.Patterns, "all_hosts": e.AllHosts,
		"host_ids": e.HostIds, "host_group_ids": e.HostGroupIds, "updated_at": pgTimeToISOPtr(e.UpdatedAt),
	}
}

// List handles GET /patching/exclusions.
func (h *PackageExclusionsHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.DB(r.Context()).Queries.ListPackageExclusions(r.Context())
	if err != nil {
		h.fail(w, "list", err)
		return
	}
	out := make([]map[string]any, len(rows))
	for i, e := range rows {
		out[i] = packageExclusionResponse(e)
	}
	JSON(w, http.StatusOK, map[string]any{"exclusions": out})
}

// Create handles POST /patching/exclusions.
func (h *PackageExclusionsHandler) Create(w http.ResponseWriter, r *http.Request) {
	req, ok := h.read(w, r)
	if !ok {
		return
	}
	e, err := h.db.DB(r.Context()).Queries.CreatePackageExclusion(r.Context(), db.CreatePackageExclusionParams{
		ID: uuid.New().String(), Name: req.Name, Patterns: req.Patterns, AllHosts: req.AllHosts, HostIds: req.HostIDs, HostGroupIds: req.HostGroupIDs,
	})
	if err != nil {
		h.fail(w, "create", err)
		return
	}
	h.recordAudit(r, "package_exclusion_created", e)
	JSON(w, http.StatusCreated, packageExclusionResponse(e))
}

// Update handles PUT /patching/exclusions/{id}.
func (h *PackageExclusionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	req, ok := h.read(w, r)
	if !ok {
		return
	}
	e, err := h.db.DB(r.Context()).Queries.UpdatePackageExclusion(r.Context(), db.UpdatePackageExclusionParams{
		ID: chi.URLParam(r, "id"), Name: req.Name, Patterns: req.Patterns, AllHosts: req.AllHosts, HostIds: req.HostIDs, HostGroupIds: req.HostGroupIDs,
	})
	if err != nil {
		h.fail(w, "update", err)
		return
	}
	h.recordAudit(r, "package_exclusion_updated", e)
	JSON(w, http.StatusOK, packageExclusionResponse(e))
}

// Delete handles DELETE /patching/exclusions/{id}.
func (h *PackageExclusionsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	e, err := q.GetPackageExclusion(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load", err)
		return
	}
	if _, err := q.DeletePackageExclusion(r.Context(), e.ID); err != nil {
		h.fail(w, "delete", err)
		return
	}
	h.recordAudit(r, "package_exclusion_deleted", e)
	w.WriteHeader(http.StatusNoContent)
}

func (h *PackageExclusionsHandler) read(w http.ResponseWriter, r *http.Request) (req packageExclusionRequest, ok bool) {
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

func (h *PackageExclusionsHandler) fail(w http.ResponseWriter, action string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		Error(w, http.StatusNotFound, "Exclusion not found")
		return
	}
	h.log.Error("package exclusions: "+action, "error", err)
	Error(w, http.StatusInternalServerError, "The exclusion could not be processed")
}

func (h *PackageExclusionsHandler) recordAudit(r *http.Request, event string, e db.PackageExclusion) {
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	meta := map[string]any{"exclusion_id": e.ID, "name": e.Name, "patterns": e.Patterns, "all_hosts": e.AllHosts, "host_ids": e.HostIds, "host_group_ids": e.HostGroupIds}
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("package exclusions: audit", "exclusion_id", e.ID, "error", err)
	}
}
