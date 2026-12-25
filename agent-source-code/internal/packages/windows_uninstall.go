package packages

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"patchmon-agent/internal/winexec"
)

const (
	dismListTimeout   = 10 * time.Minute
	wuaHideTimeout    = 10 * time.Minute
	dismRestartNeeded = 3010
	dismPermanent     = 0x800F0825
	dismNotApplicable = 0x800F080D
	dismPending       = 0x800F082F
)

// Set by tests.
var (
	wuaLockTimeout = 10 * time.Minute
	wuaLockPoll    = time.Second
)

// UpdateUninstaller removes installed Windows updates through DISM.
type UpdateUninstaller struct {
	run         func(ctx context.Context, log func(string), name string, args ...string) (code uint32, out string, err error)
	setHidden   func(ctx context.Context, kb string, hidden bool, log func(string)) error
	blockedPath string
	log         func(string)
}

// NewUpdateUninstaller returns an uninstaller that writes what it does to log.
func NewUpdateUninstaller(log func(string)) *UpdateUninstaller {
	return &UpdateUninstaller{run: runSystemTool, setHidden: setWUAHidden, blockedPath: blockedUpdatesPath(), log: log}
}

// Uninstall removes the update with the given KB number. With block it also stops Windows
// from offering the update again. rebootRequired is true when a restart completes the removal.
func (u *UpdateUninstaller) Uninstall(ctx context.Context, kb string, block bool) (rebootRequired bool, err error) {
	kb, ok := KBNumber(kb)
	if !ok {
		return false, errors.New("invalid KB number")
	}
	if err := lockWindowsUpdate(ctx, u.log); err != nil {
		return false, err
	}
	defer wuaMu.Unlock()
	defer invalidateWindowsUpdatesCache()

	u.log("Looking for the installed packages of KB" + kb + "...\n")
	pkgs, err := u.findPackages(ctx, kb)
	if err != nil {
		return false, err
	}
	for _, p := range pkgs {
		u.log("Removing " + p + "...\n")
		code, _, err := u.run(ctx, u.log, "dism.exe", "/Online", "/English", "/NoRestart", "/Remove-Package", "/PackageName:"+p)
		if err != nil {
			return rebootRequired, fmt.Errorf("remove %s: %w", p, err)
		}
		switch code {
		case 0:
		case dismRestartNeeded:
			rebootRequired = true
		default:
			return rebootRequired, dismError(kb, code)
		}
	}
	if block {
		if err := setUpdateBlocked(u.blockedPath, kb, true); err != nil {
			return rebootRequired, fmt.Errorf("KB%s was removed, but blocking it failed: %w", kb, err)
		}
		if err := u.hide(ctx, kb, true); err != nil {
			u.log("Windows Update could not be asked to hide KB" + kb + " yet (" + err.Error() + "). The agent retries at every report.\n")
		}
		u.log("KB" + kb + " is blocked and will not be installed again.\n")
	}
	if rebootRequired {
		u.log("KB" + kb + " was removed. Restart the host to finish.\n")
	} else {
		u.log("KB" + kb + " was removed.\n")
	}
	return rebootRequired, nil
}

// Unblock lets Windows offer the update again.
func (u *UpdateUninstaller) Unblock(ctx context.Context, kb string) error {
	kb, ok := KBNumber(kb)
	if !ok {
		return errors.New("invalid KB number")
	}
	if err := lockWindowsUpdate(ctx, u.log); err != nil {
		return err
	}
	defer wuaMu.Unlock()
	defer invalidateWindowsUpdatesCache()
	// Off the list first: the next report would otherwise hide the update again.
	if err := setUpdateBlocked(u.blockedPath, kb, false); err != nil {
		return err
	}
	if err := u.hide(ctx, kb, false); err != nil {
		// Back on the list, so the host still matches the server, which keeps it blocked.
		return errors.Join(fmt.Errorf("show KB%s in Windows Update again: %w", kb, err), setUpdateBlocked(u.blockedPath, kb, true))
	}
	u.log("KB" + kb + " can be installed again.\n")
	return nil
}

// lockWindowsUpdate takes the lock shared with patch runs and the inventory search, because
// Windows services one change at a time. It gives up when a patch run keeps holding it.
func lockWindowsUpdate(ctx context.Context, log func(string)) error {
	if wuaMu.TryLock() {
		return nil
	}
	log("Waiting for another Windows Update operation on this host...\n")
	ctx, cancel := context.WithTimeout(ctx, wuaLockTimeout)
	defer cancel()
	t := time.NewTicker(wuaLockPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("another Windows Update operation is still running on this host")
		case <-t.C:
			if wuaMu.TryLock() {
				return nil
			}
		}
	}
}

func (u *UpdateUninstaller) hide(ctx context.Context, kb string, hidden bool) error {
	ctx, cancel := context.WithTimeout(ctx, wuaHideTimeout)
	defer cancel()
	return u.setHidden(ctx, kb, hidden, u.log)
}

type dismPackage struct {
	identity string
	state    string
}

