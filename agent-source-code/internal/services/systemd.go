package services

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"patchmon-agent/pkg/models"
)

type systemd struct {
	systemctl string
	run       func(ctx context.Context, name string, args ...string) (string, error)
}

const systemdProperties = "--property=Id,Description,LoadState,ActiveState,SubState,UnitFileState,SourcePath,Type,TriggeredBy"

func (m systemd) show(ctx context.Context, units ...string) ([]map[string]string, error) {
	out, err := m.run(ctx, m.systemctl, append([]string{"show", "--no-pager", systemdProperties, "--"}, units...)...)
	if err != nil {
		return nil, err
	}
	return parseSystemdShow(out), nil
}

// parseSystemdShow reads the Key=Value blocks of systemctl show, which an empty line separates.
func parseSystemdShow(out string) []map[string]string {
	var units []map[string]string
	unit := map[string]string{}
	for line := range strings.Lines(out + "\n\n") {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if unit["Id"] != "" {
				units = append(units, unit)
			}
			unit = map[string]string{}
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok {
			unit[key] = value
		}
	}
	return units
}

func (m systemd) Running(ctx context.Context) ([]Service, error) {
	units, err := m.show(ctx, "*.service")
	if err != nil {
		return nil, err
	}
	var services []Service
	for _, u := range units {
		if !systemdUp(u) {
			continue
		}
		file := u["UnitFileState"]
		atBoot := slices.Contains([]string{"enabled", "enabled-runtime", "generated"}, file) || systemdInitScript(u)
		// Static and transient units are helpers and jobs that others start. A D-Bus service
		// that is not enabled starts when something asks for it.
		startedByHand := slices.Contains([]string{"disabled", "linked", "linked-runtime"}, file) && u["Type"] != "dbus"
		services = append(services, Service{
			Name: u["Id"], DisplayName: u["Description"],
			KeepsRunning: u["SubState"] == "running" && (atBoot || startedByHand),
			StartsAtBoot: atBoot,
		})
	}
	return services, nil
}

func (m systemd) States(ctx context.Context, names []string) (map[string]State, error) {
	if len(names) == 0 {
		return nil, nil
	}
	units, err := m.show(ctx, names...)
	if err != nil {
		return nil, err
	}
	// The answers come in the order of the names. An answer carries another name when a service
	// was renamed and the old name is now an alias.
	if len(units) != len(names) {
		return nil, fmt.Errorf("systemctl answered for %d of %d services", len(units), len(names))
	}
	states := make(map[string]State, len(units))
	triggers := map[string][]string{} // socket, timer or path -> services it starts
	for i, u := range units {
		id := names[i]
		states[id] = systemdState(u)
		if states[id] == models.ServiceStopped || states[id] == models.ServiceNotEnabled {
			for _, t := range strings.Fields(u["TriggeredBy"]) {
				triggers[t] = append(triggers[t], id)
			}
		}
	}
	if len(triggers) > 0 {
		listening, err := m.show(ctx, slices.Sorted(maps.Keys(triggers))...)
		if err != nil {
			return nil, err
		}
		for _, u := range listening {
			if u["ActiveState"] != "active" {
				continue
			}
			// The service starts again as soon as it is needed.
			for _, id := range triggers[u["Id"]] {
				states[id] = stateIdle
			}
		}
	}
	return states, nil
}

func systemdUp(u map[string]string) bool {
	return slices.Contains([]string{"active", "reloading", "refreshing"}, u["ActiveState"])
}

// systemdInitScript recognises an init script, for which old versions report no unit file state.
func systemdInitScript(u map[string]string) bool {
	return u["UnitFileState"] == "" && strings.HasPrefix(u["SourcePath"], "/etc/")
}

func systemdState(u map[string]string) State {
	switch {
	case systemdUp(u):
		return stateUp
	case u["LoadState"] == "masked":
		return stateIdle
	case u["ActiveState"] == "failed":
		return models.ServiceFailed
	case u["ActiveState"] == "activating":
		return models.ServiceRestarting
	case u["LoadState"] == "not-found":
		return models.ServiceRemoved
	case u["UnitFileState"] == "disabled":
		return models.ServiceNotEnabled
	}
	return models.ServiceStopped
}
