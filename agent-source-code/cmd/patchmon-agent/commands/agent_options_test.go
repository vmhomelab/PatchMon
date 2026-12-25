package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"patchmon-agent/internal/config"
	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

func ptr[T any](v T) *T { return &v }

func reloaded(t *testing.T, m *config.Manager) *config.Manager {
	t.Helper()
	fresh := config.New()
	fresh.SetConfigFile(m.GetConfigFile())
	if err := fresh.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	return fresh
}

func TestAgentOptions_ProtectedSwitchesNeedPermission(t *testing.T) {
	m := withTestConfig(t, "false")
	for name, ch := range map[string]models.AgentOptionsChange{
		config.SSHProxyIntegration:     {SSHProxy: ptr(true), LogLevel: ptr("error")},
		config.RDPProxyIntegration:     {RDPProxy: ptr(true), LogLevel: ptr("error")},
		config.PowerShellIntegration:   {PowerShell: ptr(true), LogLevel: ptr("error")},
		config.PatchScriptsIntegration: {PatchScripts: ptr(true), LogLevel: ptr("error")},
	} {
		// No way for the server to switch it on, neither at startup nor later.
		syncIntegrationStatus(&models.IntegrationStatusResponse{Success: true, Integrations: map[string]bool{name: true}})
		err := changeAgentOptions(ch)
		if err == nil || !strings.Contains(err.Error(), remoteConfigCommand) {
			t.Errorf("%s: err = %v", name, err)
		}
		if got := reloaded(t, m); got.IsIntegrationEnabled(name) || got.GetConfig().LogLevel != "info" {
			t.Errorf("%s: a refused change was saved", name)
		}
	}

	if err := m.SetRemoteConfigAllowed(true); err != nil {
		t.Fatal(err)
	}
	if err := changeAgentOptions(models.AgentOptionsChange{PowerShell: ptr(true), SSHProxy: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	got := reloaded(t, m)
	if !got.RemoteConfigAllowed() || !got.IsIntegrationEnabled(config.PowerShellIntegration) ||
		!got.IsIntegrationEnabled(config.SSHProxyIntegration) || got.IsIntegrationEnabled(config.RDPProxyIntegration) {
		t.Errorf("saved %+v", got.GetConfig())
	}

	// Withdrawn by hand in the file while the agent runs.
	data, err := os.ReadFile(m.GetConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.GetConfigFile(), []byte(strings.Replace(string(data), "allow_remote_config: true", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := changeAgentOptions(models.AgentOptionsChange{RDPProxy: ptr(true)}); err == nil || m.RemoteConfigAllowed() {
		t.Errorf("a withdrawn permission still counts: %v", err)
	}
}

func TestAgentOptions_OtherSettings(t *testing.T) {
	m := withTestConfig(t, "false")
	level := logger.GetLevel()
	t.Cleanup(func() { logger.SetLevel(level) })

	if err := changeAgentOptions(models.AgentOptionsChange{LogLevel: ptr("debug"), DockerUpdateCheck: ptr(false), DockerUpdateCheckHours: ptr(24), APKSecDB: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	enabled, interval := reloaded(t, m).GetDockerUpdateCheck()
	if enabled || interval != 24*time.Hour || reloaded(t, m).GetAPKSecDBEnabled() || logger.GetLevel() != logrus.DebugLevel {
		t.Errorf("check = %t every %s, level = %s", enabled, interval, logger.GetLevel())
	}
	for _, ch := range []models.AgentOptionsChange{{LogLevel: ptr("loud")}, {DockerUpdateCheckHours: ptr(0)}, {DockerUpdateCheckHours: ptr(169)}} {
		if err := changeAgentOptions(ch); err == nil {
			t.Errorf("accepted %+v", ch)
		}
	}
}

func TestReportAgentOptions(t *testing.T) {
	m := withTestConfig(t, "false")
	var got models.AgentOptions
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/hosts/agent-options" && r.Header.Get("X-API-ID") == "id" {
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
	}))
	defer srv.Close()
	if err := m.SaveCredentials("id", "key"); err != nil {
		t.Fatal(err)
	}
	m.GetConfig().PatchmonServer = srv.URL
	reportAgentOptions("refused")
	if got.Error != "refused" || got.RemoteConfig || got.LogLevel != "info" || !got.DockerUpdateCheck || got.DockerUpdateCheckHours != 6 {
		t.Errorf("reported %+v", got)
	}
}

func TestAvailableAgentOptions(t *testing.T) {
	if got := availableAgentOptions("linux", false); slices.Contains(got, "rdp_proxy") || slices.Contains(got, "powershell") || slices.Contains(got, "apk_secdb") {
		t.Errorf("linux = %v", got)
	}
	if got := availableAgentOptions("windows", false); !slices.Contains(got, "rdp_proxy") || !slices.Contains(got, "powershell") {
		t.Errorf("windows = %v", got)
	}
	if !slices.Contains(availableAgentOptions("linux", true), "apk_secdb") {
		t.Error("Alpine lacks apk_secdb")
	}
}

func TestSetRemoteConfig(t *testing.T) {
	m := withTestConfig(t, "false")
	restarts := 0
	previous := restartAfterRemoteConfig
	restartAfterRemoteConfig = func(string, string) error { restarts++; return nil }
	t.Cleanup(func() { restartAfterRemoteConfig = previous })

	if err := setRemoteConfig("yes"); err == nil || restarts != 0 {
		t.Errorf("err = %v, restarts = %d", err, restarts)
	}
	for value, want := range map[string]bool{"on": true, "off": false} {
		if err := setRemoteConfig(value); err != nil || reloaded(t, m).RemoteConfigAllowed() != want {
			t.Errorf("%s: err = %v", value, err)
		}
	}
	if restarts != 2 {
		t.Errorf("restarts = %d", restarts)
	}
}
