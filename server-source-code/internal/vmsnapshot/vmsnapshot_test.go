package vmsnapshot

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor/proxmoxtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/google/uuid"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

type fixture struct {
	t   *testing.T
	d   *database.DB
	s   *Service
	pve *proxmoxtest.Server
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Setenv("SESSION_SECRET", "test")
	enc, err := util.NewEncryption()
	if err != nil {
		t.Fatal(err)
	}
	// The database keeps milliseconds and rounds, which could put a time just after this one.
	now := time.Now().UTC().Truncate(time.Millisecond)
	f := &fixture{t: t, d: pgtest.OpenEmpty(t), s: New(enc, slog.New(slog.NewTextHandler(io.Discard, nil))), now: now}
	f.s.now = func() time.Time { return f.now }
	f.pve = proxmoxtest.New(t, map[int]*proxmoxtest.Guest{
		100: {Node: "pve1", Type: "qemu", Name: "web", MAC: "BC:24:11:00:00:01"},
		101: {Node: "pve1", Type: "lxc", Name: "db", MAC: "BC:24:11:00:00:02"},
	})
	f.hypervisor("pve")
	return f
}

func (f *fixture) hypervisor(name string) {
	f.t.Helper()
	secret, err := f.s.enc.Encrypt(proxmoxtest.Secret)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.d.Queries.CreateHypervisor(context.Background(), db.CreateHypervisorParams{
		ID: name, Name: name, Kind: "proxmox", Url: f.pve.URL, Username: proxmoxtest.TokenID, Secret: secret, CertFingerprint: f.pve.Fingerprint(),
	}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) host(name, mac string) string {
	f.t.Helper()
	id := uuid.New().String()
	f.exec(`INSERT INTO hosts (id, friendly_name, os_type, os_version, updated_at, api_id, api_key, network_interfaces)
		VALUES ($1, $2, 'ubuntu', '24.04', NOW(), $1, 'key-' || $1, jsonb_build_array(jsonb_build_object('name', 'eth0', 'macAddress', $3::text)))`, id, name, mac)
	return id
}

func (f *fixture) run(host string) *db.GetPatchRunByIDRow {
	f.t.Helper()
	id := uuid.New().String()
	f.exec(`INSERT INTO patch_runs (id, host_id, job_id, patch_type, status, snapshot_keep_days, updated_at) VALUES ($1, $2, $1, 'patch_all', 'queued', 3, NOW())`, id, host)
	run, err := f.d.Queries.GetPatchRunByID(context.Background(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return &run
}

func (f *fixture) prepare(run *db.GetPatchRunByIDRow, want Progress, wantMessage string) {
	f.t.Helper()
	got, message, err := f.s.Prepare(context.Background(), f.d, run)
	if err != nil || got != want || !strings.Contains(message, wantMessage) {
		f.t.Fatalf("Prepare = %v, %q, %v", got, message, err)
	}
}

func (f *fixture) tend() {
	f.t.Helper()
	if err := f.s.Tend(context.Background(), f.d); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) snapshot(run *db.GetPatchRunByIDRow) db.VmSnapshot {
	f.t.Helper()
	s, err := f.d.Queries.GetVMSnapshotByRun(context.Background(), run.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixture) finish(run *db.GetPatchRunByIDRow, status string) {
	f.exec(`UPDATE patch_runs SET status = $2 WHERE id = $1`, run.ID, status)
}

func TestSnapshotIsTakenAndDeletedLater(t *testing.T) {
	f := newFixture(t)
	run := f.run(f.host("web", "bc:24:11:00:00:01"))
	f.pve.Hold = true
	f.prepare(run, Waiting, "")
	f.prepare(run, Waiting, "")
	f.pve.Hold = false
	f.prepare(run, Done, "")
	f.prepare(run, Done, "")
	if got := f.pve.Guests[100].Snapshots; len(got) != 1 || got[0] != f.snapshot(run).Name || len(got[0]) > 40 {
		t.Fatalf("snapshots = %v", got)
	}
	// Someone's own snapshot stays.
	f.pve.Guests[100].Snapshots = append(f.pve.Guests[100].Snapshots, "mine")
	f.finish(run, "completed")
	f.now = f.now.Add(3*24*time.Hour - time.Minute)
	f.tend()
	if f.snapshot(run).Status != StatusReady {
		t.Fatal("deleted too early")
	}
	f.now = f.now.Add(2 * time.Minute)
	f.tend()
	if f.snapshot(run).Status != StatusDeleting {
		t.Fatal("not being deleted")
	}
	f.tend()
	if s := f.snapshot(run); s.Status != StatusDeleted || s.DeleteAfter.Valid || !s.DeletedAt.Valid {
		t.Fatalf("snapshot = %+v", s)
	}
	if got := f.pve.Guests[100].Snapshots; len(got) != 1 || got[0] != "mine" {
		t.Fatalf("snapshots = %v", got)
	}
}

func TestSnapshotOutlivesRunAndHost(t *testing.T) {
	f := newFixture(t)
	host := f.host("web", "BC-24-11-00-00-01")
	run := f.run(host)
	f.prepare(run, Waiting, "")
	f.prepare(run, Done, "")
	f.exec(`DELETE FROM hosts WHERE id = $1`, host)
	f.now = f.now.Add(4 * 24 * time.Hour)
	f.tend()
	f.tend()
	if got := f.pve.Guests[100].Snapshots; len(got) != 0 {
		t.Fatalf("snapshots = %v", got)
	}
}

func TestLockedVMIsTriedAgain(t *testing.T) {
	f := newFixture(t)
	run := f.run(f.host("web", "BC:24:11:00:00:01"))
	f.pve.Guests[100].Lock = "backup"
	f.prepare(run, Waiting, "")
	f.prepare(run, Waiting, "")
	f.pve.Guests[100].Lock = ""
	f.prepare(run, Waiting, "")
	f.prepare(run, Done, "")

	f.finish(run, "completed")
	run = f.run(*f.snapshot(run).HostID)
	f.pve.Guests[100].Lock = "backup"
	f.prepare(run, Waiting, "")
	f.now = f.now.Add(31 * time.Minute)
	f.prepare(run, Failed, "such as a backup, locks the VM")
	f.finish(run, "failed")

	run = f.run(*f.snapshot(run).HostID)
	f.pve.Hold = true
	f.prepare(run, Waiting, "")
	f.now = time.Now().UTC().Add(createTimeout + time.Hour)
	f.prepare(run, Failed, "not finished within 30 minutes")
}

func TestSnapshotFails(t *testing.T) {
	f := newFixture(t)
	f.prepare(f.run(f.host("metal", "00:11:22:33:44:55")), Failed, "No VM was found for this host")
	run := f.run(f.host("web", "BC:24:11:00:00:01"))
	f.pve.Fail = "snapshot feature is not available"
	f.prepare(run, Waiting, "")
	f.prepare(run, Failed, "Proxmox: snapshot feature is not available")
	// Nothing is on the server, so nothing is left to do later.
	f.finish(run, "failed")
	f.now = f.now.Add(4 * 24 * time.Hour)
	f.tend()
	if s := f.snapshot(run); s.Status != StatusFailed || s.DeleteAfter.Valid {
		t.Errorf("snapshot = %+v", s)
	}

	f.pve.Close()
	run = f.run(f.host("db", "BC:24:11:00:00:02"))
	f.prepare(run, Failed, "Not every connection works: pve:")
	f.exec(`DELETE FROM hypervisors`)
	f.prepare(f.run(f.host("x", "BC:24:11:00:00:09")), Failed, "No connection to a Proxmox or vSphere server")
}

func TestFailedDeletionIsTriedAgain(t *testing.T) {
	f := newFixture(t)
	run := f.run(f.host("web", "BC:24:11:00:00:01"))
	f.prepare(run, Waiting, "")
	f.prepare(run, Done, "")
	f.finish(run, "completed")
	f.now = f.now.Add(4 * 24 * time.Hour)
	f.pve.Fail = "storage is offline"
	f.tend()
	f.tend()
	if s := f.snapshot(run); s.Status != StatusReady || s.ErrorMessage == nil || !strings.Contains(*s.ErrorMessage, "storage is offline") {
		t.Fatalf("snapshot = %+v", s)
	}
	f.pve.Fail = ""
	f.tend()
	if f.snapshot(run).Status != StatusReady {
		t.Fatal("tried again too soon")
	}
	f.now = f.now.Add(retryDelete)
	f.tend()
	f.tend()
	if s := f.snapshot(run); s.Status != StatusDeleted {
		t.Fatalf("snapshot = %+v", s)
	}
}

func TestRunStoppedWhileSnapshotIsCreated(t *testing.T) {
	f := newFixture(t)
	run := f.run(f.host("web", "BC:24:11:00:00:01"))
	f.prepare(run, Waiting, "")
	f.tend()
	if f.snapshot(run).Status != StatusCreating {
		t.Fatal("the clean-up must leave a snapshot to its run")
	}
	f.finish(run, "cancelled")
	f.tend()
	if f.snapshot(run).Status != StatusReady {
		t.Fatal("the snapshot was not finished")
	}
}

func TestMatch(t *testing.T) {
	f := newFixture(t)
	web, db1, metal := f.host("web", "bc:24:11:00:00:01"), f.host("db", "BC:24:11:00:00:02"), f.host("metal", "00:00:00:00:00:00")
	vm := func(host string) string {
		t.Helper()
		var ref string
		if err := f.d.RawQueryRow(context.Background(), `SELECT COALESCE((SELECT vm_ref FROM host_vms WHERE host_id = $1), '')`, host).Scan(&ref); err != nil {
			t.Fatal(err)
		}
		return ref
	}
	match := func() {
		t.Helper()
		if problems, err := f.s.Match(context.Background(), f.d); err != nil || len(problems) != 0 {
			t.Fatalf("Match = %v, %v", problems, err)
		}
	}
	match()
	if vm(web) != "100" || vm(db1) != "101" || vm(metal) != "" {
		t.Fatalf("matched %q, %q, %q", vm(web), vm(db1), vm(metal))
	}
	// A user's choice stays, an automatic one follows the VM.
	f.exec(`UPDATE host_vms SET vm_ref = '101', manual = true WHERE host_id = $1`, web)
	f.pve.Guests[102] = f.pve.Guests[101]
	delete(f.pve.Guests, 101)
	match()
	if vm(web) != "101" || vm(db1) != "102" {
		t.Errorf("matched %q, %q", vm(web), vm(db1))
	}
	// Two VMs with the same address: rather none than the wrong one.
	f.pve.Guests[103] = &proxmoxtest.Guest{Node: "pve1", Type: "qemu", Name: "copy", MAC: f.pve.Guests[102].MAC}
	match()
	if vm(db1) != "" {
		t.Errorf("matched %q", vm(db1))
	}
}

func TestStaleAssignmentIsNotUsed(t *testing.T) {
	f := newFixture(t)
	host := f.host("web", "BC:24:11:00:00:01")
	if _, err := f.s.Match(context.Background(), f.d); err != nil {
		t.Fatal(err)
	}
	// VM 100 was replaced by another one, and the host lives on as 105.
	f.pve.Guests[105] = &proxmoxtest.Guest{Node: "pve2", Type: "qemu", Name: "web", MAC: "BC:24:11:00:00:01"}
	f.pve.Guests[100].MAC = "BC:24:11:00:00:77"
	run := f.run(host)
	f.prepare(run, Waiting, "")
	f.prepare(run, Done, "")
	if len(f.pve.Guests[100].Snapshots) != 0 || len(f.pve.Guests[105].Snapshots) != 1 {
		t.Errorf("wrong VM: %v, %v", f.pve.Guests[100].Snapshots, f.pve.Guests[105].Snapshots)
	}
}
