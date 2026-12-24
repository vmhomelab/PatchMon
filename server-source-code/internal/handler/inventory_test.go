package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/google/uuid"
)

func TestInventory(t *testing.T) {
	d := pgtest.Open(t)
	ctx := context.Background()
	sfx := uuid.New().String()[:8]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range [][2]string{{"win", "Windows Server 2022"}, {"deb", "Debian"}} {
		exec(`INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key) VALUES ($1, $1, $2, '1', NOW(), $1, $1)`, h[0]+sfx, h[1])
	}
	add := func(host, name, category, version string, needs bool, installed, publisher any) {
		id := uuid.New().String()
		exec(`INSERT INTO packages (id, name, category, updated_at) VALUES ($1, $2, $3, NOW())`, id, name+sfx, category)
		exec(`INSERT INTO host_packages (id, host_id, package_id, current_version, needs_update, installed_at, publisher) VALUES ($1, $2, $1, $3, $4, $5::timestamp, $6)`, id, host+sfx, version, needs, installed, publisher)
	}
	add("win", "7-Zip", "Application", "24.08", true, "2025-03-04", "Igor Pavlov")
	add("win", "=cmd|' /C calc'!A0", "Application", "1", false, nil, nil)
	add("win", "KB5005565", "Windows Update", "installed", false, "2021-09-14", "Microsoft")
	add("deb", "bash", "shells", "5.2_1", false, "2025-01-02 03:04:05", "Matthias Klose")

	h := NewInventoryHandler(store.NewInventoryStore(d))
	list := func(q url.Values) (names []string, body map[string]any) {
		t.Helper()
		if !q.Has("search") {
			q.Set("search", sfx)
		}
		w := httptest.NewRecorder()
		h.List(w, httptest.NewRequest("GET", "/inventory?"+q.Encode(), nil))
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		for _, it := range body["items"].([]any) {
			names = append(names, strings.TrimSuffix(it.(map[string]any)["name"].(string), sfx))
		}
		return names, body
	}
	calc := "=cmd|' /C calc'!A0"
	for _, tc := range []struct {
		name string
		q    url.Values
		want []string
	}{
		{"newest first, unknown dates last, no Windows updates", url.Values{"sort": {"installedAt"}, "dir": {"desc"}}, []string{"7-Zip", "bash", calc}},
		{"Linux", url.Values{"platform": {"linux"}}, []string{"bash"}},
		{"Windows and outdated", url.Values{"platform": {"windows"}, "outdated": {"true"}}, []string{"7-Zip"}},
		{"host", url.Values{"host": {"deb" + sfx}}, []string{"bash"}},
		{"unknown sort key falls back", url.Values{"sort": {"name; DROP TABLE hosts"}, "platform": {"linux"}}, []string{"bash"}},
		{"second page", url.Values{"sort": {"installedAt"}, "dir": {"desc"}, "limit": {"1"}, "page": {"2"}}, []string{"bash"}},
	} {
		if got, _ := list(tc.q); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	_, body := list(url.Values{"limit": {"1"}})
	if totals := body["totals"].(map[string]any); totals["installations"] != 3.0 || totals["hosts"] != 2.0 || totals["outdated"] != 1.0 {
		t.Errorf("totals = %v", totals)
	}
	if got, _ := list(url.Values{"search": {"5.2_"}, "host": {"deb" + sfx}}); len(got) != 1 {
		t.Errorf("version search = %q", got)
	}
	if got, _ := list(url.Values{"search": {"%"}, "host": {"deb" + sfx}}); len(got) != 0 {
		t.Errorf("a percent sign must be searched literally, got %q", got)
	}

	w := httptest.NewRecorder()
	h.Export(w, httptest.NewRequest("GET", "/inventory/export?sort=installedAt&dir=desc&search="+sfx, nil))
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("export = %v, %v", rows, err)
	}
	if rows[1][3] != "2025-03-04" || rows[2][3] != "2025-01-02T03:04:05Z" {
		t.Errorf("dates = %q, %q", rows[1][3], rows[2][3])
	}
	if !strings.HasPrefix(rows[3][0], "'=") {
		t.Errorf("formula not neutralised: %q", rows[3][0])
	}
}

