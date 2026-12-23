package agents

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// The requests the installer makes: a POST for the credentials, then a download to a file.
const installerRequests = `
$ErrorActionPreference = 'Stop'
Invoke-RestMethod -Uri "$env:TEST_URL/exchange" -Method Post -Body '{}' -ContentType 'application/json' -UseBasicParsing | Out-Null
Invoke-WebRequest -Uri "$env:TEST_URL/download" -OutFile $env:TEST_OUT -UseBasicParsing
`

func runInstallerRequests(t *testing.T, setup string) (string, error) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	script := filepath.Join(dir, "test.ps1")
	if err := os.WriteFile(script, []byte(setup+installerRequests), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script)
	cmd.Env = append(os.Environ(), "TEST_URL="+srv.URL, "TEST_OUT="+filepath.Join(dir, "out"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallScriptAcceptsSelfSignedCertificate(t *testing.T) {
	block := regexp.MustCompile(`(?ms)^if \(\$SkipSslVerify\) \{\r?\n    \[Net\.ServicePointManager\].*?^\}`).FindString(string(PatchmonWindowsInstallScript))
	if block == "" {
		t.Fatal("the certificate bypass was not found in the install script")
	}
	if out, err := runInstallerRequests(t, "$SkipSslVerify = $false\n"+block); err == nil {
		t.Fatalf("the certificate was accepted without the bypass:\n%s", out)
	}
	if out, err := runInstallerRequests(t, "$SkipSslVerify = $true\n"+block); err != nil {
		t.Fatalf("the bypass did not work: %v\n%s", err, out)
	}
	// Not asserted, since it depends on the .NET version: what a script block does instead.
	out, err := runInstallerRequests(t, "[Net.ServicePointManager]::SecurityProtocol = 'Tls12'\n[Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }\n")
	t.Logf("with a script block: err=%v\n%s", err, out)
}
