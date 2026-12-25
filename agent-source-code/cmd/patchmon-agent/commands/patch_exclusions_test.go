package commands

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"patchmon-agent/internal/packages"
)

func TestPatchExclusionArgs(t *testing.T) {
	none, some := patchExclusions{}, patchExclusions{names: []string{"docker-ce", "pg"}}
	if none.dnfArgs() != nil || none.pacmanArgs() != nil {
		t.Error("a run without exclusions must keep its command line")
	}
	if got, want := strings.Join(some.dnfArgs(), " "), "--setopt=best=False --setopt=skip_broken=True --exclude=docker-ce --exclude=pg"; got != want {
		t.Errorf("dnf: %q, want %q", got, want)
	}
	if got, want := strings.Join(some.pacmanArgs(), " "), "--ignore docker-ce,pg --ask 17"; got != want {
		t.Errorf("pacman: %q, want %q", got, want)
	}
}

func TestPlanApt(t *testing.T) {
	x := patchExclusions{names: []string{"pg"}}
	// "tied" needs a newer pg, "puller" would drag it along.
	simulate := func(args ...string) (string, error) {
		line := strings.Join(args, " ")
		switch {
		case !strings.HasPrefix(line, "-s "):
			t.Fatalf("not a simulation: %s", line)
		case strings.Contains(line, "tied"):
			return "E: Unable to correct problems", errors.New("exit status 100")
		case strings.Contains(line, "puller"):
			return "Inst puller [1] (2 x)\nInst pg [1] (2 x)\n", nil
		}
		return "Inst free [1] (2 x)\n", nil
	}
	var notes []string
	note := func(s string) { notes = append(notes, s) }

	got, err := x.planApt(simulate, note, "patch_package", []string{"tied", "free", "puller"})
	if err != nil || !slices.Equal(got, []string{"free"}) {
		t.Errorf("got %q, %v", got, err)
	}
	if len(notes) != 1 || !strings.HasSuffix(notes[0], ": tied, puller") {
		t.Errorf("notes = %q", notes)
	}
	if _, err := x.planApt(simulate, note, "patch_package", []string{"tied"}); !errors.Is(err, errOnlyWithExcluded) {
		t.Errorf("only tied: err = %v", err)
	}
	if _, err := x.planApt(simulate, note, "patch_all", nil); err != nil {
		t.Errorf("patch_all: %v", err)
	}
	overridden := func(...string) (string, error) { return "Inst pg [1] (2 x)\n", nil }
	if _, err := x.planApt(overridden, note, "patch_all", nil); err == nil || !strings.Contains(err.Error(), "apt would change pg") {
		t.Errorf("patch_all with a stronger pin: err = %v", err)
	}
	if got, err := (patchExclusions{}).planApt(nil, nil, "patch_package", []string{"a"}); err != nil || !slices.Equal(got, []string{"a"}) {
		t.Errorf("without exclusions: %q, %v", got, err)
	}
}

func TestRunAPKPatchLeavesExcludedPackagesAlone(t *testing.T) {
	const ignore = " --ignore busybox"
	f := &fakeAPK{
		inv:       apkTestInventory(""),
		responses: map[string][]fakeAPKResponse{apkSimulateAll + ignore: {{out: apkHeldBusyboxPlan}}},
	}
	io := f.io()
	io.exclude = patchExclusions{names: []string{"busybox"}}
	if err := runAPKPatch(io, "patch_all", nil, false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"update --wait 30", apkSimulateAll + ignore, apkUpgradeAll + ignore}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
}

func TestRunAPKPatchRefusesPlanWithExcludedPackage(t *testing.T) {
	f := &fakeAPK{
		inv:       apkTestInventory(""),
		responses: map[string][]fakeAPKResponse{apkSimulateAll + " --ignore libssl3": {{out: apkHeldBusyboxPlan}}},
	}
	io := f.io()
	io.exclude = patchExclusions{names: []string{"libssl3"}}
	err := runAPKPatch(io, "patch_all", nil, false)
	if err == nil || !strings.Contains(err.Error(), "apk would change libssl3") {
		t.Fatalf("err = %v", err)
	}
	if f.ran("upgrade --no-progress --wait") != 0 {
		t.Errorf("the plan was applied: %q", f.calls)
	}
}

func TestRunZypperPatchNeedsItsExclusionsAccepted(t *testing.T) {
	f := &fakeZypper{t: t, locks: []packages.ZypperLock{{Name: "kernel*", Type: "package"}}}
	io := f.io()
	io.exclude = patchExclusions{names: []string{"docker"}}
	err := runZypperPatch(io, "patch_all", nil, false)
	if err == nil || !strings.Contains(err.Error(), "did not accept the exclusion of docker") {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("only the refresh may run: %q", f.calls)
	}
}

func TestRunAPKPatchDropsSelectedPackagesThatNeedAnExcludedOne(t *testing.T) {
	inv := apkTestInventory("")
	inv.Origin = nil
	drags := fakeAPKResponse{out: "(1/2) Upgrading libcrypto3 (1 -> 2)\n(2/2) Upgrading libssl3 (1 -> 2)\nOK: 8 MiB in 16 packages\n"}
	f := &fakeAPK{inv: inv, responses: map[string][]fakeAPKResponse{
		apkSimulateAll + " libssl3 busybox": {drags},
		apkSimulateAll + " libssl3":         {drags},
	}}
	io := f.io()
	io.exclude = patchExclusions{names: []string{"libcrypto3"}}
	if err := runAPKPatch(io, "patch_package", []string{"libssl3", "busybox"}, false); err != nil {
		t.Fatal(err)
	}
	// The rejected plans must not show up in the output, from which the server reads the plan.
	if want := []string{"update --wait 30", apkSimulateAll + " busybox", apkUpgradeAll + " busybox"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
}