func (u *UpdateUninstaller) findPackages(ctx context.Context, kb string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, dismListTimeout)
	defer cancel()
	code, out, err := u.run(ctx, nil, "dism.exe", "/Online", "/English", "/Get-Packages", "/Format:List")
	if err != nil {
		return nil, fmt.Errorf("list installed packages: %w", err)
	}
	if code != 0 {
		return nil, fmt.Errorf("list installed packages: DISM failed with 0x%08X", code)
	}
	var found []dismPackage
	var rollups []dismPackage
	named := regexp.MustCompile(`(?i)^Package_for_KB0*` + kb + `(_[^~]*)?~`)
	for _, p := range parseDISMPackages(out) {
		switch {
		case named.MatchString(p.identity):
			found = append(found, p)
		case rollupPackagePattern.MatchString(p.identity):
			rollups = append(rollups, p)
		}
	}
	// Cumulative updates do not carry their KB in the package name, only in the details.
	if len(found) == 0 {
		mentions := regexp.MustCompile(`(^|\D)0*` + kb + `(\D|$)`)
		for _, p := range rollups {
			code, out, err := u.run(ctx, nil, "dism.exe", "/Online", "/English", "/Get-PackageInfo", "/PackageName:"+p.identity)
			if err != nil {
				return nil, fmt.Errorf("read details of %s: %w", p.identity, err)
			}
			if code != 0 {
				continue
			}
			info := dismFields(out)
			if mentions.MatchString(info["Description"]) || mentions.MatchString(info["Support Information"]) {
				found = append(found, p)
			}
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("KB%s was not found among the packages Windows can remove. Updates for Office, SQL Server and similar products are removed as programs instead", kb)
	}
	var removable []string
	state := ""
	for _, p := range found {
		state = p.state
		if p.state == "Installed" || p.state == "Install Pending" {
			removable = append(removable, p.identity)
		}
	}
	if len(removable) > 0 {
		return removable, nil
	}
	switch state {
	case "Uninstall Pending":
		return nil, fmt.Errorf("KB%s is already removed and only waits for a restart", kb)
	case "Superseded":
		return nil, fmt.Errorf("KB%s was replaced by a newer update. Uninstall that one instead", kb)
	}
	return nil, fmt.Errorf("KB%s cannot be removed in its current state (%s)", kb, state)
}

var rollupPackagePattern = regexp.MustCompile(`(?i)^Package_for_(RollupFix|DotNetRollup|ServicingStack)[^~]*~`)

func parseDISMPackages(out string) []dismPackage {
	var pkgs []dismPackage
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Package Identity":
			pkgs = append(pkgs, dismPackage{identity: strings.TrimSpace(value)})
		case "State":
			if len(pkgs) > 0 {
				pkgs[len(pkgs)-1].state = strings.TrimSpace(value)
			}
		}
	}
	return pkgs
}

func dismFields(out string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		if key, value, ok := strings.Cut(line, " : "); ok {
			if key = strings.TrimSpace(key); fields[key] == "" {
				fields[key] = strings.TrimSpace(value)
			}
		}
	}
	return fields
}

func dismError(kb string, code uint32) error {
	switch code {
	case dismPermanent:
		return fmt.Errorf("Windows marks KB%s as permanent, so it cannot be uninstalled (0x%08X)", kb, code) //nolint:staticcheck // Shown to the user as is; Windows is a proper noun.
	case dismNotApplicable:
		return fmt.Errorf("KB%s is not installed (0x%08X)", kb, code)
	case dismPending:
		return fmt.Errorf("another change is waiting for a restart; restart the host, then uninstall KB%s again (0x%08X)", kb, code)
	}
	return fmt.Errorf("DISM could not remove KB%s (0x%08X)", kb, code)
}

func runSystemTool(ctx context.Context, log func(string), name string, args ...string) (uint32, string, error) {
	cmd := exec.CommandContext(ctx, winexec.SystemTool(name), args...)
	hideWindow(cmd)
	cmd.WaitDelay = childWaitDelay
	lines := newLineLogger(log, 4<<20)
	w := &lockedWriter{w: lines}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	lines.Flush()
	if ctx.Err() != nil {
		return 0, lines.Output(), ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return uint32(ee.ExitCode()), lines.Output(), nil
	}
	return 0, lines.Output(), err
}

func setWUAHidden(ctx context.Context, kb string, hidden bool, log func(string)) error {
	op := "unhide"
	if hidden {
		op = "hide"
	}
	_, err := wuaScriptBackend{}.exec(ctx, wuaRequest{Op: op, Blocked: []string{kb}}, log)
	return err
}

// RestartWindows schedules a planned restart. Users who are signed in see the message.
func RestartWindows(ctx context.Context, delay time.Duration, log func(string)) error {
	return restartWindows(ctx, delay, log, runSystemTool)
}

func restartWindows(ctx context.Context, delay time.Duration, log func(string), run func(context.Context, func(string), string, ...string) (uint32, string, error)) error {
	seconds := fmt.Sprintf("%d", int(delay/time.Second))
	code, _, err := run(ctx, log, "shutdown.exe", "/r", "/t", seconds, "/d", "p:0:0", "/c", "Patchhaven is restarting this computer in "+seconds+" seconds.")
	if err != nil {
		return err
	}
	switch code {
	case 0:
		return nil
	case 1190:
		return errors.New("a restart or shutdown is already scheduled on this host")
	}
	return fmt.Errorf("shutdown.exe failed with exit code %d", code)
}
