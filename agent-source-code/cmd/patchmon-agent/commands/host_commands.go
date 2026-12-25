package commands

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"patchmon-agent/internal/client"
	"patchmon-agent/internal/integrations/docker"
	"patchmon-agent/internal/logutil"
	"patchmon-agent/internal/packages"
	"patchmon-agent/pkg/models"
)

const (
	powerShellIntegration = "powershell-enabled"
	dockerIntegration     = "docker"

	// maxCommandOutput stays below what the server stores for one command.
	maxCommandOutput     = 480 * 1024
	commandFlushInterval = 2 * time.Second
	minRestartDelay      = 5 * time.Second
	msgOutputTruncated   = "\n[The rest of the output was cut off]\n"
)

var (
	commandIDPattern   = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
	hostCommandCancels sync.Map // command ID -> context.CancelCauseFunc

	errCommandStopped = errors.New("stopped by a user")
	errPatchRunActive = errors.New("a patch run or another command is still running on this host")
)

func validCommandID(id string) bool { return commandIDPattern.MatchString(id) }

// hostCommandActions are the parts that change the host, replaced in tests.
type hostCommandActions struct {
	powerShell func(ctx context.Context, script string, log func(string)) (int64, error)
	restart    func(ctx context.Context, delay time.Duration, log func(string)) error
	uninstall  func(ctx context.Context, kb string, block bool, log func(string)) (bool, error)
	unblock    func(ctx context.Context, kb string, log func(string)) error
	container  func(ctx context.Context, containerID string, opts docker.UpdateOptions, log func(string)) (failedImageID string, err error)
}

var windowsHostCommandActions = hostCommandActions{
	powerShell: func(ctx context.Context, script string, log func(string)) (int64, error) {
		return packages.RunPowerShellScript(ctx, script, nil, log)
	},
	restart: packages.RestartWindows,
	uninstall: func(ctx context.Context, kb string, block bool, log func(string)) (bool, error) {
		return packages.NewUpdateUninstaller(log).Uninstall(ctx, kb, block)
	},
	unblock: func(ctx context.Context, kb string, log func(string)) error {
		return packages.NewUpdateUninstaller(log).Unblock(ctx, kb)
	},
}

var unixHostCommandActions = hostCommandActions{restart: scheduleUnixRestart}

var dockerHostCommandActions = hostCommandActions{
	container: func(ctx context.Context, containerID string, opts docker.UpdateOptions, log func(string)) (string, error) {
		d := docker.New(logger)
		defer func() { _ = d.Close() }()
		return d.UpdateContainer(ctx, containerID, opts, log)
	},
}

// runHostCommand claims a command and runs it. The message only carries the ID, so what runs
// always comes from an authenticated request to the configured server.
func runHostCommand(id string) {
	log := logger.WithField("command_id", logutil.Sanitize(id))
	httpClient := client.New(cfgManager, logger)

	// An agent update would end the process, and the command with it.
	end, ok := beginPatchRun()
	claimCtx, cancelClaim := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelClaim()
	cmd, err := httpClient.ClaimHostCommand(claimCtx, id)
	if err != nil || cmd == nil {
		if ok {
			end()
		}
		if err != nil {
			log.WithError(err).Warn("Could not claim the command")
		} else {
			log.Info("Command is no longer pending, skipping it")
		}
		return
	}
	if !ok {
		sendHostCommandResult(httpClient, id, models.HostCommandOutput{Stage: models.HostCommandFailed, ErrorMessage: msgAgentUpdating})
		return
	}
	defer end()

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	hostCommandCancels.Store(id, cancel)
	defer hostCommandCancels.Delete(id)

	log.WithField("kind", logutil.Sanitize(cmd.Kind)).Info("Running command")
	sink := newCommandSink(func(chunk string) {
		sendCtx, cancelSend := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelSend()
		if err := httpClient.SendHostCommandOutput(sendCtx, id, models.HostCommandOutput{Stage: models.HostCommandProgress, Output: chunk}); err != nil {
			log.WithError(err).Debug("Could not send command progress")
		}
	})
	stopFlushing := sink.start(commandFlushInterval)
	var result models.HostCommandOutput
	switch {
	case cmd.IsContainerUpdate():
		result = executeHostCommand(ctx, *cmd, dockerHostCommandActions, sink.Write)
	case runtime.GOOS == "windows":
		result = executeHostCommand(ctx, *cmd, windowsHostCommandActions, sink.Write)
	case cmd.Kind == models.HostCommandReboot:
		result = executeHostCommand(ctx, *cmd, unixHostCommandActions, sink.Write)
	default:
		result = models.HostCommandOutput{Stage: models.HostCommandFailed, ErrorMessage: "This command is only available on Windows hosts."}
	}
	stopFlushing()
	result.Output = sink.Output()
	log.WithField("result", result.Stage).Info("Command finished")
	if cmd.IsContainerUpdate() {
		reportContainerUpdate(httpClient, id, result)
		return
	}
	sendHostCommandResult(httpClient, id, result)

	if cmd.Kind == models.HostCommandUninstallUpdate || cmd.Kind == models.HostCommandUnblockUpdate {
		if err := sendReport(false); err != nil {
			log.WithError(err).Warn("Report after the command failed")
		}
	}
}

