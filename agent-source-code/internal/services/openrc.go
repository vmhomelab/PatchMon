package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"patchmon-agent/pkg/models"
)

type openRC struct {
	etc string // /etc
	run func(ctx context.Context, name string, args ...string) (string, error)
}

// statuses returns what rc-status says about every service, such as "started" or "crashed".
func (m openRC) statuses(ctx context.Context) (map[string]string, error) {
	out, err := m.run(ctx, "rc-status", "--nocolor", "--servicelist")
	if err != nil {
		return nil, err
	}
	return parseRCStatus(out), nil
}

// parseRCStatus reads lines such as " nginx   [  started 00:12:22 (0)  ]".
func parseRCStatus(out string) map[string]string {
	statuses := map[string]string{}
	for line := range strings.Lines(out) {
		name, rest, ok := strings.Cut(line, "[")
		if fields := strings.Fields(rest); ok && len(fields) > 0 {
			statuses[strings.TrimSpace(name)] = fields[0]
		}
	}
	return statuses
}

func (m openRC) startsAtBoot(name string) bool {
	links, _ := filepath.Glob(filepath.Join(m.etc, "runlevels", "*", name))
	return len(links) > 0
}

func (m openRC) Running(ctx context.Context) ([]Service, error) {
	statuses, err := m.statuses(ctx)
	if err != nil {
		return nil, err
	}
	var services []Service
	for name, status := range statuses {
		if status == "started" {
			services = append(services, Service{Name: name, KeepsRunning: true, StartsAtBoot: m.startsAtBoot(name)})
		}
	}
	return services, nil
}

func (m openRC) States(ctx context.Context, names []string) (map[string]State, error) {
	statuses, err := m.statuses(ctx)
	if err != nil {
		return nil, err
	}
	states := make(map[string]State, len(names))
	for _, name := range names {
		status, known := statuses[name]
		switch {
		case status == "started":
			states[name] = stateUp
		case status == "crashed" || status == "unsupervised":
			states[name] = models.ServiceFailed
		case status == "starting" || status == "inactive" || status == "scheduled":
			states[name] = models.ServiceRestarting
		case !known && !exists(filepath.Join(m.etc, "init.d", name)):
			states[name] = models.ServiceRemoved
		case !m.startsAtBoot(name):
			states[name] = models.ServiceNotEnabled
		default:
			states[name] = models.ServiceStopped
		}
	}
	return states, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
