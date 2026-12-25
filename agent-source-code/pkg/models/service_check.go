package models

import "time"

// After what a service was found to be down.
const (
	ServiceTriggerPatch   = "patch"
	ServiceTriggerRestart = "restart"
)

// The states of a service that is down.
const (
	ServiceFailed     = "failed"      // it crashed or could not start
	ServiceRestarting = "restarting"  // it starts again and again, or has not finished starting
	ServiceStopped    = "stopped"     // it ended or was never started
	ServiceNotEnabled = "not_enabled" // stopped, and not set to start with the host
	ServiceRemoved    = "removed"     // it no longer exists
)

// DownService is a service that ran before a patch run or restart and does not run now.
type DownService struct {
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name,omitempty"`
	State       string    `json:"state"`
	Trigger     string    `json:"trigger"`
	PatchRunID  string    `json:"patch_run_id,omitempty"`
	DetectedAt  time.Time `json:"detected_at"`
}

// ServiceReport lists every service that is down now. An empty list means all are back.
type ServiceReport struct {
	Down []DownService `json:"down"`
}
