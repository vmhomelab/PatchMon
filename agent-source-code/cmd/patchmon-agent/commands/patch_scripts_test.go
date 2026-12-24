package commands

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"patchmon-agent/internal/config"
	"patchmon-agent/internal/packages"
	"patchmon-agent/pkg/models"
)

const scriptRunID = "11111111-1111-4111-8111-111111111111"

type scriptFixture struct {
	mu      sync.Mutex
	events  []string // what happened, in order
	final   outputPost
	output  string
	claims  int
	refuse  bool
	scripts []models.PatchScript
}

func (f *scriptFixture) add(event string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

// newScriptFixture is a server with scripts for one run, and a host that patches with result.
func newScriptFixture(t *testing.T, enabled bool, result packages.WindowsPatchResult, script func(ctx context.Context, script string) (int64, error)) *scriptFixture {
	f := &scriptFixture{scripts: []models.PatchScript{
		{Phase: models.PatchScriptBefore, Script: "backup", TimeoutSeconds: 60},
		{Phase: models.PatchScriptAfter, Script: "check", TimeoutSeconds: 60},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, action, _ := strings.Cut(r.URL.Path, scriptRunID+"/")
		switch action {
		case "scripts/claim":
			f.claims++
			if f.refuse {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"scripts": f.scripts})
			return
		case "scripts/before", "scripts/after":
			var body models.HostCommandOutput
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Stage != models.PatchScriptRunning && body.Stage != models.HostCommandProgress {
				f.add(strings.TrimPrefix(action, "scripts/") + " " + body.Stage + ": " + strings.TrimSpace(body.Output))
			}
		case "output":
			var body struct {
				outputPost
				Output string `json:"output"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Stage != "started" && body.Stage != "progress" {
				f.final, f.output = body.outputPost, body.Output
			}
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	m := config.New()
	m.SetConfigFile(filepath.Join(dir, "config.yml"))
	cfg := m.GetConfig()
	cfg.PatchmonServer = srv.URL
	cfg.CredentialsFile = filepath.Join(dir, "credentials.yml")
	cfg.LogFile = filepath.Join(dir, "logs", "agent.log")
	if err := m.SaveCredentials("id", "key"); err != nil {
		t.Fatal(err)
	}
	if enabled {
		if err := m.SetIntegrationEnabled(patchScriptsIntegration, true); err != nil {
			t.Fatal(err)
		}
	}
	prevCfg, prevRun, prevScript, prevDelay, prevReport := cfgManager, runWindowsPatch, runPatchScript, sendRetryDelay, sendPostPatchReport
	t.Cleanup(func() {
		cfgManager, runWindowsPatch, runPatchScript, sendRetryDelay, sendPostPatchReport = prevCfg, prevRun, prevScript, prevDelay, prevReport
	})
	cfgManager, sendRetryDelay, sendPostPatchReport = m, time.Millisecond, func() {}
	runWindowsPatch = func(context.Context, context.Context, packages.WindowsPatchRequest, packages.WindowsPatchHooks, func() []models.Package) packages.WindowsPatchResult {
		f.add("patch")
		return result
	}
	runPatchScript = func(ctx context.Context, text string, env []string, log func(string)) (int64, error) {
		log("secret of " + text + " " + strings.Join(env[:len(env)-1], " ") + "\n")
		return script(ctx, text)
	}
	return f
}

func (f *scriptFixture) run() error {
	return runPatchWindows(scriptRunID, packages.WindowsPatchRequest{PatchAll: true, IncludeUpdates: true}, "", true)
}

func TestPatchScripts(t *testing.T) {
	ok := func(context.Context, string) (int64, error) { return 0, nil }
	failing := func(name string) func(context.Context, string) (int64, error) {
		return func(_ context.Context, s string) (int64, error) {
			if s == name {
				return 3, nil
			}
			return 0, nil
		}
	}
	completed := packages.WindowsPatchResult{Stage: "completed"}
	failed := packages.WindowsPatchResult{Stage: "failed", ErrorMessage: "disk full"}
	const before, after = "before completed: secret of backup", "after completed: secret of check PATCHMON_PATCH_RESULT="

	for _, tc := range []struct {
		name    string
		patch   packages.WindowsPatchResult
		script  func(context.Context, string) (int64, error)
		events  []string
		stage   string
		message string
	}{
		{"both succeed", completed, ok, []string{before, "patch", after + "completed"}, "completed", ""},
		{"a failed backup prevents patching", completed, failing("backup"), []string{"before failed: secret of backup"},
			"failed", "the script before patching ended with exit code 3. Nothing was installed"},
		{"a failed check fails the run", completed, failing("check"), []string{before, "patch", "after failed: secret of check PATCHMON_PATCH_RESULT=completed"},
			"failed", "the updates were installed, but the script after patching ended with exit code 3"},
		{"the second script runs after failed patching", failed, ok, []string{before, "patch", after + "failed"}, "failed", "disk full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newScriptFixture(t, true, tc.patch, tc.script)
			err := f.run()
			if (err == nil) != (tc.stage == "completed") {
				t.Errorf("err = %v", err)
			}
			if !slices.Equal(f.events, tc.events) {
				t.Errorf("events = %q", f.events)
			}
			if f.final.Stage != tc.stage || f.final.ErrorMessage != tc.message {
				t.Errorf("final = %+v", f.final)
			}
			if strings.Contains(f.output, "secret") {
				t.Errorf("the output of a script is in the output of the run: %q", f.output)
			}
		})
	}
}

func TestPatchScriptsNeedTheLocalSwitch(t *testing.T) {
	f := newScriptFixture(t, false, packages.WindowsPatchResult{Stage: "completed"}, nil)
	if err := f.run(); err == nil {
		t.Error("no error")
	}
	if f.claims != 0 || len(f.events) != 0 || f.final.Stage != "failed" || !strings.Contains(f.final.ErrorMessage, "patch-scripts-enabled: true") {
		t.Fatalf("claims %d, events %q, final %+v", f.claims, f.events, f.final)
	}

	syncIntegrationStatus(&models.IntegrationStatusResponse{Integrations: map[string]bool{patchScriptsIntegration: true}})
	if cfgManager.IsIntegrationEnabled(patchScriptsIntegration) {
		t.Error("the server switched scripts on")
	}
}

func TestPatchScriptsThatCannotBeLoadedPreventPatching(t *testing.T) {
	f := newScriptFixture(t, true, packages.WindowsPatchResult{Stage: "completed"}, nil)
	f.refuse = true
	if err := f.run(); err == nil || len(f.events) != 0 || f.final.Stage != "failed" {
		t.Fatalf("err %v, events %q, final %+v", err, f.events, f.final)
	}
}

func stopRun() {
	patchRunStopped.Store(scriptRunID, true)
	v, _ := patchRunCancels.Load(scriptRunID)
	v.(context.CancelFunc)()
}

func TestStoppingDuringTheFirstScriptPreventsPatching(t *testing.T) {
	f := newScriptFixture(t, true, packages.WindowsPatchResult{Stage: "completed"}, func(ctx context.Context, _ string) (int64, error) {
		stopRun()
		<-ctx.Done()
		return 0, ctx.Err()
	})
	_ = f.run()
	if !slices.Equal(f.events, []string{"before cancelled: secret of backup"}) || f.final.Stage != "cancelled" {
		t.Fatalf("events %q, final %+v", f.events, f.final)
	}
}

func TestSecondScriptRunsAfterAStopDuringPatching(t *testing.T) {
	f := newScriptFixture(t, true, packages.WindowsPatchResult{}, func(ctx context.Context, _ string) (int64, error) { return 0, ctx.Err() })
	runWindowsPatch = func(_, stopCtx context.Context, _ packages.WindowsPatchRequest, _ packages.WindowsPatchHooks, _ func() []models.Package) packages.WindowsPatchResult {
		stopRun()
		<-stopCtx.Done()
		return packages.WindowsPatchResult{Stage: "cancelled", ErrorMessage: "stopped by user"}
	}
	_ = f.run()
	if len(f.events) != 2 || f.events[1] != "after completed: secret of check PATCHMON_PATCH_RESULT=cancelled" || f.final.Stage != "cancelled" {
		t.Fatalf("events %q, final %+v", f.events, f.final)
	}
}