func TestInventoryHosts(t *testing.T) {
	d := pgtest.Open(t)
	ctx := context.Background()
	sfx := uuid.New().String()[:8]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(name, os, ip string, ram, primary, interfaces any) {
		exec(`INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key, ip, ram_installed, primary_interface, network_interfaces)
			VALUES ($1, $1, $2, '1', NOW(), $1, $1, $3, $4, $5, $6::jsonb)`, name+sfx, os, ip, ram, primary, interfaces)
	}
	bridge := `{"name":"docker0","macAddress":"02:42:00:00:00:01","addresses":[{"address":"172.17.0.1"}]}`
	add("deb", "Debian", "10.0.0.5", 8, nil, `[`+bridge+`,{"name":"eth0","macAddress":"aa:bb:cc:00:00:05","addresses":[{"address":"10.0.0.5"}]}]`)
	add("win", "Windows Server 2022", "10.0.0.6", 16, "Ethernet 2", `[{"name":"Ethernet","macAddress":"aa:bb:cc:00:00:06","addresses":[{"address":"10.0.0.6"}]},{"name":"Ethernet 2","macAddress":"aa:bb:cc:00:00:07","addresses":null}]`)
	add("new", "unknown", "10.0.0.7", nil, nil, nil)
	add("old", "Ubuntu", "10.0.0.8", 4, nil, `[`+bridge+`]`)
	for _, category := range []string{"Application", "Windows Update"} {
		id := uuid.New().String()
		exec(`INSERT INTO packages (id, name, category, updated_at) VALUES ($1, $1, $2, NOW())`, id, category)
		exec(`INSERT INTO host_packages (id, host_id, package_id, current_version, needs_update) VALUES ($1, $2, $1, '1', true)`, id, "win"+sfx)
	}

	h := NewInventoryHandler(store.NewInventoryStore(d))
	list := func(q url.Values) (names []string, items []map[string]any, total float64) {
		t.Helper()
		w := httptest.NewRecorder()
		h.Hosts(w, httptest.NewRequest("GET", "/inventory/hosts?"+q.Encode(), nil))
		var body struct {
			Items []map[string]any `json:"items"`
			Total float64          `json:"total"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		for _, it := range body.Items {
			names = append(names, strings.TrimSuffix(it["friendly_name"].(string), sfx))
		}
		return names, body.Items, body.Total
	}
	for _, tc := range []struct {
		name string
		q    url.Values
		want []string
	}{
		{"most memory first, unknown last", url.Values{"search": {sfx}, "sort": {"ram"}, "dir": {"desc"}}, []string{"win", "deb", "old", "new"}},
		{"unknown sort key falls back to the name", url.Values{"search": {sfx}, "sort": {"id; DROP TABLE hosts"}}, []string{"deb", "new", "old", "win"}},
		{"Windows", url.Values{"search": {sfx}, "platform": {"windows"}}, []string{"win"}},
		{"IP", url.Values{"search": {"10.0.0.5"}}, []string{"deb"}},
		{"MAC as Windows writes it", url.Values{"search": {"AA-BB-CC-00-00-06"}}, []string{"win"}},
		{"address of a second interface", url.Values{"search": {"172.17.0.1"}}, []string{"deb", "old"}},
		{"JSON keys are not searched", url.Values{"search": {"macAddress"}}, nil},
	} {
		if got, _, _ := list(tc.q); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	names, items, total := list(url.Values{"search": {sfx}, "limit": {"2"}, "page": {"2"}})
	if total != 4 || !slices.Equal(names, []string{"old", "win"}) {
		t.Fatalf("second page = %q of %v", names, total)
	}
	if old, win := items[0], items[1]; old["mac_address"] != nil || win["mac_address"] != "aa:bb:cc:00:00:07" || win["programs"] != 1.0 || win["outdated"] != 1.0 {
		t.Errorf("old = %v, win = %v", old, win)
	}
	if _, items, _ := list(url.Values{"search": {"deb" + sfx}}); items[0]["mac_address"] != "aa:bb:cc:00:00:05" {
		t.Errorf("deb = %v", items[0])
	}
}
