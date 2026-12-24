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
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/config"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type patchScriptFixture struct {
	t      *testing.T
	d      *database.DB
	runs   *store.PatchRunsStore
	router chi.Router
}

func newPatchScriptFixture(t *testing.T) *patchScriptFixture {
	d := pgtest.OpenEmpty(t)
	f := &patchScriptFixture{t: t, d: d, runs: store.NewPatchRunsStore(d), router: chi.NewRouter()}
	f.exec(`INSERT INTO settings (id, updated_at) SELECT 'test', NOW() WHERE NOT EXISTS (SELECT 1 FROM settings)`)
	perms := store.NewPermissionsStore(d)
	for _, p := range []models.RolePermission{
		{Role: "patcher", CanViewHosts: true, CanManagePatching: true},
		{Role: "scripter", CanViewHosts: true, CanManagePatching: true, CanRunScripts: true},
	} {
		if err := perms.UpsertRole(context.Background(), &p); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	settings, cfg, audit := store.NewSettingsStore(d), &config.Config{Timezone: "UTC"}, store.NewAuditLogsStore(d)
	sets := NewPatchScriptsHandler(d, perms, audit, log)
	f.router.Get("/scripts", sets.List)
	f.router.Post("/scripts", sets.Create)
	f.router.Put("/scripts/{id}", sets.Update)
	f.router.Delete("/scripts/{id}", sets.Delete)
	schedules := NewPatchSchedulesHandler(d, settings, perms, audit, cfg, log)
	f.router.Post("/schedules", schedules.Create)
	f.router.Post("/schedules/{id}/run", schedules.RunNow)
	f.router.Delete("/schedules/{id}", schedules.Delete)
	patching := NewPatchingHandler(f.runs, store.NewPatchPoliciesStore(d), store.NewPatchPolicyAssignmentsStore(d), store.NewPatchPolicyExclusionsStore(d),
		store.NewHostsStore(d), settings, perms, cfg, nil, nil, nil, log)
	f.router.Post("/trigger", patching.Trigger)
	f.router.Get("/runs/{id}", patching.GetRun)
	f.router.Post("/runs/{id}/approve", patching.ApproveRun)
	f.router.Post("/runs/{id}/scripts/claim", patching.AgentClaimScripts)
	f.router.Post("/runs/{id}/scripts/{phase}", patching.AgentScriptOutput)
	return f
}

func (f *patchScriptFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *patchScriptFixture) host(os string) string {
	id := uuid.New().String()
	f.exec(`INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key) VALUES ($1, $1, $2, '1', NOW(), 'api-' || $1, 'key-' || $1)`, id, os)
	return id
}

// do sends a request as a user with the role, or as the agent of the host "agent:<id>".
func (f *patchScriptFixture) do(method, path, as string, body any) (int, map[string]any) {
	f.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	if host, ok := strings.CutPrefix(as, "agent:"); ok {
		r.Header.Set("X-API-ID", "api-"+host)
		r.Header.Set("X-API-KEY", "key-"+host)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), middleware.UserRoleKey, as)))
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			f.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
		}
	}
	return w.Code, out
}

func scriptSet(change map[string]any) map[string]any {
	body := map[string]any{"name": "Backup", "unix_before": "backup\r\nsync", "unix_after": "check", "timeout_seconds": 600}
	maps.Copy(body, change)
	return body
}

func (f *patchScriptFixture) set() string {
	f.t.Helper()
	code, out := f.do("POST", "/scripts", "scripter", scriptSet(nil))
	if code != http.StatusCreated {
		f.t.Fatalf("create scripts = %d %v", code, out)
	}
	return out["id"].(string)
}

