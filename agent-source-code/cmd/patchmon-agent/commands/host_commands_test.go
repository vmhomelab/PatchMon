package commands

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"patchmon-agent/internal/client"
	"patchmon-agent/internal/config"
	"patchmon-agent/internal/integrations/docker"
	"patchmon-agent/pkg/models"
)

const testCommandID = "11111111-1111-4111-8111-111111111111"

func TestExecuteHostCommandPowerShellNeedsLocalOptIn(t *testing.T) {
	m := withTestConfig(t, "false")
	ran := 0
	do := hostCommandActions{powerShell: func(context.Context, string, func(string)) (int64, error) { ran++; return 0, nil }}
	cmd := models.HostCommand{Kind: models.HostCommandPowerShell, Script: "hostname"}

	// A server must not be able to switch it on.
	syncIntegrationStatus(&models.IntegrationStatusResponse{Success: true, Integrations: map[string]bool{powerShellIntegration: true}})
	out := executeHostCommand(context.Background(), cmd, do, func(string) {})
	if ran != 0 || out.Stage != models.HostCommandFailed || !strings.Contains(out.ErrorMessage, "powershell-enabled: true") {
		t.Fatalf("ran = %d, result = %+v", ran, out)
	}

	if err := m.SetIntegrationEnabled(powerShellIntegration, true); err != nil {
		t.Fatal(err)
	}
	out = executeHostCommand(context.Background(), cmd, do, func(string) {})
	if ran != 1 || out.Stage != models.HostCommandCompleted || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("ran = %d, result = %+v", ran, out)
	}
}

func TestExecuteHostCommandOutcomes(t *testing.T) {
	m := withTestConfig(t, "false")
	if err := m.SetIntegrationEnabled(powerShellIntegration, true); err != nil {
		t.Fatal(err)
	}
	block := func(ctx context.Context, _ string, _ func(string)) (int64, error) { <-ctx.Done(); return 0, ctx.Err() }

	out := executeHostCommand(context.Background(), models.HostCommand{Kind: models.HostCommandPowerShell, TimeoutSeconds: 1}, hostCommandActions{powerShell: block}, func(string) {})
	if out.Stage != models.HostCommandFailed || !strings.Contains(out.ErrorMessage, "time limit of 1 seconds") {
		t.Errorf("timeout = %+v", out)
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errCommandStopped)
	out = executeHostCommand(ctx, models.HostCommand{Kind: models.HostCommandPowerShell}, hostCommandActions{powerShell: block}, func(string) {})
	if out.Stage != models.HostCommandCancelled {
		t.Errorf("stop = %+v", out)
	}

	out = executeHostCommand(context.Background(), models.HostCommand{Kind: models.HostCommandPowerShell}, hostCommandActions{
		powerShell: func(context.Context, string, func(string)) (int64, error) { return 3, nil },
	}, func(string) {})
	if out.Stage != models.HostCommandFailed || out.ExitCode == nil || *out.ExitCode != 3 {
		t.Errorf("exit code = %+v", out)
	}

	out = executeHostCommand(context.Background(), models.HostCommand{Kind: models.HostCommandUninstallUpdate, KB: "KB1"}, hostCommandActions{
		uninstall: func(context.Context, string, bool, func(string)) (bool, error) {
			return true, errors.New("second package failed")
		},
	}, func(string) {})
	if out.Stage != models.HostCommandFailed || out.RebootRequired == nil || !*out.RebootRequired {
		t.Errorf("partial uninstall = %+v, a pending restart must still be reported", out)
	}

	if out = executeHostCommand(context.Background(), models.HostCommand{Kind: "format"}, hostCommandActions{}, func(string) {}); out.Stage != models.HostCommandFailed {
		t.Errorf("unknown kind = %+v", out)
	}
}

func TestExecuteHostCommandRebootWaitsForRuns(t *testing.T) {
	var delay time.Duration
	do := hostCommandActions{restart: func(_ context.Context, d time.Duration, _ func(string)) error { delay = d; return nil }}
	cmd := models.HostCommand{Kind: models.HostCommandReboot, DelaySeconds: 0}
	endOwn, _ := beginPatchRun()
	defer endOwn()
	endPatch, _ := beginPatchRun()
	if out := executeHostCommand(context.Background(), cmd, do, func(string) {}); out.Stage != models.HostCommandFailed || delay != 0 {
		t.Fatalf("restarted during a patch run: %+v", out)
	}
	endPatch()
	if out := executeHostCommand(context.Background(), cmd, do, func(string) {}); out.Stage != models.HostCommandCompleted || delay != minRestartDelay {
		t.Fatalf("result = %+v, delay = %s", out, delay)
	}
}

