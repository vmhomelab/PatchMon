package packages

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"patchmon-agent/internal/logutil"
)

// A package name in which * stands for any characters, as the server accepts it.
var excludePatternRe = regexp.MustCompile(`^[a-zA-Z0-9*][a-zA-Z0-9._+*-]*$`)

// InstalledMatching returns the installed packages that match one of the patterns, sorted.
func InstalledMatching(ctx context.Context, pkgManager string, patterns []string) ([]string, error) {
	for _, p := range patterns {
		if !excludePatternRe.MatchString(p) {
			return nil, fmt.Errorf("invalid package pattern %q", logutil.Sanitize(p))
		}
	}
	installed, err := installedNames(ctx, pkgManager)
	if err != nil {
		return nil, fmt.Errorf("could not list the installed packages: %w", err)
	}
	return matchNames(patterns, installed), nil
}

func matchNames(patterns, names []string) []string {
	var out []string
	for _, n := range names {
		if slices.ContainsFunc(patterns, func(p string) bool {
			ok, err := path.Match(p, n)
			return err == nil && ok
		}) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func installedNames(ctx context.Context, pkgManager string) ([]string, error) {
	var name string
	var args []string
	switch pkgManager {
	case "apt":
		name, args = "dpkg-query", []string{"-W", "-f", "${Status} ${Package}\\n"}
	case "dnf", "yum", "zypper":
		name, args = "rpm", []string{"-qa", "--qf", "%{NAME}\\n"}
	case "pacman":
		name, args = "pacman", []string{"-Qq"}
	case "apk":
		name, args = "apk", []string{"info"}
	case "pkg":
		name, args = GetPkgBinaryPath(), []string{"query", "%n"}
	default:
		return nil, fmt.Errorf("unknown package manager %q", pkgManager)
	}
	ctx, cancel := context.WithTimeout(ctx, collectorTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = commandKillDelay
	out, err := cmd.Output()
	if err != nil {
		return nil, commandError(name, err)
	}
	names := parseInstalledNames(pkgManager, string(out))
	if len(names) == 0 {
		return nil, errors.New(name + " listed no packages")
	}
	if pkgManager == "pkg" {
		// The base system is reported as a package too.
		names = append(names, "freebsd-base")
	}
	return names, nil
}

func parseInstalledNames(pkgManager, out string) []string {
	var names []string
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// dpkg also lists removed packages whose configuration files remain.
		if pkgManager == "apt" && (len(fields) != 4 || fields[2] == "not-installed" || fields[2] == "config-files") {
			continue
		}
		names = append(names, fields[len(fields)-1])
	}
	return names
}

// ExcludeConfig writes the temporary configuration that makes apt or zypper leave packages
// alone, and returns the environment that applies it. Nothing on the host itself changes, so
// a run that is cut off cannot leave a package held back.
func ExcludeConfig(pkgManager string, excluded []string) (env []string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "patchmon-exclude-")
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	// apt's download helpers run as another user and read the configuration too.
	if err = os.Chmod(dir, 0o755); err == nil { // #nosec G302 -- holds no secrets
		if pkgManager == "zypper" {
			env, err = zypperExcludeConfig("/", dir, excluded)
		} else {
			env, err = aptExcludeConfig("/", dir, os.Getenv("APT_CONFIG"), excluded)
		}
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return env, cleanup, nil
}

func writeExcludeFile(name, content string) error {
	return os.WriteFile(name, []byte(content), 0o644) // #nosec G306 -- apt's _apt user has to read it
}

func readOptional(name string) (string, error) {
	b, err := os.ReadFile(name) // #nosec G304 -- fixed system configuration paths
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

// aptExcludeConfig pins the packages below zero, so that apt has no version to install. The
// first pin of a package wins, so ours come before the host's own.
func aptExcludeConfig(root, dir, existingConfig string, excluded []string) ([]string, error) {
	own, err := readOptional(filepath.Join(root, "etc/apt/preferences"))
	if err != nil {
		return nil, err
	}
	var pins strings.Builder
	for _, n := range excluded {
		fmt.Fprintf(&pins, "Package: %s\nPin: release *\nPin-Priority: -1\n\n", n)
	}
	preferences := filepath.Join(dir, "preferences")
	if err := writeExcludeFile(preferences, pins.String()+own); err != nil {
		return nil, err
	}
	conf := fmt.Sprintf("Dir::Etc::Preferences %q;\n", preferences)
	if existingConfig != "" {
		conf = fmt.Sprintf("#include %q;\n", existingConfig) + conf
	}
	file := filepath.Join(dir, "apt.conf")
	return []string{"APT_CONFIG=" + file}, writeExcludeFile(file, conf)
}

var zyppLocksPathRe = regexp.MustCompile(`(?m)^\s*locksfile\.path\s*=\s*(\S+)`)

// zypperExcludeConfig points libzypp at a copy of its locks that also holds the packages.
func zypperExcludeConfig(root, dir string, excluded []string) ([]string, error) {
	conf, err := zyppConf(root)
	if err != nil {
		return nil, err
	}
	locksPath := filepath.Join(root, "etc/zypp/locks")
	if m := zyppLocksPathRe.FindAllStringSubmatch(conf, -1); m != nil {
		locksPath = filepath.Join(root, m[len(m)-1][1])
	}
	locks, err := readOptional(locksPath)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(locks)
	for _, n := range excluded {
		fmt.Fprintf(&b, "\n\ntype: package\nmatch_type: glob\ncase_sensitive: on\nsolvable_name: %s\n", n)
	}
	b.WriteString("\n")
	file, locksFile := filepath.Join(dir, "zypp.conf"), filepath.Join(dir, "locks")
	if err := writeExcludeFile(locksFile, b.String()); err != nil {
		return nil, err
	}
	return []string{"ZYPP_CONF=" + file}, writeExcludeFile(file, conf+"\n[main]\nlocksfile.path = "+locksFile+"\n")
}

// zyppConf reads the configuration libzypp would use. Newer versions ship it below /usr/etc
// with drop-ins, and ignore the drop-ins once ZYPP_CONF names a file.
func zyppConf(root string) (string, error) {
	conf, err := readOptional(filepath.Join(root, "etc/zypp/zypp.conf"))
	if err != nil {
		return "", err
	}
	if conf == "" {
		if conf, err = readOptional(filepath.Join(root, "usr/etc/zypp/zypp.conf")); err != nil {
			return "", err
		}
	}
	dropIns := map[string]string{}
	for _, d := range []string{"usr/etc/zypp/zypp.conf.d", "etc/zypp/zypp.conf.d"} {
		files, err := filepath.Glob(filepath.Join(root, d, "*.conf"))
		if err != nil {
			return "", err
		}
		for _, f := range files {
			dropIns[filepath.Base(f)] = f
		}
	}
	names := make([]string, 0, len(dropIns))
	for n := range dropIns {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		c, err := readOptional(dropIns[n])
		if err != nil {
			return "", err
		}
		conf += "\n" + c
	}
	return conf, nil
}

// AptPlanTouches returns the excluded packages that an apt-get -s run would install or remove.
func AptPlanTouches(output string, excluded []string) []string {
	var out []string
	for line := range strings.Lines(output) {
		f := strings.Fields(line)
		if len(f) < 2 || (f[0] != "Inst" && f[0] != "Remv") {
			continue
		}
		name, _, _ := strings.Cut(f[1], ":")
		if slices.Contains(excluded, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
