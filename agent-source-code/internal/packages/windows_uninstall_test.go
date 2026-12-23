package packages

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const dismListFixture = `
Deployment Image Servicing and Management tool
Version: 10.0.20348.681

Packages listing:

Package Identity : Package_for_KB5005039~31bf3856ad364e35~amd64~~10.0.1.2
State : Installed
Release Type : Security Update
Install Time : 9/14/2021 7:02 AM

Package Identity : Package_1_for_KB5005039~31bf3856ad364e35~amd64~~10.0.1.2
State : Installed

Package Identity : Package_for_KB50050391~31bf3856ad364e35~amd64~~10.0.1.2
State : Installed

Package Identity : Package_for_RollupFix~31bf3856ad364e35~amd64~~20348.681.1.8
State : Superseded

Package Identity : Package_for_RollupFix~31bf3856ad364e35~amd64~~20348.2113.1.9
State : Installed

Package Identity : Package_for_ServicingStack_1960~31bf3856ad364e35~amd64~~20348.1960.1.1
State : Installed

The operation completed successfully.
`

type fakeDISM struct {
	removed    []string
	removeCode uint32
	hidden     []string
	hideErr    error
}

func (f *fakeDISM) run(_ context.Context, _ func(string), name string, args ...string) (uint32, string, error) {
	if name != "dism.exe" {
		return 0, "", errors.New("unexpected program " + name)
	}
	if !slices.Contains(args, "/Online") || !slices.Contains(args, "/English") {
		return 0, "", errors.New("DISM needs /Online and /English")
	}
	pkg := strings.TrimPrefix(args[len(args)-1], "/PackageName:")
	switch {
	case slices.Contains(args, "/Get-Packages"):
		return 0, strings.ReplaceAll(dismListFixture, "\n", "\r\n"), nil
	case slices.Contains(args, "/Get-PackageInfo"):
		kb := map[string]string{"20348.681.1.8": "5013944", "20348.2113.1.9": "5032198", "20348.1960.1.1": "5030216"}[pkg[strings.LastIndex(pkg, "~")+1:]]
		return 0, "Package Identity : " + pkg + "\r\nDescription : Fix for KB" + kb + "\r\nSupport Information : https://support.microsoft.com/help/" + kb + "\r\n", nil
	case slices.Contains(args, "/Remove-Package"):
		if !slices.Contains(args, "/NoRestart") {
			return 0, "", errors.New("removal must not restart the host by itself")
		}
		f.removed = append(f.removed, pkg)
		return f.removeCode, "", nil
	}
	return 87, "", nil
}

func newTestUninstaller(t *testing.T, f *fakeDISM) *UpdateUninstaller {
	return &UpdateUninstaller{
		run: f.run,
		setHidden: func(_ context.Context, kb string, hidden bool, _ func(string)) error {
			f.hidden = append(f.hidden, map[bool]string{true: "+", false: "-"}[hidden]+kb)
			return f.hideErr
		},
		blockedPath: filepath.Join(t.TempDir(), "blocked.json"),
		log:         func(string) {},
	}
}

func TestUninstallFindsThePackage(t *testing.T) {
	for _, tc := range []struct{ name, kb, want string }{
		{"named after the KB", "KB5005039", "Package_for_KB5005039~31bf3856ad364e35~amd64~~10.0.1.2"},
		{"cumulative update", "5032198", "Package_for_RollupFix~31bf3856ad364e35~amd64~~20348.2113.1.9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeDISM{removeCode: dismRestartNeeded}
			reboot, err := newTestUninstaller(t, f).Uninstall(context.Background(), tc.kb, false)
			if err != nil {
				t.Fatal(err)
			}
			if !reboot {
				t.Error("exit code 3010 must report a restart")
			}
			if !slices.Equal(f.removed, []string{tc.want}) {
				t.Errorf("removed %q, want only %q", f.removed, tc.want)
			}
			if len(f.hidden) != 0 {
				t.Errorf("update hidden without being asked to: %v", f.hidden)
			}
		})
	}
}

func TestUninstallRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, kb string
		code     uint32
		want     string
	}{
		{"unknown", "KB9999999", 0, "was not found"},
		{"superseded", "KB5013944", 0, "replaced by a newer update"},
		{"permanent", "KB5030216", dismPermanent, "permanent"},
		{"other failure", "KB5005039", 0x800F0922, "0x800F0922"},
		{"not a KB", "KB1; shutdown /s", 0, "invalid KB number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newTestUninstaller(t, &fakeDISM{removeCode: tc.code})
			_, err := u.Uninstall(context.Background(), tc.kb, true)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if got := readBlockedUpdates(u.blockedPath); len(got) != 0 {
				t.Errorf("blocked %v although nothing was removed", got)
			}
		})
	}
}

func TestBlockSurvivesAFailedHideAndUnblockClearsIt(t *testing.T) {
	f := &fakeDISM{hideErr: errors.New("busy")}
	u := newTestUninstaller(t, f)
	if _, err := u.Uninstall(context.Background(), "KB5005039", true); err != nil {
		t.Fatalf("the update was removed, so a failed hide must not fail the command: %v", err)
	}
	if got := readBlockedUpdates(u.blockedPath); !slices.Equal(got, []string{"5005039"}) {
		t.Fatalf("blocked = %v", got)
	}
	if err := u.Unblock(context.Background(), "KB5005039"); err == nil {
		t.Fatal("unblock must fail while Windows still hides the update")
	}
	if got := readBlockedUpdates(u.blockedPath); len(got) != 1 {
		t.Fatalf("a failed unblock dropped the block: %v", got)
	}
	f.hideErr = nil
	if err := u.Unblock(context.Background(), "5005039"); err != nil {
		t.Fatal(err)
	}
	if got := readBlockedUpdates(u.blockedPath); len(got) != 0 {
		t.Fatalf("still blocked: %v", got)
	}
	if want := []string{"+5005039", "-5005039", "-5005039"}; !slices.Equal(f.hidden, want) {
		t.Errorf("hide calls = %v, want %v", f.hidden, want)
	}
}

func TestBlockedKBsAssignmentIgnoresTamperedEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "b.json")
	for _, kb := range []string{"5005039", "'); evil #"} {
		if err := setUpdateBlocked(path, kb, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := blockedKBsAssignment(readBlockedUpdates(path)); got != "$blockedKBs = @('5005039')\n" {
		t.Errorf("assignment = %q", got)
	}
	if got := blockedKBsAssignment(nil); got != "$blockedKBs = @()\n" {
		t.Errorf("empty assignment = %q", got)
	}
}

func TestRestartWindows(t *testing.T) {
	var got []string
	code := uint32(0)
	run := func(_ context.Context, _ func(string), name string, args ...string) (uint32, string, error) {
		got = append([]string{name}, args...)
		return code, "", nil
	}
	if err := restartWindows(context.Background(), 30*time.Second, nil, run); err != nil {
		t.Fatal(err)
	}
	if want := []string{"shutdown.exe", "/r", "/t", "30"}; !slices.Equal(got[:4], want) {
		t.Errorf("ran %v", got)
	}
	code = 1190
	if err := restartWindows(context.Background(), time.Second, nil, run); err == nil || !strings.Contains(err.Error(), "already scheduled") {
		t.Errorf("err = %v", err)
	}
}

func TestUninstallGivesUpWhenAPatchRunHoldsTheLock(t *testing.T) {
	prevTimeout, prevPoll := wuaLockTimeout, wuaLockPoll
	wuaLockTimeout, wuaLockPoll = 50*time.Millisecond, 5*time.Millisecond
	defer func() { wuaLockTimeout, wuaLockPoll = prevTimeout, prevPoll }()
	wuaMu.Lock()
	f := &fakeDISM{}
	u := newTestUninstaller(t, f)
	_, err := u.Uninstall(context.Background(), "KB5005039", false)
	wuaMu.Unlock()
	if err == nil || len(f.removed) != 0 {
		t.Fatalf("err = %v, removed %v", err, f.removed)
	}
	if _, err := u.Uninstall(context.Background(), "KB5005039", false); err != nil {
		t.Fatalf("the lock was not usable afterwards: %v", err)
	}
}
