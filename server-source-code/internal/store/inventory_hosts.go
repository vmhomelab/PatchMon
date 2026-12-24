package store

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

// InventoryHost is the hardware, system and network summary of one host.
type InventoryHost struct {
	ID           string
	Name         string
	Hostname     *string
	OSType       string
	OSVersion    string
	Architecture *string
	CPUModel     *string
	CPUCores     *int32
	RAMInstalled *float64
	IP           *string
	MAC          *string
	Programs     int64
	Outdated     int64
	Status       string
	LastUpdate   pgtype.Timestamp
}

// inventoryHostSortColumn whitelists what may be interpolated into ORDER BY.
var inventoryHostSortColumn = map[string]string{
	"name":       "h.friendly_name",
	"os":         "h.os_type",
	"cpu":        "h.cpu_cores",
	"ram":        "h.ram_installed",
	"programs":   "programs",
	"lastUpdate": "h.last_update",
}

// inventoryHostMAC picks the MAC of the interface that the shown IP belongs to: the primary
// interface if one is set, else the one that holds the IP. Without either it stays empty,
// since any other pick could be a bridge or a container interface.
const inventoryHostMAC = `(SELECT i->>'macAddress'
   FROM jsonb_array_elements(CASE WHEN jsonb_typeof(h.network_interfaces) = 'array' THEN h.network_interfaces ELSE '[]' END) i
  WHERE i->>'macAddress' <> ''
    AND (i->>'name' = h.primary_interface OR i->'addresses' @> jsonb_build_array(jsonb_build_object('address', h.ip)))
  ORDER BY (i->>'name' = h.primary_interface) DESC NULLS LAST LIMIT 1)`

func inventoryHostWhere(search, platform string) (string, []any) {
	var args []any
	where := " WHERE true" + platformCondition(platform)
	if search != "" {
		like := func(s string) string {
			args = append(args, "%"+likeEscaper.Replace(s)+"%")
			return "$" + strconv.Itoa(len(args))
		}
		p := like(search)
		// Windows writes a MAC with dashes, the agent reports it with colons.
		mac := like(strings.ReplaceAll(search, "-", ":"))
		where += " AND (h.friendly_name ILIKE " + p + " OR h.hostname ILIKE " + p + " OR h.ip ILIKE " + p +
			" OR concat_ws(' ', h.os_type, h.os_version) ILIKE " + p + " OR h.cpu_model ILIKE " + p +
			" OR EXISTS (SELECT 1 FROM jsonb_path_query(h.network_interfaces, '$[*].addresses[*].address') a WHERE a #>> '{}' ILIKE " + p + ")" +
			" OR EXISTS (SELECT 1 FROM jsonb_path_query(h.network_interfaces, '$[*].macAddress') m WHERE m #>> '{}' ILIKE " + mac + "))"
	}
	return where, args
}

// Hosts returns one page of the hosts and the number of all matches.
func (s *InventoryStore) Hosts(ctx context.Context, search, platform, sortKey string, desc bool, limit, offset int) ([]InventoryHost, int64, error) {
	where, args := inventoryHostWhere(search, platform)
	d := s.db.DB(ctx)
	var total int64
	if err := d.RawQueryRow(ctx, "SELECT COUNT(*) FROM hosts h"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	col, ok := inventoryHostSortColumn[sortKey]
	if !ok {
		col = inventoryHostSortColumn["name"]
	}
	dir := " ASC"
	if desc {
		dir = " DESC"
	}
	args = append(args, limit, offset)
	rows, err := d.Raw(ctx, `SELECT h.id, h.friendly_name, h.hostname, h.os_type, h.os_version, h.architecture,
       h.cpu_model, h.cpu_cores, h.ram_installed, h.ip, `+inventoryHostMAC+`,
       COALESCE(sw.programs, 0) AS programs, COALESCE(sw.outdated, 0), h.status, h.last_update
  FROM hosts h
  LEFT JOIN (
    SELECT hp.host_id, COUNT(*) AS programs, COUNT(*) FILTER (WHERE hp.needs_update) AS outdated
      FROM host_packages hp JOIN packages p ON p.id = hp.package_id
     WHERE `+notWindowsUpdate+`
     GROUP BY hp.host_id
  ) sw ON sw.host_id = h.id`+where+
		" ORDER BY "+col+dir+" NULLS LAST, h.friendly_name, h.id LIMIT $"+strconv.Itoa(len(args)-1)+" OFFSET $"+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	hosts := []InventoryHost{}
	for rows.Next() {
		var h InventoryHost
		if err := rows.Scan(&h.ID, &h.Name, &h.Hostname, &h.OSType, &h.OSVersion, &h.Architecture,
			&h.CPUModel, &h.CPUCores, &h.RAMInstalled, &h.IP, &h.MAC,
			&h.Programs, &h.Outdated, &h.Status, &h.LastUpdate); err != nil {
			return nil, 0, err
		}
		hosts = append(hosts, h)
	}
	return hosts, total, rows.Err()
}
