package store

import (
	"context"
	"strconv"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/jackc/pgx/v5/pgtype"
)

// InventoryStore reads the software installed across all hosts.
type InventoryStore struct {
	db database.DBProvider
}

// NewInventoryStore creates a new inventory store.
func NewInventoryStore(db database.DBProvider) *InventoryStore {
	return &InventoryStore{db: db}
}

// InventoryFilters narrow the inventory. Zero values do not filter.
type InventoryFilters struct {
	Search   string
	HostID   string
	Platform string // "windows", "linux" or "freebsd"
	Outdated bool
}

// InventoryItem is one program on one host.
type InventoryItem struct {
	PackageID        string
	Name             string
	Description      *string
	Version          string
	AvailableVersion *string
	NeedsUpdate      bool
	IsSecurityUpdate bool
	InstalledAt      pgtype.Timestamp
	Publisher        *string
	HostID           string
	HostName         string
	OSType           string
	Repository       *string
	LastChecked      pgtype.Timestamp
}

// inventorySortColumn whitelists what may be interpolated into ORDER BY.
var inventorySortColumn = map[string]string{
	"name":        "p.name",
	"version":     "hp.current_version",
	"publisher":   "hp.publisher",
	"installedAt": "hp.installed_at",
	"host":        "h.friendly_name",
	"status":      "(hp.needs_update::int + (hp.needs_update AND hp.is_security_update)::int)",
}

const inventoryFrom = ` FROM host_packages hp
JOIN packages p ON p.id = hp.package_id
JOIN hosts h ON h.id = hp.host_id
LEFT JOIN repositories r ON r.id = hp.source_repository_id`

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// notWindowsUpdate leaves Windows updates out: they are not programs, and have their own pages.
const notWindowsUpdate = "p.category IS DISTINCT FROM 'Windows Update'"

// platformCondition uses the same tests as the frontend's host platform helpers.
func platformCondition(platform string) string {
	switch platform {
	case "windows":
		return " AND h.os_type ILIKE '%windows%'"
	case "freebsd":
		return " AND h.os_type ~* '(freebsd|pfsense)'"
	case "linux":
		return " AND h.os_type !~* '(windows|freebsd|pfsense)'"
	}
	return ""
}

func inventoryWhere(f InventoryFilters) (string, []any) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	where := " WHERE " + notWindowsUpdate
	if f.Search != "" {
		p := arg("%" + likeEscaper.Replace(f.Search) + "%")
		where += " AND (p.name ILIKE " + p + " OR hp.publisher ILIKE " + p + " OR hp.current_version ILIKE " + p + " OR h.friendly_name ILIKE " + p + " OR h.hostname ILIKE " + p + ")"
	}
	if f.HostID != "" {
		where += " AND hp.host_id = " + arg(f.HostID)
	}
	where += platformCondition(f.Platform)
	if f.Outdated {
		where += " AND hp.needs_update"
	}
	return where, args
}

func inventoryOrder(sortKey string, desc bool) string {
	col, ok := inventorySortColumn[sortKey]
	if !ok {
		col = inventorySortColumn["name"]
	}
	dir := " ASC"
	if desc {
		dir = " DESC"
	}
	return " ORDER BY " + col + dir + " NULLS LAST, p.name, h.friendly_name, hp.id"
}

// List returns one page of the inventory. A limit of 0 returns every match.
func (s *InventoryStore) List(ctx context.Context, f InventoryFilters, sortKey string, desc bool, limit, offset int) ([]InventoryItem, error) {
	where, args := inventoryWhere(f)
	sql := `SELECT p.id, p.name, p.description, hp.current_version, hp.available_version, hp.needs_update,
       hp.is_security_update, hp.installed_at, hp.publisher, h.id, h.friendly_name, h.os_type, r.name, hp.last_checked` +
		inventoryFrom + where + inventoryOrder(sortKey, desc)
	if limit > 0 {
		args = append(args, limit, offset)
		sql += " LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))
	}
	rows, err := s.db.DB(ctx).Raw(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []InventoryItem{}
	for rows.Next() {
		var i InventoryItem
		if err := rows.Scan(&i.PackageID, &i.Name, &i.Description, &i.Version, &i.AvailableVersion, &i.NeedsUpdate,
			&i.IsSecurityUpdate, &i.InstalledAt, &i.Publisher, &i.HostID, &i.HostName, &i.OSType, &i.Repository, &i.LastChecked); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

// InventoryTotals counts everything that matches a filter.
type InventoryTotals struct {
	Installations int64
	Programs      int64
	Hosts         int64
	Outdated      int64
}

// Totals counts the matches of a filter over all pages.
func (s *InventoryStore) Totals(ctx context.Context, f InventoryFilters) (InventoryTotals, error) {
	where, args := inventoryWhere(f)
	var t InventoryTotals
	err := s.db.DB(ctx).RawQueryRow(ctx, `SELECT COUNT(*), COUNT(DISTINCT hp.package_id), COUNT(DISTINCT hp.host_id), COUNT(*) FILTER (WHERE hp.needs_update)`+
		inventoryFrom+where, args...).Scan(&t.Installations, &t.Programs, &t.Hosts, &t.Outdated)
	return t, err
}
