package queue

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor/proxmoxtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/PatchMon/PatchMon/server-source-code/internal/vmsnapshot"
)

func TestRunWaitsForItsSnapshot(t *testing.T) {
	t.Setenv("SESSION_SECRET", "test")
	f := newScheduleFixture(t)
	ctx := context.Background()
	enc, err := util.NewEncryption()
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := enc.Encrypt(proxmoxtest.Secret)
	pve := proxmoxtest.New(t, map[int]*proxmoxtest.Guest{100: {Node: "pve", Type: "qemu", Name: "web", MAC: "BC:24:11:00:00:01"}})
	if _, err := f.d.Queries.CreateHypervisor(ctx, db.CreateHypervisorParams{
		ID: "h", Name: "h", Kind: "proxmox", Url: pve.URL, Username: proxmoxtest.TokenID, Secret: secret, CertFingerprint: pve.Fingerprint(),
	}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	runs := store.NewPatchRunsStore(f.d)
	h := NewRunPatchHandler(nil, runs, nil, f.queue, log, f.d, vmsnapshot.New(enc, log), nil)

	// start lets a schedule create the run of a new host, and returns it.
	start := func(mac string, required bool) (RunPatchPayload, func() *db.GetPatchRunByIDRow) {
		t.Helper()
		host := f.host("ubuntu", "apt", "2.2.7")
		f.exec(`UPDATE hosts SET network_interfaces = jsonb_build_array(jsonb_build_object('macAddress', $2::text)) WHERE id = $1`, host, mac)
		days := int32(2)
		f.schedule(func(p *db.CreatePatchScheduleParams) {
			p.HostIds, p.SnapshotKeepDays, p.SnapshotRequired = []string{host}, &days, required
		})
		f.queue.payloads = nil
		f.tick()
		if len(f.queue.payloads) != 1 {
			t.Fatalf("queued %d runs", len(f.queue.payloads))
		}
		p := f.queue.payloads[0]
		f.queue.payloads = nil
		return p, func() *db.GetPatchRunByIDRow {
			run, err := runs.GetByID(ctx, p.PatchRunID)
			if err != nil {
				t.Fatal(err)
			}
			return run
		}
	}
	take := func(p RunPatchPayload, run *db.GetPatchRunByIDRow, want bool) {
		t.Helper()
		if got, err := h.takeSnapshot(ctx, p, run); got != want || err != nil {
			t.Fatalf("takeSnapshot = %v, %v", got, err)
		}
	}

	p, run := start("BC:24:11:00:00:01", true)
	pve.Hold = true
	take(p, run(), false)
	if creating, err := h.snapshotInProgress(ctx, run()); !creating || err != nil {
		t.Errorf("snapshotInProgress = %v, %v", creating, err)
	}
	if len(f.queue.payloads) != 1 || f.queue.payloads[0].PatchRunID != p.PatchRunID || run().Status != "queued" {
		t.Fatalf("the run was not queued again: %v, %s", f.queue.payloads, run().Status)
	}
	pve.Hold = false
	take(p, run(), true)

	p, run = start("00:11:22:33:44:55", true)
	take(p, run(), false)
	if r := run(); r.Status != "failed" || !strings.HasPrefix(*r.ErrorMessage, "Nothing was installed") {
		t.Errorf("run = %s, %v", r.Status, r.ErrorMessage)
	}

	p, run = start("00:11:22:33:44:66", false)
	take(p, run(), true)
}
