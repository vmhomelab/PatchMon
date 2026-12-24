package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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

type fakeAgents struct {
	online map[string]bool
	sent   []map[string]string
	err    error
}

func (f *fakeAgents) IsConnected(apiID string) bool { return f.online[apiID] }
func (f *fakeAgents) SendJSON(apiID string, v any) error {
	if f.err != nil {
		return f.err
	}
	m := v.(map[string]string)
	m["to"] = apiID
	f.sent = append(f.sent, m)
	return nil
}

type hostCommandFixture struct {
	t      *testing.T
	d      *database.DB
	agents *fakeAgents
	router chi.Router
	win    string
	linux  string
	other  string
}

func newHostCommandFixture(t *testing.T) *hostCommandFixture {
	d := pgtest.Open(t)
	f := &hostCommandFixture{t: t, d: d, agents: &fakeAgents{online: map[string]bool{}}}
	host := func(os string) string {
		id := uuid.New().String()
		if _, err := d.Exec(context.Background(), `INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key) VALUES ($1, $2, $3, '1', NOW(), $4, $5)`,
			id, "host-"+id[:8], os, "api-"+id, "key-"+id); err != nil {
			t.Fatal(err)
		}
		f.agents.online["api-"+id] = true
		return id
	}
	f.win, f.linux, f.other = host("Windows Server 2022"), host("Ubuntu"), host("windows")

	perms := store.NewPermissionsStore(d)
	for _, p := range []models.RolePermission{
		{Role: "scripts", CanViewHosts: true, CanRunScripts: true},
		{Role: "patcher", CanViewHosts: true, CanManagePatching: true},
		{Role: "docker", CanViewHosts: true, CanManageDocker: true},
	} {
		if err := perms.UpsertRole(context.Background(), &p); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHostCommandsHandler(store.NewHostCommandsStore(d), store.NewHostsStore(d), store.NewDockerStore(d), perms, store.NewAuditLogsStore(d), f.agents, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router = chi.NewRouter()
	f.router.Post("/powershell", h.RunPowerShell)
	f.router.Post("/reboot", h.Reboot)
	f.router.Post("/uninstall-update", h.UninstallUpdate)
	f.router.Post("/unblock-update", h.UnblockUpdate)
	f.router.Post("/containers/update", h.UpdateContainers)
	f.router.Get("/commands", h.List)
	f.router.Get("/commands/{id}", h.Get)
	f.router.Post("/commands/{id}/cancel", h.Cancel)
	f.router.Get("/hosts/{hostId}/installed-updates", h.InstalledUpdates)
	f.router.Post("/agent/{id}/claim", h.AgentClaim)
	f.router.Post("/agent/{id}/output", h.AgentOutput)
	return f
}

func (f *hostCommandFixture) do(method, path, role, agentHost string, body any) (int, map[string]any) {
	f.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	if agentHost != "" {
		r.Header.Set("X-API-ID", "api-"+agentHost)
		r.Header.Set("X-API-KEY", "key-"+agentHost)
	}
	r = r.WithContext(context.WithValue(r.Context(), middleware.UserRoleKey, role))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
	}
	return w.Code, out
}

func (f *hostCommandFixture) start(path string, body map[string]any) string {
	f.t.Helper()
	if body["host_ids"] == nil {
		body["host_ids"] = []string{f.win}
	}
	code, out := f.do("POST", path, "admin", "", body)
	if code != http.StatusAccepted {
		f.t.Fatalf("%s = %d %v", path, code, out)
	}
	return out["commands"].([]any)[0].(map[string]any)["id"].(string)
}

func TestHostCommandLifecycle(t *testing.T) {
	f := newHostCommandFixture(t)
	id := f.start("/powershell", map[string]any{"script": "Get-Date"})
	if len(f.agents.sent) != 1 || f.agents.sent[0]["command_id"] != id || f.agents.sent[0]["type"] != "run_command" || len(f.agents.sent[0]) != 3 {
		t.Fatalf("the message must carry only the ID: %v", f.agents.sent)
	}

	if code, _ := f.do("POST", "/agent/"+id+"/claim", "", f.other, nil); code != http.StatusConflict {
		t.Errorf("another host claimed the command: %d", code)
	}
	code, cmd := f.do("POST", "/agent/"+id+"/claim", "", f.win, nil)
	if code != 200 || cmd["script"] != "Get-Date" || cmd["timeout_seconds"] != float64(defaultScriptTimeout) {
		t.Fatalf("claim = %d %v", code, cmd)
	}
	if code, _ := f.do("POST", "/agent/"+id+"/claim", "", f.win, nil); code != http.StatusConflict {
		t.Errorf("the command was handed out twice: %d", code)
	}

	f.do("POST", "/agent/"+id+"/output", "", f.win, map[string]any{"stage": "progress", "output": "a\u0000b\n"})
	f.do("POST", "/agent/"+id+"/output", "", f.other, map[string]any{"stage": "completed", "output": "forged"})
	if _, c := f.do("GET", "/commands/"+id, "scripts", "", nil); c["output"] != "ab\n" || c["status"] != "running" {
		t.Errorf("live output = %v", c)
	}
	f.do("POST", "/agent/"+id+"/output", "", f.win, map[string]any{"stage": "failed", "output": "ab\ndone\n", "exit_code": 4294967295, "error_message": "exit"})
	if code, _ := f.do("POST", "/agent/"+id+"/output", "", f.win, map[string]any{"stage": "completed", "output": "late"}); code != 200 {
		t.Errorf("a repeated report must be accepted quietly, got %d", code)
	}
	_, c := f.do("GET", "/commands/"+id, "scripts", "", nil)
	if c["output"] != "ab\ndone\n" || c["status"] != "failed" || c["exit_code"] != float64(4294967295) {
		t.Errorf("result = %v", c)
	}
	if _, c = f.do("GET", "/commands/"+id, "patcher", "", nil); c["output"] != "" || c["script"] != "" || c["output_hidden"] != true {
		t.Errorf("script and output shown without can_run_scripts: %v", c)
	}
	var audits int
	if err := f.d.RawQueryRow(context.Background(), `SELECT COUNT(*) FROM audit_logs WHERE event = 'host_command_powershell' AND details LIKE $1 AND details NOT LIKE '%Get-Date%'`, "%"+id+"%").Scan(&audits); err != nil || audits != 1 {
		t.Errorf("audit rows = %d, %v", audits, err)
	}
}

func TestHostCommandRejections(t *testing.T) {
	f := newHostCommandFixture(t)
	f.agents.online["api-"+f.other] = false
	code, out := f.do("POST", "/reboot", "admin", "", map[string]any{"host_ids": []string{f.win, f.linux, f.other, "missing", f.win}})
	if code != http.StatusAccepted || len(out["commands"].([]any)) != 2 || len(out["rejected"].([]any)) != 2 {
		t.Fatalf("mixed hosts = %d %v", code, out)
	}
	if code, out = f.do("POST", "/powershell", "admin", "", map[string]any{"host_ids": []string{f.linux}, "script": "x"}); code != http.StatusConflict || out["error"] == nil {
		t.Errorf("no usable host = %d %v", code, out)
	}
	for path, body := range map[string]map[string]any{
		"/powershell":       {"script": " \n"},
		"/uninstall-update": {"kb": "KB1; rm"},
		"/reboot":           {"delay_seconds": -1},
	} {
		body["host_ids"] = []string{f.win}
		if code, _ := f.do("POST", path, "admin", "", body); code != http.StatusBadRequest {
			t.Errorf("%s accepted %v: %d", path, body, code)
		}
	}
	if code, _ := f.do("POST", "/reboot", "admin", "", map[string]any{"host_ids": []string{}}); code != http.StatusBadRequest {
		t.Errorf("no hosts: %d", code)
	}

	f.agents.err = errors.New("gone")
	if code, _ = f.do("POST", "/reboot", "admin", "", map[string]any{"host_ids": []string{f.win}}); code != http.StatusConflict {
		t.Errorf("unreachable agent: %d", code)
	}
	_, list := f.do("GET", "/commands?host_id="+f.win, "admin", "", nil)
	if first := list["commands"].([]any)[0].(map[string]any); first["status"] != "failed" {
		t.Errorf("undelivered command left %v", first["status"])
	}
}

func TestHostCommandCancel(t *testing.T) {
	f := newHostCommandFixture(t)
	id := f.start("/powershell", map[string]any{"script": "x"})
	if code, _ := f.do("POST", "/commands/"+id+"/cancel", "patcher", "", nil); code != http.StatusForbidden {
		t.Errorf("cancelled a script without can_run_scripts: %d", code)
	}
	if code, _ := f.do("POST", "/commands/"+id+"/cancel", "scripts", "", nil); code != http.StatusAccepted {
		t.Fatalf("cancel pending = %d", code)
	}
	if code, _ := f.do("POST", "/agent/"+id+"/claim", "", f.win, nil); code != http.StatusConflict {
		t.Errorf("a cancelled command can still run: %d", code)
	}

	id = f.start("/powershell", map[string]any{"script": "x"})
	f.do("POST", "/agent/"+id+"/claim", "", f.win, nil)
	if code, _ := f.do("POST", "/commands/"+id+"/cancel", "scripts", "", nil); code != http.StatusAccepted {
		t.Errorf("cancel running = %d", code)
	}
	if last := f.agents.sent[len(f.agents.sent)-1]; last["type"] != "command_stop" || last["command_id"] != id {
		t.Errorf("agent was not told to stop: %v", last)
	}

	id = f.start("/uninstall-update", map[string]any{"kb": "KB5005565"})
	f.do("POST", "/agent/"+id+"/claim", "", f.win, nil)
	if code, _ := f.do("POST", "/commands/"+id+"/cancel", "patcher", "", nil); code != http.StatusConflict {
		t.Errorf("a running removal must not be interrupted: %d", code)
	}
}

func TestUninstallUpdateTracksBlockedUpdates(t *testing.T) {
	f := newHostCommandFixture(t)
	ctx := context.Background()
	sfx := uuid.New().String()[:8]
	for i, p := range []struct {
		name  string
		needs bool
	}{{"KB5005565", false}, {"2021-09 Cumulative Update (KB5005575) " + sfx, true}} {
		id := sfx + string(rune('a'+i))
		if _, err := f.d.Exec(ctx, `INSERT INTO packages (id, name, category, updated_at) VALUES ($1, $2, 'Windows Update', NOW())`, id, p.name); err != nil {
			t.Fatal(err)
		}
		if _, err := f.d.Exec(ctx, `INSERT INTO host_packages (id, host_id, package_id, current_version, needs_update, installed_at) VALUES ($1, $2, $1, 'installed', $3, '2021-09-14')`, id, f.win, p.needs); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, body map[string]any, stage string) {
		id := f.start(path, body)
		f.do("POST", "/agent/"+id+"/claim", "", f.win, nil)
		f.do("POST", "/agent/"+id+"/output", "", f.win, map[string]any{"stage": stage, "reboot_required": true})
	}
	blocked := func() []string {
		_, out := f.do("GET", "/hosts/"+f.win+"/installed-updates", "admin", "", nil)
		if u := out["updates"].([]any); len(u) != 1 || u[0].(map[string]any)["kb"] != "KB5005565" || u[0].(map[string]any)["installed_at"] != "2021-09-14" {
			t.Errorf("installed = %v", u)
		}
		var kbs []string
		for _, b := range out["blocked"].([]any) {
			kbs = append(kbs, b.(map[string]any)["kb"].(string))
		}
		return kbs
	}
	run("/uninstall-update", map[string]any{"kb": "kb5005565", "block_reinstall": true}, "failed")
	if got := blocked(); len(got) != 0 {
		t.Errorf("a failed removal blocked %v", got)
	}
	run("/uninstall-update", map[string]any{"kb": "kb5005565", "block_reinstall": true}, "completed")
	if got := blocked(); !slices.Equal(got, []string{"KB5005565"}) {
		t.Errorf("blocked = %v", got)
	}
	run("/unblock-update", map[string]any{"kb": "KB5005565"}, "completed")
	if got := blocked(); len(got) != 0 {
		t.Errorf("still blocked: %v", got)
	}
}

func TestLostHostCommandsFail(t *testing.T) {
	f := newHostCommandFixture(t)
	ctx := context.Background()
	pending := f.start("/reboot", map[string]any{})
	running := f.start("/powershell", map[string]any{"script": "x", "timeout_seconds": 60})
	healthy := f.start("/powershell", map[string]any{"script": "x", "timeout_seconds": 3600})
	f.do("POST", "/agent/"+running+"/claim", "", f.win, nil)
	f.do("POST", "/agent/"+healthy+"/claim", "", f.win, nil)
	if _, err := f.d.Exec(ctx, `UPDATE host_commands SET created_at = NOW() - INTERVAL '12 minutes', started_at = started_at - INTERVAL '12 minutes' WHERE host_id = $1`, f.win); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{pending: "failed", running: "failed", healthy: "running"} {
		if _, c := f.do("GET", "/commands/"+id, "admin", "", nil); c["status"] != want {
			t.Errorf("status = %v, want %s (%v)", c["status"], want, c["error_message"])
		}
	}
}

func (f *hostCommandFixture) container(host, name string, stale bool) string {
	f.t.Helper()
	id := uuid.New().String()
	if _, err := f.d.Exec(context.Background(), `INSERT INTO docker_containers (id, host_id, container_id, name, image_name, status, created_at, updated_at, image_stale) VALUES ($1, $2, $3, $4, 'nginx', 'running', NOW(), NOW(), $5)`,
		id, host, "docker-"+id, name, stale); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func TestDockerContainerUpdateCommand(t *testing.T) {
	f := newHostCommandFixture(t)
	current, outdated := f.container(f.linux, "current", false), f.container(f.linux, "web", true)
	update := func(ids ...string) (int, map[string]any) {
		return f.do("POST", "/containers/update", "docker", "", map[string]any{"container_ids": ids, "remove_old_image": true})
	}

	if code, _ := update(); code != http.StatusBadRequest {
		t.Errorf("no containers = %d", code)
	}
	if code, _ := update("missing"); code != http.StatusConflict {
		t.Errorf("unknown container = %d", code)
	}
	if code, out := update(current); code != http.StatusConflict {
		t.Errorf("a container without a known update = %d %v", code, out)
	}
	code, out := update(outdated)
	if code != http.StatusAccepted {
		t.Fatalf("update = %d %v", code, out)
	}
	if code, out := update(outdated); code != http.StatusConflict || out["error"] != "This container is already being updated" {
		t.Errorf("a second update of the same container = %d %v", code, out)
	}
	id := out["commands"].([]any)[0].(map[string]any)["id"].(string)
	if _, cmd := f.do("POST", "/agent/"+id+"/claim", "", f.linux, nil); cmd["kind"] != "docker_update" || cmd["container_id"] != "docker-"+outdated || cmd["remove_old_image"] != true {
		t.Errorf("claim = %v", cmd)
	}
	if code, _ := f.do("POST", "/commands/"+id+"/cancel", "docker", "", nil); code != http.StatusConflict {
		t.Errorf("a running update was cancelled: %d", code)
	}
	f.do("POST", "/agent/"+id+"/output", "", f.linux, map[string]any{"stage": "completed", "output": "log lines"})
	if _, c := f.do("GET", "/commands/"+id, "docker", "", nil); c["output"] != "log lines" || c["container_name"] != "web" || c["status"] != "completed" {
		t.Errorf("result = %v", c)
	}
	if _, c := f.do("GET", "/commands/"+id, "patcher", "", nil); c["output"] != "" || c["output_hidden"] != true {
		t.Errorf("another role sees the output: %v", c)
	}
}

func TestSeveralContainersAreUpdatedTogether(t *testing.T) {
	f := newHostCommandFixture(t)
	web, db, current, away := f.container(f.linux, "web", true), f.container(f.linux, "db", true), f.container(f.linux, "current", false), f.container(f.other, "away", true)
	f.agents.online["api-"+f.other] = false
	code, out := f.do("POST", "/containers/update", "docker", "", map[string]any{"container_ids": []string{web, db, web, current, away, "gone"}})
	if code != http.StatusAccepted || len(f.agents.sent) != 2 {
		t.Fatalf("update = %d %v", code, out)
	}
	started := map[string]string{}
	for _, c := range out["commands"].([]any) {
		m := c.(map[string]any)
		started[m["container_name"].(string)] = m["id"].(string)
	}
	reasons := map[string]string{}
	for _, c := range out["rejected"].([]any) {
		m := c.(map[string]any)
		name, _ := m["container_name"].(string)
		reasons[name] = m["reason"].(string)
	}
	if len(started) != 2 || started["web"] == "" || started["db"] == "" {
		t.Errorf("started = %v", started)
	}
	if len(reasons) != 3 || reasons["away"] != "The host is offline" || reasons["current"] != "No update is known for this container" || !strings.Contains(reasons[""], "no longer exist: 1") {
		t.Errorf("rejected = %v", reasons)
	}
	// The updates of one host run one after the other, so each may take longer.
	if _, cmd := f.do("POST", "/agent/"+started["web"]+"/claim", "", f.linux, nil); cmd["remove_old_image"] != false || cmd["timeout_seconds"] != float64(3*60*60) {
		t.Errorf("claim = %v", cmd)
	}
}

func TestContainerAutoUpdateSettings(t *testing.T) {
	f := newHostCommandFixture(t)
	if _, err := f.d.Exec(context.Background(), `INSERT INTO settings (id, updated_at) SELECT 'test', NOW() WHERE NOT EXISTS (SELECT 1 FROM settings)`); err != nil {
		t.Fatal(err)
	}
	docker := store.NewDockerStore(f.d)
	h := NewContainerAutoUpdatesHandler(f.d, docker, store.NewSettingsStore(f.d), store.NewAuditLogsStore(f.d), &config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router.Get("/auto", h.Get)
	f.router.Put("/auto", h.Update)
	f.router.Put("/containers/{id}/auto-update", h.SetContainer)
	id := f.container(f.linux, "web", true)
	auto := func() (on, failed bool) {
		t.Helper()
		c, err := docker.GetContainer(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return c.Container.AutoUpdate, c.Container.AutoUpdateFailed
	}
	if on, _ := auto(); on {
		t.Fatal("automatic updates must be off by default")
	}
	if code, _ := f.do("PUT", "/containers/missing/auto-update", "docker", "", map[string]any{"enabled": true}); code != http.StatusNotFound {
		t.Errorf("unknown container = %d", code)
	}
	for range 2 {
		if code, out := f.do("PUT", "/containers/"+id+"/auto-update", "docker", "", map[string]any{"enabled": true}); code != http.StatusOK {
			t.Fatalf("switch on = %d %v", code, out)
		}
	}
	if on, failed := auto(); !on || failed {
		t.Errorf("auto = %v, failed = %v", on, failed)
	}

	// A failed image is remembered until an update succeeds.
	finish := func(stage, image string) {
		t.Helper()
		_, out := f.do("POST", "/containers/update", "docker", "", map[string]any{"container_ids": []string{id}})
		cmd := out["commands"].([]any)[0].(map[string]any)["id"].(string)
		f.do("POST", "/agent/"+cmd+"/claim", "", f.linux, nil)
		f.do("POST", "/agent/"+cmd+"/output", "", f.linux, map[string]any{"stage": stage, "failed_image_id": image})
	}
	for _, tc := range []struct {
		stage, image string
		failed       bool
	}{{"failed", "", false}, {"failed", "sha256:bad", true}, {"failed", "", true}, {"completed", "sha256:bad", true}, {"completed", "", false}} {
		finish(tc.stage, tc.image)
		if _, failed := auto(); failed != tc.failed {
			t.Errorf("after %s %q: failed = %v", tc.stage, tc.image, failed)
		}
	}

	if code, _ := f.do("PUT", "/auto", "docker", "", map[string]any{"cron_expr": "* * * * *"}); code != http.StatusBadRequest {
		t.Errorf("every minute = %d", code)
	}
	code, out := f.do("PUT", "/auto", "docker", "", map[string]any{"cron_expr": "30 5 * * 0", "remove_old_images": false})
	if code != http.StatusOK || out["next_run_at"] == nil || out["cron_expr"] != "30 5 * * 0" || out["remove_old_images"] != false {
		t.Errorf("settings = %d %v", code, out)
	}
	if list := out["containers"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "web" {
		t.Errorf("containers = %v", list)
	}
	f.do("PUT", "/containers/"+id+"/auto-update", "docker", "", map[string]any{"enabled": false})
	if on, _ := auto(); on {
		t.Error("still on after switching off")
	}
}
