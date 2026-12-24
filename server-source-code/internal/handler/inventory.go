package handler

import (
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxInventoryPageSize = 200

// InventoryHandler serves the software inventory of all hosts.
type InventoryHandler struct {
	inventory *store.InventoryStore
}

// NewInventoryHandler creates a new inventory handler.
func NewInventoryHandler(inventory *store.InventoryStore) *InventoryHandler {
	return &InventoryHandler{inventory: inventory}
}

func inventoryQuery(r *http.Request) (f store.InventoryFilters, sortKey string, desc bool) {
	q := r.URL.Query()
	return store.InventoryFilters{
		Search:   strings.ToValidUTF8(strings.ReplaceAll(strings.TrimSpace(q.Get("search")), "\x00", ""), ""),
		HostID:   q.Get("host"),
		Platform: q.Get("platform"),
		Outdated: q.Get("outdated") == "true",
	}, q.Get("sort"), strings.EqualFold(q.Get("dir"), "desc")
}

// List handles GET /inventory.
func (h *InventoryHandler) List(w http.ResponseWriter, r *http.Request) {
	f, sortKey, desc := inventoryQuery(r)
	limit := min(parseIntQuery(r, "limit", 50), maxInventoryPageSize)
	page := parseIntQuery(r, "page", 1)
	totals, err := h.inventory.Totals(r.Context(), f)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to load the inventory")
		return
	}
	items, err := h.inventory.List(r.Context(), f, sortKey, desc, limit, (page-1)*limit)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to load the inventory")
		return
	}
	data := make([]map[string]any, len(items))
	for i, it := range items {
		data[i] = map[string]any{
			"package_id":         it.PackageID,
			"name":               it.Name,
			"description":        it.Description,
			"version":            it.Version,
			"available_version":  it.AvailableVersion,
			"needs_update":       it.NeedsUpdate,
			"is_security_update": it.IsSecurityUpdate,
			"installed_at":       installDate(it.InstalledAt),
			"publisher":          it.Publisher,
			"host_id":            it.HostID,
			"host_name":          it.HostName,
			"os_type":            it.OSType,
			"repository":         it.Repository,
			"last_checked":       pgTimeToISOPtr(it.LastChecked),
		}
	}
	JSON(w, http.StatusOK, map[string]any{
		"items": data,
		"page":  page,
		"limit": limit,
		"total": totals.Installations,
		"totals": map[string]int64{
			"installations": totals.Installations,
			"programs":      totals.Programs,
			"hosts":         totals.Hosts,
			"outdated":      totals.Outdated,
		},
	})
}

// Hosts handles GET /inventory/hosts.
func (h *InventoryHandler) Hosts(w http.ResponseWriter, r *http.Request) {
	f, sortKey, desc := inventoryQuery(r)
	limit := min(parseIntQuery(r, "limit", 50), maxInventoryPageSize)
	page := parseIntQuery(r, "page", 1)
	hosts, total, err := h.inventory.Hosts(r.Context(), f.Search, f.Platform, sortKey, desc, limit, (page-1)*limit)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to load the hosts")
		return
	}
	data := make([]map[string]any, len(hosts))
	for i, it := range hosts {
		data[i] = map[string]any{
			"id":            it.ID,
			"friendly_name": it.Name,
			"hostname":      it.Hostname,
			"os_type":       it.OSType,
			"os_version":    it.OSVersion,
			"architecture":  it.Architecture,
			"cpu_model":     it.CPUModel,
			"cpu_cores":     it.CPUCores,
			"ram_installed": it.RAMInstalled,
			"ip":            it.IP,
			"mac_address":   it.MAC,
			"programs":      it.Programs,
			"outdated":      it.Outdated,
			"status":        it.Status,
			"last_update":   pgTimeToISOPtr(it.LastUpdate),
		}
	}
	JSON(w, http.StatusOK, map[string]any{"items": data, "page": page, "limit": limit, "total": total})
}

// Export handles GET /inventory/export and returns every match as CSV.
func (h *InventoryHandler) Export(w http.ResponseWriter, r *http.Request) {
	f, sortKey, desc := inventoryQuery(r)
	items, err := h.inventory.List(r.Context(), f, sortKey, desc, 0, 0)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to load the inventory")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="patchmon-inventory-`+time.Now().UTC().Format(time.DateOnly)+`.csv"`)
	// Excel reads a CSV without a BOM in the system's ANSI code page.
	_, _ = w.Write([]byte("\ufeff"))
	c := csv.NewWriter(w)
	_ = c.Write([]string{"Name", "Version", "Publisher", "Installed at", "Host", "Operating system", "Source", "Available version", "Needs update", "Security update"})
	for _, it := range items {
		row := []string{it.Name, it.Version, deref(it.Publisher), deref(installDate(it.InstalledAt)), it.HostName, it.OSType, deref(it.Repository), deref(it.AvailableVersion), yesNo(it.NeedsUpdate), yesNo(it.NeedsUpdate && it.IsSecurityUpdate)}
		for i := range row {
			row[i] = csvCell(row[i])
		}
		_ = c.Write(row)
	}
	c.Flush()
}

// csvCell stops a spreadsheet from running a value that a host reported as a formula.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// installDate returns only the day where the host recorded no time of day, so that the
// browser does not shift it into another day when converting to local time.
func installDate(t pgtype.Timestamp) *string {
	if !t.Valid {
		return nil
	}
	utc := t.Time.UTC()
	s := utc.Format(time.RFC3339)
	if utc.Equal(utc.Truncate(24 * time.Hour)) {
		s = utc.Format(time.DateOnly)
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
