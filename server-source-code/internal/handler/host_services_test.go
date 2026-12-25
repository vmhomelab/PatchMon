package handler

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

type hostServicesFixture struct {
	t      *testing.T
	d      *database.DB
	host   string
	router chi.Router
	queue  *asynq.Inspector
}

func newHostServicesFixture(t *testing.T) *hostServicesFixture {
	d := pgtest.OpenEmpty(t)
	redis := asynq.RedisClientOpt{Addr: miniredis.RunT(t).Addr()}
	client, inspector := asynq.NewClient(redis), asynq.NewInspector(redis)
	t.Cleanup(func() { _ = client.Close(); _ = inspector.Close() })
	f := &hostServicesFixture{t: t, d: d, host: uuid.New().String(), router: chi.NewRouter(), queue: inspector}
	f.exec(`INSERT INTO settings (id, updated_at) SELECT 'test', NOW() WHERE NOT EXISTS (SELECT 1 FROM settings)`)
	f.exec(`UPDATE settings SET alerts_enabled = true`)
	f.exec(`INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key) VALUES ($1, 'web1', 'Ubuntu', '1', NOW(), 'api', 'key')`, f.host)
	h := NewHostServicesHandler(d, store.NewHostsStore(d), store.NewAuditLogsStore(d), notifications.NewEmitter(client, nil, nil), slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router.Post("/hosts/services", h.AgentReport)
	f.router.Get("/hosts/{hostId}/services-down", h.List)
	f.router.Post("/hosts/{hostId}/services-down/dismiss", h.Dismiss)
	return f
}

func (f *hostServicesFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *hostServicesFixture) do(method, path string, body any) (int, string) {
	f.t.Helper()
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, strings.NewReader(string(data)))
	r.Header.Set("X-API-ID", "api")
	r.Header.Set("X-API-KEY", "key")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (f *hostServicesFixture) report(down ...store.DownService) {
	f.t.Helper()
	if code, body := f.do(http.MethodPost, "/hosts/services", map[string]any{"down": down}); code != http.StatusOK {
		f.t.Fatalf("report = %d %s", code, body)
	}
}

func (f *hostServicesFixture) names() string {
	f.t.Helper()
	code, body := f.do(http.MethodGet, "/hosts/"+f.host+"/services-down", nil)
	var out struct {
		Services []struct {
			Name       string  `json:"name"`
			PatchRunID *string `json:"patch_run_id"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
		f.t.Fatalf("list = %d %s", code, body)
	}
	names := []string{}
	for _, s := range out.Services {
		if s.PatchRunID != nil {
			f.t.Errorf("%s has the patch run %s of nobody", s.Name, *s.PatchRunID)
		}
		names = append(names, s.Name)
	}
	return strings.Join(names, ",")
}

// sent returns the notifications queued since the last call.
func (f *hostServicesFixture) sent() []notifications.NotificationDeliverPayload {
	f.t.Helper()
	tasks, err := f.queue.ListPendingTasks(notifications.QueueNotifications)
	if err != nil {
		return nil // the queue does not exist before the first notification
	}
	out := make([]notifications.NotificationDeliverPayload, len(tasks))
	for i, task := range tasks {
		if err := json.Unmarshal(task.Payload, &out[i]); err != nil {
			f.t.Fatal(err)
		}
		if err := f.queue.DeleteTask(notifications.QueueNotifications, task.ID); err != nil {
			f.t.Fatal(err)
		}
	}
	return out
}

func (f *hostServicesFixture) openAlerts() (n int) {
	f.t.Helper()
	if err := f.d.RawQueryRow(context.Background(), `SELECT COUNT(*) FROM alerts WHERE type = 'host_services_down' AND is_active`).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *hostServicesFixture) openAlert() {
	f.t.Helper()
	if _, err := store.NewAlertsStore(f.d).Create(context.Background(), "host_services_down", "error", "t", "m", map[string]any{"host_id": f.host}); err != nil {
		f.t.Fatal(err)
	}
}

func TestHostServices(t *testing.T) {
	f := newHostServicesFixture(t)
	at := time.Now()
	nginx := store.DownService{Name: "nginx.service", State: "failed", Trigger: "patch", PatchRunID: uuid.New().String(), DetectedAt: at}
	db := store.DownService{Name: "db.service", State: "not_enabled", Trigger: "restart", DetectedAt: at.Add(-time.Second)}

	f.report()
	if got := f.sent(); len(got) != 0 {
		t.Fatalf("a healthy host sent %+v", got)
	}

	f.report(nginx)
	got := f.sent()
	if len(got) != 1 || got[0].EventType != "host_services_down" || got[0].Severity != "error" ||
		got[0].Message != `These services on host "web1" ran before patching and do not run now: nginx.service (failed).` {
		t.Fatalf("sent %+v", got)
	}
	f.openAlert()
	f.report(nginx)
	if got := f.sent(); len(got) != 0 || f.openAlerts() != 1 {
		t.Fatalf("the same report warned again: %+v", got)
	}

	f.report(nginx, db)
	got = f.sent()
	if len(got) != 1 || !strings.Contains(got[0].Message, "nginx.service (failed), db.service (stopped, not set to start with the host)") {
		t.Fatalf("sent %+v", got)
	}
	if f.openAlerts() != 0 {
		t.Error("the alert that names one service was not replaced")
	}
	f.openAlert()
	if f.names() != "nginx.service,db.service" {
		t.Errorf("list = %s", f.names())
	}

	dismiss := "/hosts/" + f.host + "/services-down/dismiss"
	if code, body := f.do(http.MethodPost, dismiss, map[string]string{"name": "nginx.service"}); code != http.StatusNoContent {
		t.Fatalf("dismiss = %d %s", code, body)
	}
	if f.names() != "db.service" || f.openAlerts() != 1 {
		t.Errorf("list = %s, open alerts = %d", f.names(), f.openAlerts())
	}
	if code, _ := f.do(http.MethodPost, dismiss, map[string]string{"name": "db.service"}); code != http.StatusNoContent || f.openAlerts() != 0 {
		t.Errorf("dismissing the last one = %d, open alerts = %d", code, f.openAlerts())
	}
	if code, _ := f.do(http.MethodPost, dismiss, map[string]string{"name": "db.service"}); code != http.StatusNotFound {
		t.Errorf("dismissing twice = %d", code)
	}
	f.report(nginx, db)
	if got := f.sent(); len(got) != 0 || f.names() != "" {
		t.Errorf("dismissed services came back: %+v, %s", got, f.names())
	}

	// The service ran for a while and went down again.
	nginx.DetectedAt = at.Add(time.Hour)
	f.report(nginx, db)
	if got := f.sent(); len(got) != 1 || f.names() != "nginx.service" {
		t.Errorf("sent %+v, list = %s", got, f.names())
	}
	f.openAlert()
	f.report()
	if got := f.sent(); f.openAlerts() != 0 || f.names() != "" || len(got) != 0 {
		// host_services_recovered has no route in a new installation
		t.Errorf("after recovery: sent %+v, open alerts = %d, list = %s", got, f.openAlerts(), f.names())
	}
}

func TestHostServices_RejectsInvalidReports(t *testing.T) {
	f := newHostServicesFixture(t)
	for name, d := range map[string]store.DownService{
		"no name":         {State: "failed", Trigger: "patch", DetectedAt: time.Now()},
		"unknown state":   {Name: "a", State: "odd", Trigger: "patch", DetectedAt: time.Now()},
		"unknown trigger": {Name: "a", State: "failed", Trigger: "odd", DetectedAt: time.Now()},
		"no time":         {Name: "a", State: "failed", Trigger: "patch"},
	} {
		if code, _ := f.do(http.MethodPost, "/hosts/services", map[string]any{"down": []store.DownService{d}}); code != http.StatusBadRequest {
			t.Errorf("%s = %d", name, code)
		}
	}
	f.router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/hosts/services", nil))
	if f.names() != "" {
		t.Error("something was stored")
	}
}
