// Package services finds out which system services stopped running after patches were
// installed or the host was restarted.
package services

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"patchmon-agent/pkg/models"
)

// ErrUnsupported means that the host has no service manager the agent knows.
var ErrUnsupported = errors.New("no supported service manager on this host")

const queryTimeout = time.Minute

// Service is a service that was running when the host was last looked at.
type Service struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	// KeepsRunning is false for services that end on their own, such as one-time jobs and
	// helpers that are started on demand. Only a failure counts for those.
	KeepsRunning bool `json:"keeps_running,omitempty"`
	// StartsAtBoot is whether the service was set to start with the host.
	StartsAtBoot bool `json:"starts_at_boot,omitempty"`
}

// State is what a service does now: one of the models.Service constants or a value below.
type State string

const (
	stateUp State = "up"
	// stateIdle is a service that does not run and is not meant to at the moment.
	stateIdle State = "idle"
)

// Manager reads the services of one service manager.
type Manager interface {
	// Running lists the services that are up.
	Running(ctx context.Context) ([]Service, error)
	// States returns the state of each named service.
	States(ctx context.Context, names []string) (map[string]State, error)
}

// isDown decides whether a service that was running before is missing now.
func isDown(s Service, now State, trigger string) bool {
	switch now {
	case models.ServiceFailed, models.ServiceRestarting:
		return true
	case models.ServiceStopped:
		return s.KeepsRunning
	case models.ServiceNotEnabled:
		// Someone who switched off its start before restarting the host wants it to stay off.
		return s.KeepsRunning && (trigger == models.ServiceTriggerPatch || !s.StartsAtBoot)
	case models.ServiceRemoved:
		// Before a restart, an administrator may have removed the software.
		return s.KeepsRunning && trigger == models.ServiceTriggerPatch
	}
	return false
}

// isSettled decides whether a service reported as down no longer needs attention because
// someone switched it off or removed it on purpose.
func isSettled(d models.DownService, now State) bool {
	switch now {
	case stateIdle:
		return true
	case models.ServiceNotEnabled, models.ServiceRemoved:
		return State(d.State) != now
	}
	return false
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	return string(out), err
}
