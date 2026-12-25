package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"patchmon-agent/pkg/models"
)

// Integrations that give access to the host. The server may only change them when the
// host's administrator has set allow_remote_config.
const (
	SSHProxyIntegration     = "ssh-proxy-enabled"
	RDPProxyIntegration     = "rdp-proxy-enabled"
	PowerShellIntegration   = "powershell-enabled"
	PatchScriptsIntegration = "patch-scripts-enabled"
)

// MaxDockerUpdateCheckHours limits interval_hours in a change from the server.
const MaxDockerUpdateCheckHours = 168

// LogLevels are the levels the server may set.
var LogLevels = []string{"debug", "info", "warn", "error"}

// ErrRemoteConfigNotAllowed refuses a change to a protected switch.
var ErrRemoteConfigNotAllowed = errors.New("this host does not allow the server to change these switches")

// IsProtectedIntegration reports whether name needs allow_remote_config to be changed by the server.
func IsProtectedIntegration(name string) bool {
	switch name {
	case SSHProxyIntegration, RDPProxyIntegration, PowerShellIntegration, PatchScriptsIntegration:
		return true
	}
	return false
}

// RemoteConfigAllowed reports whether the server may change the protected switches.
func (m *Manager) RemoteConfigAllowed() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.config.AllowRemoteConfig
}

// SetRemoteConfigAllowed saves the host administrator's permission. Only the command line
// calls it, never a message from the server.
func (m *Manager) SetRemoteConfigAllowed(allowed bool) error {
	return m.update(func(c *models.Config) { c.AllowRemoteConfig = allowed })
}

// ApplyAgentOptions saves a change from the server, completely or not at all.
func (m *Manager) ApplyAgentOptions(ch models.AgentOptionsChange) error {
	switches := map[string]*bool{
		SSHProxyIntegration: ch.SSHProxy, RDPProxyIntegration: ch.RDPProxy,
		PowerShellIntegration: ch.PowerShell, PatchScriptsIntegration: ch.PatchScripts,
	}
	maps.DeleteFunc(switches, func(_ string, v *bool) bool { return v == nil })
	if len(switches) > 0 && !m.RemoteConfigAllowed() {
		return ErrRemoteConfigNotAllowed
	}
	if ch.LogLevel != nil && !slices.Contains(LogLevels, *ch.LogLevel) {
		return fmt.Errorf("invalid log level %q", *ch.LogLevel)
	}
	if h := ch.DockerUpdateCheckHours; h != nil && (*h < 1 || *h > MaxDockerUpdateCheckHours) {
		return fmt.Errorf("invalid Docker update check interval: %d (must be 1-%d hours)", *h, MaxDockerUpdateCheckHours)
	}
	return m.update(func(c *models.Config) {
		for name, v := range switches {
			c.Integrations[name] = *v
		}
		if ch.LogLevel != nil {
			c.LogLevel = *ch.LogLevel
		}
		if ch.DockerUpdateCheck != nil {
			c.DockerUpdateCheck.Enabled = ch.DockerUpdateCheck
		}
		if ch.DockerUpdateCheckHours != nil {
			c.DockerUpdateCheck.IntervalHours = *ch.DockerUpdateCheckHours
		}
		if ch.APKSecDB != nil {
			c.APKSecDB.Enabled = ch.APKSecDB
		}
	})
}

// update changes a copy of the config and keeps it only if it could be saved.
func (m *Manager) update(change func(*models.Config)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.config
	next := *prev
	next.Integrations = maps.Clone(prev.Integrations)
	if next.Integrations == nil {
		next.Integrations = make(map[string]interface{})
	}
	change(&next)
	m.config = &next
	if err := m.saveConfigLocked(); err != nil {
		m.config = prev
		return err
	}
	return nil
}
