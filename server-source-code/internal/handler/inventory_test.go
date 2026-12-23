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
