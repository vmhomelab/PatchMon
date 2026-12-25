package commands

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync"

	"patchmon-agent/internal/client"
	"patchmon-agent/internal/config"
	"patchmon-agent/internal/logutil"
	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

const remoteConfigCommand = "patchmon-agent config remote-config on"

// agentOptionsReportMu keeps an older state from arriving after a newer one.
var agentOptionsReportMu sync.Mutex

// applyAgentOptions saves a change a user made on the host's page. It takes effect without a
// restart, so that a running patch run or terminal is not interrupted.
func applyAgentOptions(ch models.AgentOptionsChange) {
	err := changeAgentOptions(ch)
	message := ""
	if err != nil {
		message = err.Error()
		logger.WithField("error", logutil.Sanitize(message)).Warn("Refused the settings from the server")
	} else {
		logger.Info("Saved the settings from the server in config.yml")
	}
	go reportAgentOptions(message)
}

func changeAgentOptions(ch models.AgentOptionsChange) error {
	// The permission may have been withdrawn in the file since it was last read.
	if err := cfgManager.LoadConfig(); err != nil {
		return err
	}
	if err := cfgManager.ApplyAgentOptions(ch); err != nil {
		if errors.Is(err, config.ErrRemoteConfigNotAllowed) {
			return errors.New(err.Error() + ". To allow it, run on the host: " + remoteConfigCommand)
		}
		return err
	}
	if ch.LogLevel != nil {
		if level, err := logrus.ParseLevel(*ch.LogLevel); err == nil {
			logger.SetLevel(level)
		}
	}
	closeDisabledProxySessions()
	return nil
}

// closeDisabledProxySessions ends the open sessions of a proxy that is switched off.
func closeDisabledProxySessions() {
	globalWsConnMu.RLock()
	conn := globalWsConn
	globalWsConnMu.RUnlock()
	if conn == nil {
		return
	}
	if !cfgManager.IsIntegrationEnabled(config.SSHProxyIntegration) {
		sshProxySessionsMu.RLock()
		ids := make([]string, 0, len(sshProxySessions))
		for id := range sshProxySessions {
			ids = append(ids, id)
		}
		sshProxySessionsMu.RUnlock()
		for _, id := range ids {
			handleSSHProxyDisconnect(wsMsg{sshProxySessionID: id}, conn)
		}
	}
	if !cfgManager.IsIntegrationEnabled(config.RDPProxyIntegration) {
		rdpProxySessionsMu.RLock()
		ids := make([]string, 0, len(rdpProxySessions))
		for id := range rdpProxySessions {
			ids = append(ids, id)
		}
		rdpProxySessionsMu.RUnlock()
		for _, id := range ids {
			handleRDPProxyDisconnect(wsMsg{rdpProxySessionID: id}, conn)
		}
	}
}

func currentAgentOptions() models.AgentOptions {
	check, interval := cfgManager.GetDockerUpdateCheck()
	return models.AgentOptions{
		RemoteConfig:           cfgManager.RemoteConfigAllowed(),
		Available:              availableAgentOptions(runtime.GOOS, isAlpine()),
		SSHProxy:               cfgManager.IsIntegrationEnabled(config.SSHProxyIntegration),
		RDPProxy:               cfgManager.IsIntegrationEnabled(config.RDPProxyIntegration),
		PowerShell:             cfgManager.IsIntegrationEnabled(config.PowerShellIntegration),
		PatchScripts:           cfgManager.IsIntegrationEnabled(config.PatchScriptsIntegration),
		LogLevel:               cfgManager.GetConfig().LogLevel,
		DockerUpdateCheck:      check,
		DockerUpdateCheckHours: int(interval.Hours()),
		APKSecDB:               cfgManager.GetAPKSecDBEnabled(),
	}
}

func availableAgentOptions(goos string, alpine bool) []string {
	options := []string{"ssh_proxy", "patch_scripts", "log_level", "docker_update_check"}
	if goos == "windows" {
		options = append(options, "rdp_proxy", "powershell")
	}
	if alpine {
		options = append(options, "apk_secdb")
	}
	return options
}

// reportAgentOptions sends the settings to the server, with the reason if a change was refused.
func reportAgentOptions(message string) {
	agentOptionsReportMu.Lock()
	defer agentOptionsReportMu.Unlock()
	httpClient := client.New(cfgManager, logger)
	if err := sendWithRetries(func(ctx context.Context) error {
		options := currentAgentOptions()
		options.Error = message
		return httpClient.SendAgentOptions(ctx, options)
	}); err != nil {
		logger.WithError(err).Warn("Could not send the agent settings to the server")
	}
}

// switchDisabledMessage tells the user how to turn on a switch that gives access to the host.
func switchDisabledMessage(title, integration string) string {
	restart := "systemctl restart patchmon-agent (or the command of your init system)"
	if runtime.GOOS == "windows" {
		restart = "Restart-Service -Name PatchMonAgent"
	}
	fileSteps := "edit the file " + cfgManager.GetConfigFile() + " and add:\n\n" +
		"integrations:\n" +
		"    " + integration + ": true\n\n" +
		"Then restart the agent: " + restart
	if cfgManager.RemoteConfigAllowed() {
		return title + "\n\nTo enable it, open the Integrations tab of this host in Patchhaven, or " + fileSteps
	}
	return title + "\n\nTo enable it, " + fileSteps + "\n\n" +
		"To switch it in Patchhaven instead, the host's administrator has to allow that once: " + remoteConfigCommand
}

func isAlpine() bool {
	_, err := os.Stat("/etc/alpine-release")
	return err == nil
}
