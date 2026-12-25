package models

// AgentOptions are the config.yml settings a user can see and change on the host's page.
type AgentOptions struct {
	// RemoteConfig is the host administrator's permission for the server to change the
	// switches below that give access to the host.
	RemoteConfig bool `json:"remote_config"`
	// Available names the options that have an effect on this host.
	Available []string `json:"available"`

	SSHProxy               bool   `json:"ssh_proxy"`
	RDPProxy               bool   `json:"rdp_proxy"`
	PowerShell             bool   `json:"powershell"`
	PatchScripts           bool   `json:"patch_scripts"`
	LogLevel               string `json:"log_level"`
	DockerUpdateCheck      bool   `json:"docker_update_check"`
	DockerUpdateCheckHours int    `json:"docker_update_check_hours"`
	APKSecDB               bool   `json:"apk_secdb"`

	// Error says why the last change from the server was refused.
	Error string `json:"error"`
}

// AgentOptionsChange is a change from the server. A nil field stays as it is.
type AgentOptionsChange struct {
	SSHProxy               *bool   `json:"ssh_proxy"`
	RDPProxy               *bool   `json:"rdp_proxy"`
	PowerShell             *bool   `json:"powershell"`
	PatchScripts           *bool   `json:"patch_scripts"`
	LogLevel               *string `json:"log_level"`
	DockerUpdateCheck      *bool   `json:"docker_update_check"`
	DockerUpdateCheckHours *int    `json:"docker_update_check_hours"`
	APKSecDB               *bool   `json:"apk_secdb"`
}
