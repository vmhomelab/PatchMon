package packages

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMatchNames(t *testing.T) {
	installed := []string{"postgresql-16", "postgresql-client-16", "docker-ce", "docker-ce-cli", "libpostgresql"}
	got := matchNames([]string{"postgresql*", "docker-ce", "nginx"}, installed)
	if want := []string{"docker-ce", "postgresql-16", "postgresql-client-16"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestInstalledMatchingRejectsUnsafePatterns(t *testing.T) {
	for _, p := range []string{"", "-y", "a b", "a[b]", "a;b", "a\nb"} {
		if _, err := InstalledMatching(t.Context(), "apt", []string{p}); err == nil || !strings.Contains(err.Error(), "invalid package pattern") {
			t.Errorf("%q: err = %v", p, err)
		}
	}
}

func TestParseInstalledNamesSkipsRemovedDebianPackages(t *testing.T) {
	out := "install ok installed bash\ndeinstall ok config-files old\nhold ok installed docker-ce\nunknown ok not-installed ghost\n"
	if got := parseInstalledNames("apt", out); !slices.Equal(got, []string{"bash", "docker-ce"}) {
		t.Errorf("apt: %q", got)
	}
	if got := parseInstalledNames("dnf", "bash\n\nkernel\n"); !slices.Equal(got, []string{"bash", "kernel"}) {
		t.Errorf("dnf: %q", got)
	}
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name) // #nosec G304 -- test file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAptExcludeConfigKeepsTheHostsPins(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	writeTree(t, root, map[string]string{"etc/apt/preferences": "Package: nginx\nPin: version 1\nPin-Priority: 1001\n"})
	env, err := aptExcludeConfig(root, dir, "/etc/my.conf", []string{"docker-ce", "postgresql-16"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"APT_CONFIG=" + filepath.Join(dir, "apt.conf")}; !slices.Equal(env, want) {
		t.Errorf("env = %q, want %q", env, want)
	}
	want := "Package: docker-ce\nPin: release *\nPin-Priority: -1\n\nPackage: postgresql-16\nPin: release *\nPin-Priority: -1\n\nPackage: nginx\nPin: version 1\nPin-Priority: 1001\n"
	if got := read(t, filepath.Join(dir, "preferences")); got != want {
		t.Errorf("preferences = %q, want %q", got, want)
	}
	if got := read(t, filepath.Join(dir, "apt.conf")); !strings.HasPrefix(got, "#include \"/etc/my.conf\";\nDir::Etc::Preferences ") {
		t.Errorf("apt.conf = %q", got)
	}
}

func TestZypperExcludeConfigKeepsTheHostsSettings(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	writeTree(t, root, map[string]string{
		"usr/etc/zypp/zypp.conf":             "[main]\na = 1\n",
		"usr/etc/zypp/zypp.conf.d/50-x.conf": "[main]\nx = vendor\n",
		"etc/zypp/zypp.conf.d/50-x.conf":     "[main]\nx = admin\n",
		"etc/zypp/zypp.conf.d/60-locks.conf": "[main]\nlocksfile.path = /srv/locks\n",
		"srv/locks":                          "\ntype: package\nmatch_type: glob\ncase_sensitive: on\nsolvable_name: kernel*\n",
		"etc/zypp/locks":                     "unused",
	})
	if _, err := zypperExcludeConfig(root, dir, []string{"docker"}); err != nil {
		t.Fatal(err)
	}
	conf := read(t, filepath.Join(dir, "zypp.conf"))
	if !strings.Contains(conf, "x = admin") || strings.Contains(conf, "x = vendor") || !strings.HasSuffix(conf, "locksfile.path = "+filepath.Join(dir, "locks")+"\n") {
		t.Errorf("zypp.conf = %q", conf)
	}
	locks := read(t, filepath.Join(dir, "locks"))
	if !strings.Contains(locks, "solvable_name: kernel*\n\n") || !strings.Contains(locks, "\n\ntype: package\nmatch_type: glob\ncase_sensitive: on\nsolvable_name: docker\n") {
		t.Errorf("locks = %q", locks)
	}
}

func TestAptPlanTouches(t *testing.T) {
	out := "Inst free [1] (2 local [all])\nRemv pg:i386 [1]\nInst docker-ce [1] (2 local)\nConf docker-ce (2 local)\n"
	if got := AptPlanTouches(out, []string{"pg", "docker-ce", "nginx"}); !slices.Equal(got, []string{"pg", "docker-ce"}) {
		t.Errorf("got %q", got)
	}
}