func TestPatchScriptSets(t *testing.T) {
	f := newPatchScriptFixture(t)
	for name, change := range map[string]map[string]any{
		"no name":       {"name": " "},
		"no script":     {"unix_before": " \n", "unix_after": ""},
		"binary":        {"unix_before": "a\x00b"},
		"too large":     {"windows_after": strings.Repeat("a", maxScriptBytes+1)},
		"no time limit": {"timeout_seconds": 0},
		"a week":        {"timeout_seconds": 7 * 24 * 3600},
	} {
		if code, _ := f.do("POST", "/scripts", "scripter", scriptSet(change)); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	id := f.set()
	list := func(role string) map[string]any {
		_, out := f.do("GET", "/scripts", role, nil)
		return out["script_sets"].([]any)[0].(map[string]any)
	}
	if s := list("scripter"); s["unix_before"] != "backup\nsync" || s["has_unix"] != true || s["has_windows"] != false {
		t.Errorf("list = %v", s)
	}
	if s := list("patcher"); s["name"] != "Backup" || s["unix_before"] != nil {
		t.Errorf("list without can_run_scripts = %v", s)
	}

	schedule := map[string]any{"name": "Sunday", "enabled": true, "cron_expr": "0 3 * * 0", "host_ids": []string{"a"}, "start_window_minutes": 120, "script_set_id": id}
	if code, _ := f.do("POST", "/schedules", "patcher", schedule); code != http.StatusForbidden {
		t.Errorf("a role that may not run scripts scheduled one: %d", code)
	}
	code, s := f.do("POST", "/schedules", "scripter", schedule)
	if code != http.StatusCreated || s["script_set_id"] != id {
		t.Fatalf("schedule = %d %v", code, s)
	}
	path := "/schedules/" + s["id"].(string)
	if code, _ := f.do("POST", path+"/run", "patcher", nil); code != http.StatusForbidden {
		t.Errorf("a role that may not run scripts started a schedule with scripts: %d", code)
	}
	schedule["script_set_id"] = "missing"
	if code, _ := f.do("POST", "/schedules", "scripter", schedule); code != http.StatusBadRequest {
		t.Errorf("schedule with missing scripts = %d", code)
	}
	if code, _ := f.do("DELETE", "/scripts/"+id, "scripter", nil); code != http.StatusConflict {
		t.Errorf("deleted scripts that a schedule uses: %d", code)
	}
	if code, _ := f.do("DELETE", path, "scripter", nil); code != http.StatusNoContent {
		t.Fatalf("delete schedule = %d", code)
	}
	if code, _ := f.do("DELETE", "/scripts/"+id, "scripter", nil); code != http.StatusNoContent {
		t.Errorf("delete = %d", code)
	}
	if code, _ := f.do("PUT", "/scripts/"+id, "scripter", scriptSet(nil)); code != http.StatusNotFound {
		t.Errorf("update of deleted scripts = %d", code)
	}
}

func TestPatchRunWithScripts(t *testing.T) {
	f := newPatchScriptFixture(t)
	host, other, set := f.host("Ubuntu"), f.host("Ubuntu"), f.set()
	trigger := map[string]any{"host_id": host, "patch_type": "patch_all", "pending_approval": true, "script_set_id": set}
	if code, _ := f.do("POST", "/trigger", "patcher", trigger); code != http.StatusForbidden {
		t.Errorf("a role that may not run scripts chose one: %d", code)
	}
	code, out := f.do("POST", "/trigger", "scripter", trigger)
	if code != http.StatusOK {
		t.Fatalf("trigger = %d %v", code, out)
	}
	requested := out["patch_run_id"].(string)
	if code, _ := f.do("POST", "/runs/"+requested+"/approve", "patcher", nil); code != http.StatusForbidden {
		t.Errorf("a role that may not run scripts approved a run with scripts: %d", code)
	}
	// What was requested is what runs, also when the scripts are edited before the approval.
	if code, _ := f.do("PUT", "/scripts/"+set, "scripter", scriptSet(map[string]any{"unix_before": "changed"})); code != http.StatusOK {
		t.Fatalf("update = %d", code)
	}
	run := uuid.New().String()
	if err := f.runs.ApproveAndCreateRun(context.Background(), requested, nil, run, host, "j", "patch_all", nil, nil, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}

	path, agent := "/runs/"+run+"/scripts/", "agent:"+host
	if code, _ := f.do("POST", path+"claim", agent, nil); code != http.StatusConflict {
		t.Errorf("scripts handed out before the run started: %d", code)
	}
	f.exec(`UPDATE patch_runs SET status = 'running' WHERE id = $1`, run)
	if code, _ := f.do("POST", path+"claim", "agent:"+other, nil); code != http.StatusForbidden {
		t.Errorf("another host got the scripts: %d", code)
	}
	report := func(phase, stage, output string, exit any) {
		t.Helper()
		if code, out := f.do("POST", path+phase, agent, map[string]any{"stage": stage, "output": output, "exit_code": exit}); code != http.StatusOK {
			t.Errorf("%s %s = %d %v", phase, stage, code, out)
		}
	}
	report("before", "completed", "not claimed yet", 0)
	code, out = f.do("POST", path+"claim", agent, nil)
	scripts, _ := json.Marshal(out["scripts"])
	if code != http.StatusOK || !strings.Contains(string(scripts), `"script":"backup\nsync"`) || !strings.Contains(string(scripts), `"script":"check"`) {
		t.Fatalf("claim = %d %s", code, scripts)
	}
	if code, _ := f.do("POST", path+"claim", agent, nil); code != http.StatusConflict {
		t.Errorf("scripts handed out twice: %d", code)
	}

	report("before", "running", "", nil)
	report("before", "progress", "50 %\n", nil)
	report("before", "completed", "50 %\ndone\n", 0)
	report("before", "failed", "late", 1)
	if code, _ := f.do("POST", path+"before", agent, map[string]any{"stage": "pending"}); code != http.StatusBadRequest {
		t.Errorf("invalid stage = %d", code)
	}
	read := func(role string) []any {
		_, out := f.do("GET", "/runs/"+run, role, nil)
		return out["scripts"].([]any)
	}
	shown := read("scripter")
	before, after := shown[0].(map[string]any), shown[1].(map[string]any)
	if before["status"] != "completed" || before["output"] != "50 %\ndone\n" || before["exit_code"] != 0.0 || before["set_name"] != "Backup" || after["status"] != "pending" {
		t.Errorf("before = %v\nafter = %v", before, after)
	}
	if hidden := read("patcher")[0].(map[string]any); hidden["script"] != "" || hidden["output"] != "" || hidden["output_hidden"] != true {
		t.Errorf("shown without can_run_scripts: %v", hidden)
	}
}
