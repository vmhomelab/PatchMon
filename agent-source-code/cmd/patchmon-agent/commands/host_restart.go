package commands

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

var unixRestartPending atomic.Bool

// unixRestartCommand returns the command that restarts this host. Alpine has no shutdown.
func unixRestartCommand(lookPath func(string) (string, error)) ([]string, error) {
	if path, err := lookPath("shutdown"); err == nil {
		return []string{path, "-r", "now"}, nil
	}
	if path, err := lookPath("reboot"); err == nil {
		return []string{path}, nil
	}
	return nil, errors.New("neither shutdown nor reboot was found on this host")
}

// scheduleUnixRestart restarts the host after the delay. shutdown only takes whole minutes, so
// the agent waits itself, which also gives it time to report the result.
func scheduleUnixRestart(_ context.Context, delay time.Duration, _ func(string)) error {
	command, err := unixRestartCommand(exec.LookPath)
	if err != nil {
		return err
	}
	return startRestartTimer(delay, func() error {
		out, err := exec.Command(command[0], command[1:]...).CombinedOutput()
		if err != nil {
			logger.WithField("output", strings.TrimSpace(string(out))).Error("Restart command failed")
		}
		return err
	})
}

func startRestartTimer(delay time.Duration, restart func() error) error {
	if !unixRestartPending.CompareAndSwap(false, true) {
		return errors.New("a restart is already scheduled on this host")
	}
	time.AfterFunc(delay, func() {
		defer unixRestartPending.Store(false)
		// Holding a run keeps an agent update from starting, and shows whether others are active.
		end, ok := beginPatchRun()
		if ok {
			defer end()
		}
		if !ok || !onlyActiveRun() {
			logger.Warn("Restart dropped: a patch run, a command or an agent update started in the meantime")
			return
		}
		logger.Info("Restarting the host on request of the server")
		if err := restart(); err != nil {
			logger.WithError(err).Error("Could not restart the host")
		}
	})
	return nil
}
