package models

// Kinds of command the server can queue for a host.
const (
	HostCommandPowerShell      = "powershell"
	HostCommandReboot          = "reboot"
	HostCommandUninstallUpdate = "uninstall_update"
	HostCommandUnblockUpdate   = "unblock_update"
	HostCommandDockerUpdate    = "docker_update"
	// HostCommandDockerAutoUpdate is a scheduled container update. It is a kind of its own so
	// that agents that cannot skip a failed image refuse it.
	HostCommandDockerAutoUpdate = "docker_auto_update"
)

// Stages of a command result. Progress output is appended; a final stage replaces it.
const (
	HostCommandProgress  = "progress"
	HostCommandCompleted = "completed"
	HostCommandFailed    = "failed"
	HostCommandCancelled = "cancelled"
)

// HostCommand is one command the agent claimed from the server.
type HostCommand struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Script         string `json:"script,omitempty"`
	KB             string `json:"kb,omitempty"`
	BlockReinstall bool   `json:"block_reinstall,omitempty"`
	ContainerID    string `json:"container_id,omitempty"`
	RemoveOldImage bool   `json:"remove_old_image,omitempty"`
	SkipImageID    string `json:"skip_image_id,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	DelaySeconds   int    `json:"delay_seconds"`
}

// HostCommandOutput is a progress chunk or the final result of a HostCommand.
type HostCommandOutput struct {
	Stage          string `json:"stage"`
	Output         string `json:"output"`
	ErrorMessage   string `json:"error_message,omitempty"`
	ExitCode       *int64 `json:"exit_code,omitempty"`
	RebootRequired *bool  `json:"reboot_required,omitempty"`
	FailedImageID  string `json:"failed_image_id,omitempty"`
}

// IsContainerUpdate reports whether the command updates a container.
func (c HostCommand) IsContainerUpdate() bool {
	return c.Kind == HostCommandDockerUpdate || c.Kind == HostCommandDockerAutoUpdate
}
