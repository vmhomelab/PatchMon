package models

// When a script of a patch run is executed.
const (
	PatchScriptBefore = "before"
	PatchScriptAfter  = "after"
)

// PatchScriptRunning is the stage an agent reports when a script starts. The other stages
// are those of a host command.
const PatchScriptRunning = "running"

// PatchScript is a script the server wants to run before or after a patch run.
type PatchScript struct {
	Phase          string `json:"phase"`
	Script         string `json:"script"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}
