package packages

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"patchmon-agent/pkg/models"
)

func TestParseDpkgInstallMeta(t *testing.T) {
	dir := t.TempDir()
	when := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, name := range []string{"bash.list", "libc6:amd64.list"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	meta := parseDpkgInstallMeta("bash\tamd64\tMatthias Klose <doko@debian.org>\nlibc6\tamd64\tGNU Libc Maintainers <x@y>\ngone\tall\t\nbroken\n", dir)
	want := installMeta{installedAt: "2025-03-04T05:06:07Z", publisher: "Matthias Klose"}
	if meta["bash"] != want {
		t.Errorf("bash = %+v", meta["bash"])
	}
	if meta["libc6"].installedAt != want.installedAt {
		t.Errorf("multiarch package has no date: %+v", meta["libc6"])
	}
	if got, ok := meta["gone"]; !ok || got != (installMeta{}) {
		t.Errorf("gone = %+v, %v", got, ok)
	}
	if len(meta) != 3 {
		t.Errorf("parsed %d packages, want 3", len(meta))
	}
}

func TestParseEpochInstallMetaKeepsNewest(t *testing.T) {
	meta := parseEpochInstallMeta("kernel\t1700000000\tFedora Project\nkernel\t1600000000\tOld\ngpg-pubkey\t(none)\t(none)\n")
	if want := (installMeta{"2023-11-14T22:13:20Z", "Fedora Project"}); meta["kernel"] != want {
		t.Errorf("kernel = %+v", meta["kernel"])
	}
	if meta["gpg-pubkey"] != (installMeta{}) {
		t.Errorf("gpg-pubkey = %+v", meta["gpg-pubkey"])
	}
}

func TestPacmanInstallMeta(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bash-5.2-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	desc := "%NAME%\nbash\n\n%VERSION%\n5.2-1\n\n%INSTALLDATE%\n1700000000\n\n%PACKAGER%\nA Person <a@archlinux.org>\n"
	if err := os.WriteFile(filepath.Join(dir, "bash-5.2-1", "desc"), []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	meta, err := pacmanInstallMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	pkgs := []models.Package{{Name: "bash"}, {Name: "other"}}
	applyInstallMeta(pkgs, meta)
	if pkgs[0].InstalledAt != "2023-11-14T22:13:20Z" || pkgs[0].Publisher != "A Person" {
		t.Errorf("bash = %+v", pkgs[0])
	}
	if pkgs[1].InstalledAt != "" {
		t.Errorf("unknown package got a date: %+v", pkgs[1])
	}
}

func TestNormalizeInstallDate(t *testing.T) {
	for in, want := range map[string]string{
		"2024-02-29": "2024-02-29", "20240229": "2024-02-29", "2024-02-30": "",
		"installed": "", "3/4/2024": "", "": "",
	} {
		if got := normalizeInstallDate(in); got != want {
			t.Errorf("normalizeInstallDate(%q) = %q, want %q", in, got, want)
		}
	}
}