func TestCommandSinkSendsOnlyNewOutputAndCaps(t *testing.T) {
	var chunks []string
	s := newCommandSink(func(c string) { chunks = append(chunks, c) })
	s.Write("one\n")
	s.flush()
	s.flush()
	s.Write("two\n")
	s.flush()
	if strings.Join(chunks, "|") != "one\n|two\n" {
		t.Fatalf("chunks = %q", chunks)
	}
	s.Write(strings.Repeat("ü", maxCommandOutput))
	s.Write("dropped")
	out := s.Output()
	if len(out) > maxCommandOutput+len(msgOutputTruncated) || !strings.HasSuffix(out, msgOutputTruncated) {
		t.Fatalf("len = %d, end = %q", len(out), out[len(out)-40:])
	}
}

func TestClaimHostCommand(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/agent-commands/"+testCommandID+"/claim" || r.Header.Get("X-API-KEY") != "key" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(models.HostCommand{ID: testCommandID, Kind: models.HostCommandReboot, DelaySeconds: 30})
	}))
	defer srv.Close()
	dir := t.TempDir()
	m := config.New()
	m.SetConfigFile(filepath.Join(dir, "config.yml"))
	cfg := m.GetConfig()
	cfg.PatchmonServer = srv.URL
	cfg.APIVersion = "v1"
	cfg.CredentialsFile = filepath.Join(dir, "credentials.yml")
	cfg.LogFile = filepath.Join(dir, "agent.log")
	if err := m.SaveCredentials("id", "key"); err != nil {
		t.Fatal(err)
	}
	c := client.New(m, logger)
	cmd, err := c.ClaimHostCommand(context.Background(), testCommandID)
	if err != nil || cmd == nil || cmd.Kind != models.HostCommandReboot || cmd.DelaySeconds != 30 {
		t.Fatalf("claim = %+v, %v", cmd, err)
	}
	status = http.StatusConflict
	if cmd, err = c.ClaimHostCommand(context.Background(), testCommandID); cmd != nil || err != nil {
		t.Fatalf("a command someone else took must be skipped quietly, got %+v, %v", cmd, err)
	}
}

func TestInstallMetaOnlyReachesServersThatAcceptIt(t *testing.T) {
	t.Cleanup(func() { serverAcceptsInstallMeta.Store(false) })
	for _, caps := range [][]string{nil, {capabilityInstallMeta}} {
		recordServerCapabilities(&models.PingResponse{Capabilities: caps})
		p := withServerSupportedFields([]models.Package{{Name: "bash", InstalledAt: "2025-01-02", Publisher: "Debian"}})[0]
		if want := caps != nil; (p.InstalledAt != "") != want || (p.Publisher != "") != want {
			t.Errorf("caps %v: %+v", caps, p)
		}
	}
}

func TestExecuteHostCommandDockerUpdateNeedsIntegration(t *testing.T) {
	m := withTestConfig(t, "false")
	var updated []string
	do := hostCommandActions{container: func(_ context.Context, id string, opts docker.UpdateOptions, _ func(string)) (string, error) {
		updated = append(updated, id)
		return opts.SkipImageID, nil
	}}
	cmd := models.HostCommand{Kind: models.HostCommandDockerAutoUpdate, ContainerID: "abc", SkipImageID: "sha256:bad"}
	if err := m.SetIntegrationEnabled(dockerIntegration, false); err != nil {
		t.Fatal(err)
	}
	if out := executeHostCommand(context.Background(), cmd, do, func(string) {}); out.Stage != models.HostCommandFailed || len(updated) != 0 {
		t.Fatalf("updated = %v, result = %+v", updated, out)
	}
	if err := m.SetIntegrationEnabled(dockerIntegration, true); err != nil {
		t.Fatal(err)
	}
	if out := executeHostCommand(context.Background(), cmd, do, func(string) {}); out.Stage != models.HostCommandCompleted || len(updated) != 1 || updated[0] != "abc" || out.FailedImageID != "sha256:bad" {
		t.Fatalf("updated = %v, result = %+v", updated, out)
	}
}
