package services

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"patchmon-agent/pkg/models"
)

type freeBSD struct {
	scriptDirs []string
	run        func(ctx context.Context, name string, args ...string) (string, error)
}

// enabled lists the services that start with the host.
func (m freeBSD) enabled(ctx context.Context) ([]string, error) {
	out, err := m.run(ctx, "service", "-e")
	if err != nil {
		return nil, err
	}
	var names []string
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "/") {
			names = append(names, filepath.Base(line))
		}
	}
	return names, nil
}

// up asks the rc script. Scripts without a process to look for fail here, which leaves them out.
func (m freeBSD) up(ctx context.Context, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := m.run(ctx, "service", name, "onestatus")
	var exit *exec.ExitError
	if err == nil || (errors.As(err, &exit) && exit.Exited()) {
		return err == nil, nil
	}
	return false, err
}

func (m freeBSD) Running(ctx context.Context) ([]Service, error) {
	names, err := m.enabled(ctx)
	if err != nil {
		return nil, err
	}
	var services []Service
	for _, name := range names {
		if up, _ := m.up(ctx, name); up {
			services = append(services, Service{Name: name, KeepsRunning: true, StartsAtBoot: true})
		}
	}
	return services, ctx.Err()
}

func (m freeBSD) States(ctx context.Context, names []string) (map[string]State, error) {
	enabled, err := m.enabled(ctx)
	if err != nil {
		return nil, err
	}
	states := make(map[string]State, len(names))
	for _, name := range names {
		if !slices.ContainsFunc(m.scriptDirs, func(dir string) bool { return exists(filepath.Join(dir, name)) }) {
			states[name] = models.ServiceRemoved
			continue
		}
		up, err := m.up(ctx, name)
		switch {
		case err != nil:
			return nil, err
		case up:
			states[name] = stateUp
		case !slices.Contains(enabled, name):
			states[name] = models.ServiceNotEnabled
		default:
			states[name] = models.ServiceStopped
		}
	}
	return states, nil
}
