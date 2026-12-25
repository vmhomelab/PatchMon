package commands

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"patchmon-agent/internal/packages"
)

var errOnlyWithExcluded = errors.New("none of the selected packages can be updated without an excluded package. Nothing was installed")

// patchExclusions are the installed packages that a run must leave alone. The zero value
// excludes nothing.
type patchExclusions struct {
	names []string
	env   []string
}

// newPatchExclusions finds the installed packages that the patterns exclude. A package that
// is also selected by name was chosen on purpose, so it is not excluded.
func newPatchExclusions(ctx context.Context, pkgManager string, patterns, selected []string, ucsUpgrade bool) (x patchExclusions, cleanup func(), err error) {
	cleanup = func() {}
	if len(patterns) == 0 {
		return x, cleanup, nil
	}
	found, err := packages.InstalledMatching(ctx, pkgManager, patterns)
	if err != nil {
		return x, cleanup, fmt.Errorf("excluded packages: %w. Nothing was installed", err)
	}
	x.names = slices.DeleteFunc(found, func(n string) bool { return slices.Contains(selected, n) })
	if len(x.names) == 0 {
		return x, cleanup, nil
	}
	switch {
	case pkgManager == "pkg":
		return x, cleanup, fmt.Errorf("PatchMon cannot leave out packages on FreeBSD yet, and these are excluded from updates: %s. Nothing was installed", strings.Join(x.names, ", "))
	case ucsUpgrade:
		return x, cleanup, fmt.Errorf("univention-upgrade cannot leave out packages, and these are excluded from updates: %s. Nothing was installed. Select the packages to update instead", strings.Join(x.names, ", "))
	case pkgManager == "apt" || pkgManager == "zypper":
		if x.env, cleanup, err = packages.ExcludeConfig(pkgManager, x.names); err != nil {
			return x, func() {}, fmt.Errorf("excluded packages: %w. Nothing was installed", err)
		}
	}
	return x, cleanup, nil
}

func (x patchExclusions) active() bool { return len(x.names) > 0 }

func (x patchExclusions) note() string {
	return "[patchmon] Excluded from updates and left alone: " + strings.Join(x.names, ", ") + "\n"
}

// dnfArgs leaves the packages out for dnf and yum. Updates that need a newer version of one
// are skipped instead of failing the whole run.
func (x patchExclusions) dnfArgs() []string {
	if !x.active() {
		return nil
	}
	args := []string{"--setopt=best=False", "--setopt=skip_broken=True"}
	for _, n := range x.names {
		args = append(args, "--exclude="+n)
	}
	return args
}

// pacmanArgs leaves the packages out for pacman. --ask 17 reverses the answers --noconfirm
// gives to two questions: an ignored package is not installed as a dependency (1), and
// updates that need it are skipped (16).
func (x patchExclusions) pacmanArgs() []string {
	if !x.active() {
		return nil
	}
	return []string{"--ignore", strings.Join(x.names, ","), "--ask", "17"}
}

// planApt simulates the run and returns the selected packages that can be updated without
// touching an excluded one. An error means that nothing may be installed.
func (x patchExclusions) planApt(simulate func(args ...string) (string, error), note func(string), patchType string, targets []string) ([]string, error) {
	if !x.active() {
		return targets, nil
	}
	if patchType == "patch_all" {
		out, err := simulate(aptUpgradeArgs(true, false)...)
		if err != nil {
			return nil, fmt.Errorf("apt-get -s upgrade failed: %w: %s", err, tail(out))
		}
		if touched := packages.AptPlanTouches(out, x.names); len(touched) > 0 {
			return nil, fmt.Errorf("apt would change %s although it is excluded from updates. Nothing was installed. Check the pins in /etc/apt/preferences.d on the host", strings.Join(touched, ", "))
		}
		return targets, nil
	}
	return x.possibleTargets(targets, note, func(names []string) bool {
		out, err := simulate(aptOnlyUpgradeArgs(true, false, names)...)
		return err == nil && len(packages.AptPlanTouches(out, x.names)) == 0
	})
}

// possibleTargets drops the targets that cannot be updated while the excluded packages stay
// as they are, because one of them must not keep back the others.
func (x patchExclusions) possibleTargets(targets []string, note func(string), possible func([]string) bool) ([]string, error) {
	if possible(targets) {
		return targets, nil
	}
	var kept, dropped []string
	for _, t := range targets {
		if possible([]string{t}) {
			kept = append(kept, t)
		} else {
			dropped = append(dropped, t)
		}
	}
	if len(kept) == 0 {
		return nil, errOnlyWithExcluded
	}
	if len(dropped) > 0 {
		note("Skipped because they cannot be updated while the excluded packages stay as they are: " + strings.Join(dropped, ", "))
	}
	if len(kept) > 1 && !possible(kept) {
		return nil, errors.New("the selected packages cannot be updated together while the excluded packages stay as they are. Nothing was installed")
	}
	return kept, nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 1000 {
		s = "..." + s[len(s)-1000:]
	}
	return s
}

func captureStep(ctx context.Context, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.WaitDelay = patchStepWaitDelay
	out, err := cmd.CombinedOutput()
	return string(out), err
}