// reportContainerUpdate sends the new inventory first, so that the replaced container is
// already listed when the result arrives.
func reportContainerUpdate(httpClient *client.Client, id string, result models.HostCommandOutput) {
	started := time.Now()
	uploadDockerInventory(context.Background())
	sendHostCommandResult(httpClient, id, result)
	if time.Since(started) > 10*time.Second {
		// The server was away, for example because its own container was updated.
		uploadDockerInventory(context.Background())
	}
	containerUpdateCheck.Trigger()
}

func stopHostCommand(id string) {
	if v, ok := hostCommandCancels.Load(id); ok {
		v.(context.CancelCauseFunc)(errCommandStopped)
	}
}

func executeHostCommand(ctx context.Context, cmd models.HostCommand, do hostCommandActions, log func(string)) models.HostCommandOutput {
	timeout := time.Duration(cmd.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := models.HostCommandOutput{Stage: models.HostCommandCompleted}
	var err error
	switch cmd.Kind {
	case models.HostCommandPowerShell:
		if !cfgManager.IsIntegrationEnabled(powerShellIntegration) {
			err = errors.New(powerShellDisabledMessage())
			break
		}
		var code int64
		if code, err = do.powerShell(ctx, cmd.Script, log); err == nil {
			out.ExitCode = &code
			if code != 0 {
				err = fmt.Errorf("the script ended with exit code %d", code)
			}
		}
	case models.HostCommandReboot:
		if !onlyActiveRun() {
			err = errPatchRunActive
			break
		}
		rememberServices(ctx)
		delay := max(time.Duration(cmd.DelaySeconds)*time.Second, minRestartDelay)
		if err = do.restart(ctx, delay, log); err == nil {
			log(fmt.Sprintf("The host restarts in %d seconds.\n", int(delay/time.Second)))
		}
	case models.HostCommandUninstallUpdate:
		var reboot bool
		reboot, err = do.uninstall(ctx, cmd.KB, cmd.BlockReinstall, log)
		if err == nil || reboot {
			out.RebootRequired = &reboot
		}
	case models.HostCommandUnblockUpdate:
		err = do.unblock(ctx, cmd.KB, log)
	case models.HostCommandDockerUpdate, models.HostCommandDockerAutoUpdate:
		if !cfgManager.IsIntegrationEnabled(dockerIntegration) {
			err = errors.New("the Docker integration is not enabled on this host")
			break
		}
		out.FailedImageID, err = do.container(ctx, cmd.ContainerID, docker.UpdateOptions{
			RemoveOldImage: cmd.RemoveOldImage, SkipImageID: cmd.SkipImageID,
		}, log)
	default:
		err = errors.New("this agent does not know the command, update the agent")
	}
	if err == nil {
		return out
	}
	out.Stage = models.HostCommandFailed
	out.ErrorMessage = err.Error()
	switch {
	case errors.Is(context.Cause(ctx), errCommandStopped):
		out.Stage = models.HostCommandCancelled
		out.ErrorMessage = "Stopped by a user"
	case errors.Is(err, context.DeadlineExceeded):
		out.ErrorMessage = fmt.Sprintf("Stopped after the time limit of %d seconds", int(timeout/time.Second))
	}
	return out
}

func powerShellDisabledMessage() string {
	return "PowerShell is not enabled on this host.\n\n" +
		"To enable it, edit the file " + cfgManager.GetConfigFile() + " and add:\n\n" +
		"integrations:\n" +
		"    " + powerShellIntegration + ": true\n\n" +
		"Then restart the agent: Restart-Service -Name PatchMonAgent\n\n" +
		"Note: This cannot be pushed from the server and requires manual configuration for security."
}

// sendHostCommandResult keeps trying for a few minutes: a script may have restarted the network.
func sendHostCommandResult(httpClient *client.Client, id string, result models.HostCommandOutput) {
	if err := sendWithRetries(func(ctx context.Context) error {
		return httpClient.SendHostCommandOutput(ctx, id, result)
	}); err != nil {
		logger.WithError(err).WithField("command_id", logutil.Sanitize(id)).Warn("Could not send the command result")
	}
}

var sendRetryDelay = 15 * time.Second

func sendWithRetries(send func(context.Context) error) error {
	var err error
	for attempt := range 5 {
		time.Sleep(time.Duration(attempt) * sendRetryDelay)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err = send(ctx)
		cancel()
		if err == nil {
			return nil
		}
	}
	return err
}

// commandSink collects a command's output and sends what is new at intervals.
type commandSink struct {
	mu        sync.Mutex
	full      strings.Builder
	sent      int
	truncated bool
	send      func(string)
}

func newCommandSink(send func(string)) *commandSink { return &commandSink{send: send} }

func (s *commandSink) Write(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.truncated {
		return
	}
	if s.full.Len()+len(text) > maxCommandOutput {
		s.truncated = true
		text = strings.ToValidUTF8(text[:maxCommandOutput-s.full.Len()], "") + msgOutputTruncated
	}
	s.full.WriteString(text)
}

func (s *commandSink) Output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.full.String()
}

func (s *commandSink) flush() {
	s.mu.Lock()
	chunk := s.full.String()[s.sent:]
	s.sent = s.full.Len()
	s.mu.Unlock()
	if chunk != "" {
		s.send(chunk)
	}
}

// start flushes until the returned func is called, which waits for a flush in progress so
// that no progress chunk can arrive after the final result.
func (s *commandSink) start(every time.Duration) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				s.flush()
			}
		}
	})
	return func() {
		close(done)
		wg.Wait()
	}
}
