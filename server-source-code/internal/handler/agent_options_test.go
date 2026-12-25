package handler

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/agentregistry"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
)

func TestAgentOptions(t *testing.T) {
	f := newHostServicesFixture(t)
	reg := agentregistry.New()
	h := NewAgentOptionsHandler(f.d, store.NewHostsStore(f.d), store.NewAuditLogsStore(f.d), reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router.Post("/hosts/agent-options", h.AgentReport)
	f.router.Get("/hosts/{hostId}/agent-options", h.Get)
	f.router.Put("/hosts/{hostId}/agent-options", h.Update)
	path := "/hosts/" + f.host + "/agent-options"

	put := func(want int, body map[string]any) {
		t.Helper()
		if code, res := f.do(http.MethodPut, path, body); code != want {
			t.Fatalf("PUT %v = %d %s, want %d", body, code, res, want)
		}
	}
	report := func(o agentOptions) {
		t.Helper()
		if code, res := f.do(http.MethodPost, "/hosts/agent-options", o); code != http.StatusOK {
			t.Fatalf("report = %d %s", code, res)
		}
	}
	get := func() (out struct {
		Options    *agentOptions `json:"options"`
		ReportedAt *string       `json:"reported_at"`
	}) {
		t.Helper()
		code, res := f.do(http.MethodGet, path, nil)
		if err := json.Unmarshal([]byte(res), &out); code != http.StatusOK || err != nil {
			t.Fatalf("GET = %d %s", code, res)
		}
		return out
	}

	if got := get(); got.Options != nil || got.ReportedAt != nil {
		t.Fatalf("before the first report: %+v", got)
	}
	put(http.StatusConflict, map[string]any{"log_level": "debug"}) // an agent that is too old

	report(agentOptions{Available: []string{"ssh_proxy"}, LogLevel: "info", Error: strings.Repeat("ä", 600)})
	if got := get(); got.Options == nil || got.ReportedAt == nil || got.Options.LogLevel != "info" || len([]rune(got.Options.Error)) != maxAgentOptionsError {
		t.Fatalf("after the report: %+v", got)
	}

	put(http.StatusBadRequest, map[string]any{})
	put(http.StatusBadRequest, map[string]any{"log_level": "loud"})
	put(http.StatusBadRequest, map[string]any{"docker_update_check_hours": 0})
	put(http.StatusServiceUnavailable, map[string]any{"log_level": "debug"})

	connectFakeAgent(t, reg, "api")
	put(http.StatusAccepted, map[string]any{"log_level": "debug"})
	for _, name := range []string{"ssh_proxy", "rdp_proxy", "powershell", "patch_scripts"} {
		put(http.StatusConflict, map[string]any{name: true, "log_level": "debug"})
	}
	report(agentOptions{RemoteConfig: true, LogLevel: "info"})
	put(http.StatusAccepted, map[string]any{"powershell": true})
	if get().Options.PowerShell {
		t.Error("the server shows a change the agent has not confirmed")
	}
}
