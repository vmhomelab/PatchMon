package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/config"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
)

func TestPatchSchedulesAPI(t *testing.T) {
	d := pgtest.OpenEmpty(t)
	if _, err := d.Exec(context.Background(), `INSERT INTO settings (id, updated_at) SELECT 'test', NOW() WHERE NOT EXISTS (SELECT 1 FROM settings)`); err != nil {
		t.Fatal(err)
	}
	perms := store.NewPermissionsStore(d)
	for _, p := range []models.RolePermission{
		{Role: "patcher", CanManagePatching: true},
		{Role: "operator", CanManagePatching: true, CanManageHosts: true},
	} {
		if err := perms.UpsertRole(context.Background(), &p); err != nil {
			t.Fatal(err)
		}
	}
	h := NewPatchSchedulesHandler(d, store.NewSettingsStore(d), perms, store.NewAuditLogsStore(d), &config.Config{Timezone: "Europe/Berlin"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := chi.NewRouter()
	router.Get("/", h.List)
	router.Post("/", h.Create)
	router.Put("/{id}", h.Update)
	router.Delete("/{id}", h.Delete)
	router.Post("/{id}/run", h.RunNow)

	do := func(method, path, role string, body map[string]any) (int, map[string]any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), middleware.UserRoleKey, role)))
		var out map[string]any
		if w.Body.Len() > 0 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, out
	}
	with := func(change map[string]any) map[string]any {
		body := map[string]any{"name": "Sunday", "enabled": true, "cron_expr": "0 3 * * 0", "host_ids": []string{"b", "a", "b"}, "start_window_minutes": 120}
		maps.Copy(body, change)
		return body
	}

	for name, change := range map[string]map[string]any{
		"no name":      {"name": "  "},
		"no hosts":     {"host_ids": []string{}},
		"every minute": {"cron_expr": "* * * * *"},
		"no window":    {"start_window_minutes": 0},
	} {
		if code, _ := do("POST", "/", "operator", with(change)); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	code, s := do("POST", "/", "patcher", with(nil))
	if code != http.StatusCreated || len(s["host_ids"].([]any)) != 2 || s["next_run_at"] == nil || s["timezone"] == "" {
		t.Fatalf("create = %d %v", code, s)
	}
	path := "/" + s["id"].(string)
	if code, _ := do("POST", path+"/run", "patcher", nil); code != http.StatusAccepted {
		t.Errorf("run now = %d", code)
	}

	reboot := with(map[string]any{"reboot_if_needed": true})
	if code, _ := do("PUT", path, "patcher", reboot); code != http.StatusForbidden {
		t.Errorf("a role that may not manage hosts turned restarts on: %d", code)
	}
	if code, s = do("PUT", path, "operator", reboot); code != http.StatusOK || s["reboot_if_needed"] != true {
		t.Errorf("update = %d %v", code, s)
	}
	if code, _ := do("POST", path+"/run", "patcher", nil); code != http.StatusForbidden {
		t.Errorf("a role that may not manage hosts started a run with restarts: %d", code)
	}
	if code, _ := do("PUT", path, "operator", with(map[string]any{"enabled": false})); code != http.StatusOK {
		t.Errorf("switch off = %d", code)
	}
	if code, _ := do("POST", path+"/run", "operator", nil); code != http.StatusConflict {
		t.Errorf("a schedule that is switched off was started: %d", code)
	}
	if code, _ := do("PUT", "/missing", "operator", with(nil)); code != http.StatusNotFound {
		t.Errorf("missing schedule = %d", code)
	}
	if code, _ := do("DELETE", path, "patcher", nil); code != http.StatusNoContent {
		t.Errorf("delete = %d", code)
	}
	if _, out := do("GET", "/", "patcher", nil); len(out["schedules"].([]any)) != 0 {
		t.Errorf("left after delete: %v", out)
	}
}
