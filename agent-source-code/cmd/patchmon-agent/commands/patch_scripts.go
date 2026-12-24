package commands

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"patchmon-agent/internal/client"
	"patchmon-agent/internal/logutil"
	"patchmon-agent/internal/packages"
	"patchmon-agent/pkg/models"
)

const (
	patchScriptsIntegration = "patch-scripts-enabled"
	defaultScriptTimeout    = 10 * time.Minute
)

// runPatchScript is replaced in tests.
var runPatchScript = func(ctx context.Context, script string, env []string, log func(string)) (int64, error) {
	if runtime.GOOS == "windows" {
		return packages.RunPowerShellScript(ctx, script, env, log)
	}
	return packages.RunShellScript(ctx, script, env, log)
}

// patchScripts are the scripts of one patch run. Their output goes to the server on its own
// and not into the output of the run, which more users can read.
type patchScripts struct {
	client  *client.Client
	runID   string
	log     func(string)
	scripts map[string]models.PatchScript
}

// startPatchScripts fetches the scripts of a run and runs the one before patching. After an
// error, nothing may be installed.
func startPatchScripts(ctx context.Context, c *client.Client, runID string, log func(string)) (*patchScripts, error) {
	if !cfgManager.IsIntegrationEnabled(patchScriptsIntegration) {
		return nil, errors.New(patchScriptsDisabledMessage())
	}
	claimCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	claimed, err := c.ClaimPatchScripts(claimCtx, runID)
	if err != nil {
		return nil, fmt.Errorf("could not load the scripts of this run, nothing was installed: %w", err)
	}
	p := &patchScripts{client: c, runID: runID, log: log, scripts: map[string]models.PatchScript{}}
	for _, s := range claimed {
		p.scripts[s.Phase] = s
	}
	if err := p.run(ctx, models.PatchScriptBefore); err != nil {
		return nil, fmt.Errorf("%w. Nothing was installed", err)
	}
	return p, nil
}

// finish runs the script after patching, whatever became of the patching, because it may have
// to start services again that the first script stopped. It returns the error of the script.
func (p *patchScripts) finish(ctx context.Context, stopped bool, patchErr error) error {
	result := models.HostCommandCompleted
	switch {
	case stopped:
		result = models.HostCommandCancelled
		ctx = context.WithoutCancel(ctx)
	case patchErr != nil:
		result = models.HostCommandFailed
	}
	return p.run(ctx, models.PatchScriptAfter, "PATCHMON_PATCH_RESULT="+result)
}

func (p *patchScripts) run(ctx context.Context, phase string, env ...string) error {
	script, ok := p.scripts[phase]
	if !ok {
		return nil
	}
	p.log(fmt.Sprintf("\n--- Running the script %s patching ---\n", phase))
	log := logger.WithField("patch_run_id", logutil.Sanitize(p.runID))
	send := func(out models.HostCommandOutput) {
		sendCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := p.client.SendPatchScriptOutput(sendCtx, p.runID, phase, out); err != nil {
			log.WithError(err).Debug("Could not send script progress")
		}
	}
	send(models.HostCommandOutput{Stage: models.PatchScriptRunning})
	sink := newCommandSink(func(chunk string) {
		send(models.HostCommandOutput{Stage: models.HostCommandProgress, Output: chunk})
	})
	stopFlushing := sink.start(commandFlushInterval)

	timeout := time.Duration(script.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultScriptTimeout
	}
	scriptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	code, err := runPatchScript(scriptCtx, script.Script, append(env, "PATCHMON_PATCH_RUN_ID="+p.runID), sink.Write)
	stopFlushing()

	out := models.HostCommandOutput{Stage: models.HostCommandCompleted, Output: sink.Output()}
	switch {
	case ctx.Err() != nil:
		out.Stage = models.HostCommandCancelled
		err = fmt.Errorf("the script %s patching was stopped by a user", phase)
	case errors.Is(err, context.DeadlineExceeded):
		out.Stage = models.HostCommandFailed
		err = fmt.Errorf("the script %s patching was stopped after its time limit of %d seconds", phase, int(timeout/time.Second))
	case err != nil:
		out.Stage = models.HostCommandFailed
		err = fmt.Errorf("the script %s patching could not be run: %w", phase, err)
	default:
		out.ExitCode = &code
		if code != 0 {
			out.Stage = models.HostCommandFailed
			err = fmt.Errorf("the script %s patching ended with exit code %d", phase, code)
		}
	}
	if err != nil {
		out.ErrorMessage = err.Error()
		p.log("--- " + err.Error() + " ---\n")
	} else {
		p.log(fmt.Sprintf("--- The script %s patching has finished ---\n", phase))
	}
	if sendErr := sendWithRetries(func(ctx context.Context) error {
		return p.client.SendPatchScriptOutput(ctx, p.runID, phase, out)
	}); sendErr != nil {
		log.WithError(sendErr).Warn("Could not send the script result")
	}
	return err
}

// joinScriptError adds the failure of the script after patching to the outcome of the run.
func joinScriptError(patchErr, scriptErr error) error {
	switch {
	case scriptErr == nil:
		return patchErr
	case patchErr == nil:
		return fmt.Errorf("the updates were installed, but %w", scriptErr)
	}
	return fmt.Errorf("%w; in addition, %w", patchErr, scriptErr)
}

func patchScriptsDisabledMessage() string {
	restart := "systemctl restart patchmon-agent (or the command of your init system)"
	if runtime.GOOS == "windows" {
		restart = "Restart-Service -Name PatchMonAgent"
	}
	return "Scripts before and after patching are not enabled on this host. Nothing was installed.\n\n" +
		"To enable them, edit the file " + cfgManager.GetConfigFile() + " and add:\n\n" +
		"integrations:\n" +
		"    " + patchScriptsIntegration + ": true\n\n" +
		"Then restart the agent: " + restart + "\n\n" +
		"Note: This cannot be pushed from the server and requires manual configuration for security."
}
