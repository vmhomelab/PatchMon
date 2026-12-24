package packages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RunShellScript runs a script as the agent's own account, normally root, and writes its
// output to log line by line. env adds variables to the agent's environment. When ctx ends,
// the script and everything it started is stopped.
func RunShellScript(ctx context.Context, script string, env []string, log func(string)) (exitCode int64, err error) {
	// Only the agent's own account can open the directory, so nobody can read or swap the script.
	dir, err := os.MkdirTemp("", "patchmon-script-")
	if err != nil {
		return 0, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log("Could not remove " + dir + ": " + err.Error() + "\n")
		}
	}()
	path := filepath.Join(dir, "script")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		return 0, err
	}
	// Started through its interpreter, because /tmp is often mounted noexec.
	command := append(scriptInterpreter(script), path)
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = childWaitDelay
	stopScriptGroup(cmd)
	return runScriptCommand(ctx, cmd, log)
}

// scriptInterpreter reads the #! line the way the kernel does, with at most one argument.
func scriptInterpreter(script string) []string {
	line, _, _ := strings.Cut(script, "\n")
	line, found := strings.CutPrefix(line, "#!")
	line = strings.TrimSpace(line)
	if !found || line == "" {
		return []string{"/bin/sh"}
	}
	interpreter, arg, _ := strings.Cut(line, " ")
	if arg = strings.TrimSpace(arg); arg != "" {
		return []string{interpreter, arg}
	}
	return []string{interpreter}
}
