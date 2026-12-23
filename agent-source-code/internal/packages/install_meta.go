package packages

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"patchmon-agent/pkg/models"

	"github.com/sirupsen/logrus"
)

const (
	dpkgInfoDir    = "/var/lib/dpkg/info"
	pacmanLocalDir = "/var/lib/pacman/local"
)

// installMeta is what the inventory shows about an installed package beyond its version.
type installMeta struct {
	installedAt string
	publisher   string
}

// addInstallMeta fills in install dates and publishers on Linux and FreeBSD; Windows rows
// already carry theirs. It is best effort: the fields stay empty when the query fails.
// Alpine records neither, so its rows keep them empty.
func addInstallMeta(logger *logrus.Logger, packageManager string, pkgs []models.Package) {
	if len(pkgs) == 0 {
		return
	}
	var meta map[string]installMeta
	var err error
	switch packageManager {
	case "apt":
		meta, err = dpkgInstallMeta(dpkgInfoDir)
	case "dnf", "yum", "zypper":
		meta, err = rpmInstallMeta()
	case "pacman":
		meta, err = pacmanInstallMeta(pacmanLocalDir)
	case "pkg":
		meta, err = freebsdInstallMeta()
	default:
		return
	}
	if err != nil {
		logger.WithError(err).Warn("Could not read package install dates")
	}
	applyInstallMeta(pkgs, meta)
}

func applyInstallMeta(pkgs []models.Package, meta map[string]installMeta) {
	for i := range pkgs {
		if m, ok := meta[pkgs[i].Name]; ok {
			pkgs[i].InstalledAt = m.installedAt
			pkgs[i].Publisher = m.publisher
		}
	}
}

func dpkgInstallMeta(infoDir string) (map[string]installMeta, error) {
	cmd, cancel := boundedCommand(collectorTimeout, "dpkg-query", "-W", "-f", "${Package}\t${Architecture}\t${Maintainer}\n")
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return nil, commandError("dpkg-query", err)
	}
	return parseDpkgInstallMeta(string(out), infoDir), nil
}

// dpkg keeps no install date. It rewrites the package's file list on every install and
// upgrade, so that file's mtime is when the current version was installed.
func parseDpkgInstallMeta(out, infoDir string) map[string]installMeta {
	meta := make(map[string]installMeta)
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || f[0] == "" {
			continue
		}
		m := installMeta{publisher: stripEmail(f[2])}
		for _, name := range []string{f[0] + ".list", f[0] + ":" + f[1] + ".list"} {
			if info, err := os.Stat(filepath.Join(infoDir, name)); err == nil {
				m.installedAt = formatInstallTime(info.ModTime())
				break
			}
		}
		meta[f[0]] = m
	}
	return meta
}

func rpmInstallMeta() (map[string]installMeta, error) {
	cmd, cancel := boundedCommand(collectorTimeout, "rpm", "-qa", "--qf", "%{NAME}\t%{INSTALLTIME}\t%{VENDOR}\n")
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return nil, commandError("rpm -qa", err)
	}
	return parseEpochInstallMeta(string(out)), nil
}

func freebsdInstallMeta() (map[string]installMeta, error) {
	cmd, cancel := boundedCommand(collectorTimeout, GetPkgBinaryPath(), "query", "-a", "%n\t%t\t%m")
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return nil, commandError("pkg query", err)
	}
	return parseEpochInstallMeta(string(out)), nil
}

// parseEpochInstallMeta reads "name<TAB>unix time<TAB>publisher" lines. A package installed
// more than once (kernels) keeps its newest entry.
func parseEpochInstallMeta(out string) map[string]installMeta {
	meta := make(map[string]installMeta)
	newest := make(map[string]int64)
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || f[0] == "" {
			continue
		}
		epoch, _ := strconv.ParseInt(strings.TrimSpace(f[1]), 10, 64)
		if prev, seen := newest[f[0]]; seen && prev >= epoch {
			continue
		}
		newest[f[0]] = epoch
		m := installMeta{publisher: stripEmail(f[2])}
		if epoch > 0 {
			m.installedAt = formatInstallTime(time.Unix(epoch, 0))
		}
		meta[f[0]] = m
	}
	return meta
}

// pacmanInstallMeta reads the local database rather than pacman -Qi, whose dates are localised.
func pacmanInstallMeta(localDir string) (map[string]installMeta, error) {
	entries, err := os.ReadDir(localDir)
	if err != nil {
		return nil, err
	}
	meta := make(map[string]installMeta, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		desc, err := os.ReadFile(filepath.Join(localDir, e.Name(), "desc"))
		if err != nil {
			continue
		}
		fields := pacmanDescFields(string(desc))
		if fields["NAME"] == "" {
			continue
		}
		m := installMeta{publisher: stripEmail(fields["PACKAGER"])}
		if epoch, err := strconv.ParseInt(fields["INSTALLDATE"], 10, 64); err == nil && epoch > 0 {
			m.installedAt = formatInstallTime(time.Unix(epoch, 0))
		}
		meta[fields["NAME"]] = m
	}
	return meta, nil
}

func pacmanDescFields(desc string) map[string]string {
	fields := make(map[string]string)
	lines := strings.Split(desc, "\n")
	for i := 0; i+1 < len(lines); i++ {
		key := strings.TrimSpace(lines[i])
		if len(key) > 2 && strings.HasPrefix(key, "%") && strings.HasSuffix(key, "%") {
			fields[strings.Trim(key, "%")] = strings.TrimSpace(lines[i+1])
		}
	}
	return fields
}

func formatInstallTime(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// normalizeInstallDate accepts the formats the Windows scripts emit and drops anything else:
// installers write InstallDate freely, and a localised date is ambiguous.
func normalizeInstallDate(s string) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.DateOnly, "20060102"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(time.DateOnly)
		}
	}
	return ""
}

// stripEmail turns "Jane Doe <jane@example.org>" into "Jane Doe".
func stripEmail(s string) string {
	s = strings.TrimSpace(s)
	if s == "(none)" {
		return ""
	}
	if i := strings.LastIndex(s, "<"); i > 0 && strings.HasSuffix(s, ">") {
		return strings.TrimSpace(s[:i])
	}
	return s
}
