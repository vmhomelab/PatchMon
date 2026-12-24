//go:build !windows

package packages

import (
	"os/exec"
	"syscall"
	"time"
)

const scriptStopGrace = 5 * time.Second

// stopScriptGroup makes stopping cmd reach what the script started as well. The script gets a
// moment to clean up before it is killed.
func stopScriptGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		group := -cmd.Process.Pid
		if err := syscall.Kill(group, syscall.SIGTERM); err != nil {
			return err
		}
		for deadline := time.Now().Add(scriptStopGrace); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if syscall.Kill(group, 0) != nil {
				return nil
			}
		}
		return syscall.Kill(group, syscall.SIGKILL)
	}
}
