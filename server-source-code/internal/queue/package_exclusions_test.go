package queue

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/google/uuid"
)

func (f *scheduleFixture) exclude(patterns []string, change func(*db.CreatePackageExclusionParams)) {
	f.t.Helper()
	p := db.CreatePackageExclusionParams{ID: uuid.New().String(), Name: "Rule", Patterns: patterns, HostIds: []string{}, HostGroupIds: []string{}}
	change(&p)
	if _, err := f.d.Queries.CreatePackageExclusion(context.Background(), p); err != nil {
		f.t.Fatal(err)
	}
}

func TestPatchScheduleLeavesOutExcludedSecurityUpdates(t *testing.T) {
	f := newScheduleFixture(t)
	some, only, windows := f.host("Debian", "apt", "2.2.0"), f.host("Debian", "apt", "2.2.0"), f.host("Windows Server 2022", "", "2.2.0")
	f.update(some, "openssl", true, nil)
	f.update(some, "postgresql-16", true, nil)
	f.update(only, "postgresql-15", true, nil)
	guid := "0f1e2d3c-aaaa-4bbb-8ccc-1234567890ab"
	f.update(windows, "postgresql for Windows", true, &guid)
	f.exclude([]string{"postgresql*"}, func(p *db.CreatePackageExclusionParams) { p.AllHosts = true })
	id := f.schedule(func(p *db.CreatePatchScheduleParams) {
		p.HostIds, p.SecurityOnly = []string{some, only, windows}, true
	})
	f.tick()
	if r := f.run(some); string(r.PackageNames) != `["openssl"]` {
		t.Errorf("packages = %s", r.PackageNames)
	}
	if _, r := f.state(id); r.Started != 2 || r.UpToDate != 1 {
		t.Errorf("result = %+v", r)
	}
}

func TestLeaveOutExcluded(t *testing.T) {
	f := newScheduleFixture(t)
	host, other := f.host("Debian", "apt", "2.2.0"), f.host("Debian", "apt", "2.2.0")
	f.exec(`INSERT INTO host_groups (id, name, updated_at) VALUES ('g', 'Production', NOW())`)
	f.exec(`INSERT INTO host_group_memberships (id, host_id, host_group_id) VALUES ('m', $1, 'g')`, host)
	f.exclude([]string{"postgresql*", "docker-ce"}, func(p *db.CreatePackageExclusionParams) { p.HostGroupIds = []string{"g"} })
	f.exclude([]string{"docker-ce", "nginx"}, func(p *db.CreatePackageExclusionParams) { p.HostIds = []string{host} })
	runs := store.NewPatchRunsStore(f.d)
	h := &RunPatchHandler{patchRuns: runs, log: f.h.log}
	rules := []string{"docker-ce", "nginx", "postgresql*"}
	single := "docker-ce"

	for _, tc := range []struct {
		name         string
		host         string
		patchType    string
		packageName  *string
		packageNames []string
		include      bool
		want         []string
		wantRules    []string
		wantErr      error
	}{
		{name: "all updates", host: host, patchType: "patch_all", wantRules: rules},
		{name: "selection", host: host, patchType: "patch_package", packageNames: []string{"vim", "postgresql-16"}, want: []string{"vim"}, wantRules: rules},
		{name: "selected anyway", host: host, patchType: "patch_package", packageNames: []string{"vim", "nginx"}, include: true, want: []string{"vim", "nginx"}, wantRules: rules},
		{name: "only excluded", host: host, patchType: "patch_package", packageName: &single, wantErr: store.ErrOnlyExcludedPackages},
		{name: "another host", host: other, patchType: "patch_package", packageNames: []string{"nginx"}, want: []string{"nginx"}},
	} {
		id, err := runs.CreateRun(context.Background(), "", tc.host, "j", tc.patchType, nil, nil, nil, false, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		p := RunPatchPayload{HostID: tc.host, PatchRunID: id, PatchType: tc.patchType, PackageName: tc.packageName, PackageNames: tc.packageNames}
		got, err := h.leaveOutExcluded(context.Background(), &p, tc.include)
		if !errors.Is(err, tc.wantErr) || !slices.Equal(got, tc.wantRules) {
			t.Errorf("%s: %q, %v", tc.name, got, err)
		}
		if err == nil && !slices.Equal(p.PackageNames, tc.want) {
			t.Errorf("%s: packages = %q, want %q", tc.name, p.PackageNames, tc.want)
		}
		run, err := runs.GetByID(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if tc.wantErr == nil && !slices.Equal(run.ExcludedPackages, tc.wantRules) {
			t.Errorf("%s: the run records %q", tc.name, run.ExcludedPackages)
		}
		f.exec(`DELETE FROM patch_runs WHERE id = $1`, id)
	}
}

func TestPatchRunCleanupFindsAgentsWithoutExclusions(t *testing.T) {
	f := newScheduleFixture(t)
	runs := store.NewPatchRunsStore(f.d)
	add := func(excluded []string, started bool) string {
		id, err := runs.CreateRun(context.Background(), "", f.host("Debian", "apt", "2.2.0"), "j", "patch_all", nil, nil, nil, false, nil, nil, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := runs.SetExcludedPackages(context.Background(), id, excluded); err != nil {
			t.Fatal(err)
		}
		f.exec(`UPDATE patch_runs SET status = 'running', updated_at = NOW() - INTERVAL '6 minutes', started_at = CASE WHEN $2 THEN NOW() END WHERE id = $1`, id, started)
		return id
	}
	ignored, started, normal := add([]string{"pg"}, false), add([]string{"pg"}, true), add([]string{}, false)
	if err := NewPatchRunCleanupHandler(f.d, nil, f.h.log, func() int { return 30 }).cleanupDB(context.Background(), f.d, 30, ""); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{ignored: "failed", started: "running", normal: "running"} {
		run, err := runs.GetByID(context.Background(), id)
		if err != nil || run.Status != want {
			t.Errorf("status = %s, want %s (%v)", run.Status, want, err)
		}
	}
}
