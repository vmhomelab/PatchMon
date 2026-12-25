package services

import (
	"strings"

	"patchmon-agent/pkg/models"
)

// Values of the Windows service API. Named here so that the rules can be tested anywhere.
const (
	winStopped      = 1
	winStartPending = 2
	winStopPending  = 3

	winStartAutomatic = 2
	winStartDisabled  = 4

	// winPerUserService marks services with a new name in every session, such as CDPUserSvc_3a4f1.
	winPerUserService = 0x40 | 0x80

	winErrorServiceNeverStarted = 1077
)

// winShortLived are automatic services that start, look for work and end again.
var winShortLived = []string{"edgeupdate", "gupdate", "googleupdater", "sppsvc", "trustedinstaller", "mapsbroker", "clr_optimization"}

func winKeepsRunning(name string, serviceType, startType uint32) bool {
	if startType != winStartAutomatic || serviceType&winPerUserService != 0 {
		return false
	}
	for _, prefix := range winShortLived {
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			return false
		}
	}
	return true
}

func winState(state, exitCode, startType uint32) State {
	switch state {
	case winStartPending:
		return models.ServiceRestarting
	case winStopped, winStopPending:
		switch {
		case startType == winStartDisabled:
			return models.ServiceNotEnabled
		case exitCode != 0 && exitCode != winErrorServiceNeverStarted:
			return models.ServiceFailed
		case startType != winStartAutomatic:
			return models.ServiceNotEnabled
		}
		return models.ServiceStopped
	}
	return stateUp
}
