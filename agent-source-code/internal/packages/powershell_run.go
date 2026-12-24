package packages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"patchmon-agent/internal/winexec"
)

// RunPowerShellScript runs a script as the agent's own account and writes its output to log
// line by line. env adds variables to the agent's environment. When ctx ends, the script and
// everything it started is killed.
func RunPowerShellScript(ctx context.Context, script string, env []string, log func(string)) (exitCode int64, err error) {
	root, err := wingetTempDir()
	if err != nil {
		return 0, fmt.Errorf("find a private directory for the script: %w", err)
	}
	dir, err := newRunTempDir(root)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log("Could not remove " + dir + ": " + err.Error() + "\n")
		}
	}()
	return runPowerShellIn(ctx, winexec.SystemTool("WindowsPowerShell", "v1.0", "powershell.exe"), dir, script, env, log)
}

func runPowerShellIn(ctx context.Context, exe, dir, script string, env []string, log func(string)) (int64, error) {
	path := filepath.Join(dir, "script.ps1")
	// Windows PowerShell reads a file without a BOM in the system's ANSI code page.
	if err := os.WriteFile(path, []byte("\ufeff"+strings.TrimPrefix(script, "\ufeff")), 0o600); err != nil {
		return 0, err
	}
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-OutputFormat", "Text", "-Command", powerShellFileCommand(path))
	cmd.Env = append(os.Environ(), env...)
	hideWindow(cmd)
	cmd.WaitDelay = childWaitDelay
	cmd.Cancel = func() error { return killTree(cmd) }
	return runScriptCommand(ctx, cmd, log)
}

func runScriptCommand(ctx context.Context, cmd *exec.Cmd, log func(string)) (int64, error) {
	lines := newScriptLogger(log)
	w := &lockedWriter{w: lines}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	lines.Flush()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return int64(ee.ExitCode()), nil
	}
	// The script ended but left a background process holding its output open.
	if errors.Is(err, exec.ErrWaitDelay) {
		return int64(cmd.ProcessState.ExitCode()), nil
	}
	return 0, err
}

// powerShellFileCommand runs the script file so that its exit code becomes the process's.
// Out-String widens the output, which is otherwise cut at 80 columns without a console.
func powerShellFileCommand(path string) string {
	return winexec.Script(`$ProgressPreference = 'SilentlyContinue'
$global:LASTEXITCODE = 0
try { & '` + strings.ReplaceAll(path, "'", "''") + `' | Out-String -Stream -Width 240 }
catch { [Console]::Error.WriteLine(($_ | Out-String -Width 240)); exit 1 }
exit $LASTEXITCODE
`)
}

// killTree also ends what the script started, which killing PowerShell alone would leave running.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	kill := exec.Command(winexec.SystemTool("taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hideWindow(kill)
	_ = kill.Run()
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// scriptLogger passes on whole lines without terminal control codes. Unlike lineLogger it
// keeps blank lines, which separate the tables a script prints.
type scriptLogger struct {
	log     func(string)
	pending []byte
}

func newScriptLogger(log func(string)) *scriptLogger { return &scriptLogger{log: log} }

func (l *scriptLogger) Write(p []byte) (int, error) {
	l.pending = append(l.pending, p...)
	for {
		i := bytes.IndexByte(l.pending, '\n')
		if i < 0 {
			break
		}
		l.emit(l.pending[:i])
		l.pending = l.pending[i+1:]
	}
	if len(l.pending) > 64*1024 {
		l.Flush()
	}
	return len(p), nil
}

func (l *scriptLogger) emit(raw []byte) {
	l.log(strings.TrimRight(stripTerminalControls(strings.ToValidUTF8(string(raw), "\ufffd")), " \t") + "\n")
}

func (l *scriptLogger) Flush() {
	if len(l.pending) > 0 {
		l.emit(l.pending)
		l.pending = nil
	}
}
