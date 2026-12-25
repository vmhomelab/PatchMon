package alerts

import (
	"context"
	"fmt"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
)

const (
	servicesDownType      = "host_services_down"
	servicesRecoveredType = "host_services_recovered"

	maxListedServices = 10
)

var serviceStateLabels = map[string]string{
	"failed":      "failed",
	"restarting":  "keeps restarting",
	"stopped":     "stopped",
	"not_enabled": "stopped, not set to start with the host",
	"removed":     "no longer installed",
}

// ProcessHostServices warns about services a host reported as down, and resolves the warning
// once none is left. It returns the names of the services it has dealt with, and false when a
// warning could not be sent and the agent should report again.
func ProcessHostServices(ctx context.Context, d *database.DB, tenantHost string, emit *notifications.Emitter, hostID, hostName string, issues []db.HostServiceIssue, recovered bool) (handled []string, ok bool, err error) {
	var open []db.HostServiceIssue
	for _, s := range issues {
		if s.DismissedAt.Valid {
			continue
		}
		open = append(open, s)
		if !s.NotifiedAt.Valid {
			handled = append(handled, s.Name)
		}
	}
	enabled, err := IsAlertsEnabled(ctx, d)
	if err != nil {
		return nil, false, err
	}
	if !enabled {
		return handled, true, nil
	}

	if len(open) == 0 {
		resolved, err := ResolveHostServices(ctx, d, hostID, nil, "All services are running again")
		if err != nil {
			return nil, false, err
		}
		if resolved || recovered {
			emit.EmitEvent(ctx, d, tenantHost, notifications.Event{
				Type:          servicesRecoveredType,
				Severity:      ResolveSeverity(ctx, d, servicesRecoveredType, "informational"),
				Title:         fmt.Sprintf("Services on host %s recovered", hostName),
				Message:       fmt.Sprintf("All services on host \"%s\" that stopped after patching or a restart are running again.", hostName),
				ReferenceType: "host",
				ReferenceID:   hostID,
				Metadata:      map[string]any{"host_id": hostID, "host_name": hostName},
			})
		}
		return nil, true, nil
	}
	if len(handled) == 0 {
		return nil, true, nil
	}

	// An open alert names fewer services, so a new one with all of them takes its place.
	if _, err := ResolveHostServices(ctx, d, hostID, nil, "Replaced by a newer alert that names all services"); err != nil {
		return nil, false, err
	}
	names := make([]string, len(open))
	for i, s := range open {
		names[i] = s.Name
	}
	noun := "services are"
	if len(open) == 1 {
		noun = "service is"
	}
	sent := emit.EmitEventChecked(ctx, d, tenantHost, notifications.Event{
		Type:          servicesDownType,
		Severity:      ResolveSeverity(ctx, d, servicesDownType, "error"),
		Title:         fmt.Sprintf("%d %s down on host %s", len(open), noun, hostName),
		Message:       fmt.Sprintf("These services on host \"%s\" ran before %s and do not run now: %s.", hostName, describeTriggers(open), describeServices(open)),
		ReferenceType: "host",
		ReferenceID:   hostID,
		Metadata:      map[string]any{"host_id": hostID, "host_name": hostName, "count": len(open), "services": names},
		DedupKey:      strings.Join(names, ","),
	})
	if !sent {
		return nil, false, nil
	}
	return handled, true, nil
}

// ResolveHostServices resolves the open warning about a host's services, if there is one.
func ResolveHostServices(ctx context.Context, d *database.DB, hostID string, userID *string, reason string) (bool, error) {
	active, err := activeAlertsByHostID(ctx, d, servicesDownType)
	if err != nil {
		return false, err
	}
	a, found := active[hostID]
	if !found {
		return false, nil
	}
	alertsStore := store.NewAlertsStore(d)
	if err := alertsStore.UpdateResolved(ctx, a.id, userID); err != nil {
		return false, err
	}
	return true, alertsStore.RecordHistory(ctx, a.id, userID, "resolved", map[string]any{"resolved_reason": reason, "system_action": userID == nil})
}

func describeTriggers(issues []db.HostServiceIssue) string {
	var patch, restart bool
	for _, s := range issues {
		patch = patch || s.Trigger == "patch"
		restart = restart || s.Trigger == "restart"
	}
	switch {
	case patch && restart:
		return "patching or a restart"
	case restart:
		return "the last restart"
	}
	return "patching"
}

func describeServices(issues []db.HostServiceIssue) string {
	labels := make([]string, 0, maxListedServices+1)
	for i, s := range issues {
		if i == maxListedServices {
			labels = append(labels, fmt.Sprintf("and %d more", len(issues)-i))
			break
		}
		labels = append(labels, fmt.Sprintf("%s (%s)", s.Name, serviceStateLabels[s.State]))
	}
	return strings.Join(labels, ", ")
}
