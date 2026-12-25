//go:build !windows

package services

import (
	"os/exec"
	"runtime"
)

// Detect returns the service manager of this host.
func Detect() (Manager, error) {
	if runtime.GOOS == "freebsd" {
		return freeBSD{scriptDirs: []string{"/etc/rc.d", "/usr/local/etc/rc.d"}, run: run}, nil
	}
	// The directory exists only while systemd is the running init system.
	if exists("/run/systemd/system") {
		if path, err := exec.LookPath("systemctl"); err == nil {
			return systemd{systemctl: path, run: run}, nil
		}
	}
	if exists("/run/openrc") {
		if _, err := exec.LookPath("rc-status"); err == nil {
			return openRC{etc: "/etc", run: run}, nil
		}
	}
	return nil, ErrUnsupported
}
