package packages

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// testPowerShell returns PowerShell 7 where it is installed; the runner's contract with the
// script is the same there as in Windows PowerShell.
func testPowerShell(t *testing.T) string {
	t.Helper()
	exe := os.Getenv("PATCHMON_TEST_PWSH")
	if exe == "" {
		var err error
		if exe, err = exec.LookPath("pwsh"); err != nil {
			t.Skip("needs pwsh in PATH or PATCHMON_TEST_PWSH")
		}
	}
	return exe
}

func TestRunPowerShellIn(t *testing.T) {
	exe := testPowerShell(t)
	long := strings.Repeat("x", 200)
	for _, tc := range []struct {
		name, script string
		code         int64
		want         []string
	}{
		{"output", "Write-Output 'Größe: ü'\nWrite-Host 'host'", 0, []string{"Größe: ü\n", "host\n"}},
		{"explicit exit code", "'before'\nexit 7", 7, []string{"before\n"}},
		{"uncaught error", "'before'\nthrow 'boom'", 1, []string{"before\n", "boom"}},
		{"error that does not stop the script", "Get-Item /does/not/exist\n'after'", 0, []string{"/does/not/exist", "after\n"}},
		{"syntax error", "if (", 1, []string{"Missing"}},
		{"objects are formatted", "[pscustomobject]@{Alpha=1;Beta=2}", 0, []string{"Alpha Beta", "    1    2"}},
		{"wide output is kept", "'" + long + "'", 0, []string{long + "\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			code, err := runPowerShellIn(context.Background(), exe, t.TempDir(), tc.script, nil, func(s string) { out.WriteString(s) })
			if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Errorf("exit code = %d, want %d", code, tc.code)
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
		})
	}
}

func TestRunPowerShellInStreamsAndStops(t *testing.T) {
	exe := testPowerShell(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stopped := errors.New("stop")
	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	start := time.Now()
	_, err := runPowerShellIn(runCtx, exe, t.TempDir(), "'started'\nStart-Sleep 60", nil, func(s string) {
		if s == "started\n" {
			stop(stopped)
		}
	})
	if !errors.Is(err, context.Canceled) || context.Cause(runCtx) != stopped {
		t.Fatalf("err = %v; output was not streamed before the script ended", err)
	}
	if time.Since(start) > 25*time.Second {
		t.Error("the script was not killed")
	}
}

func TestEmbeddedScriptsParseWithPwsh(t *testing.T) {
	exe := testPowerShell(t)
	parse := `$e = $null; [void][System.Management.Automation.Language.Parser]::ParseInput([Console]::In.ReadToEnd(), [ref]$null, [ref]$e); $e | ForEach-Object { "$($_.Extent.StartLineNumber): $($_.Message)" }`
	for name, script := range map[string]string{
		"inventory": blockedKBsAssignment([]string{"5005565"}) + wuaPendingScript + windowsUpdatesScript,
		"wua":       wuaPendingScript + wuaScript,
	} {
		cmd := exec.Command(exe, "-NoProfile", "-NonInteractive", "-Command", parse)
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "" {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}
