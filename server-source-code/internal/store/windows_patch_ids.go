package store

import (
	"regexp"
	"strings"

	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
)

// WUA update types the agent reports in wuaType.
const (
	WUAUpdateTypeSoftware = "Software"
	WUAUpdateTypeDriver   = "Driver"
	WUAUpdateTypeFeature  = "FeatureUpgrade"
)

var (
	wingetIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+\-]{0,127}$`)
	wuaGUIDPattern  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// IsValidWingetID reports whether id is safe to hand to the agent as a winget --id value.
func IsValidWingetID(id string) bool {
	return wingetIDPattern.MatchString(id)
}

// IsValidWUAGuid reports whether id is a Windows Update UpdateID.
func IsValidWUAGuid(id string) bool {
	return wuaGUIDPattern.MatchString(id)
}

// MinWindowsPatchAgentVersion is the oldest agent that may be sent a Windows patch run.
const MinWindowsPatchAgentVersion = "2.1.4"

// WindowsAgentCanPatch reports whether an agent is new enough for Windows patch runs. The
// "-0" makes pre-releases of the minimum version pass.
func WindowsAgentCanPatch(agentVersion *string) bool {
	return agentVersion != nil && *agentVersion != "" && util.CompareVersions(*agentVersion, MinWindowsPatchAgentVersion+"-0") >= 0
}

// WindowsAgentTooOldMessage tells the user what to do when WindowsAgentCanPatch is false.
const WindowsAgentTooOldMessage = "Update the Patchhaven agent on this host to v" + MinWindowsPatchAgentVersion + " or later to patch Windows"

// IsWindowsOSType applies the same Windows host test as the frontend.
func IsWindowsOSType(osType string) bool {
	return strings.Contains(strings.ToLower(osType), "windows")
}
