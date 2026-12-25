package services

import (
	"testing"

	"patchmon-agent/pkg/models"
)

// TestWindowsLive only reads.
func TestWindowsLive(t *testing.T) {
	m, err := Detect()
	if err != nil {
		t.Fatal(err)
	}
	services, err := m.Running(t.Context())
	if err != nil || len(services) == 0 {
		t.Fatalf("running services: %v, %v", services, err)
	}
	states, err := m.States(t.Context(), append(namesOf(services), "PatchhavenDoesNotExist"))
	if err != nil {
		t.Fatal(err)
	}
	if states[services[0].Name] == "" || states["PatchhavenDoesNotExist"] != models.ServiceRemoved {
		t.Errorf("states = %v", states)
	}
}
