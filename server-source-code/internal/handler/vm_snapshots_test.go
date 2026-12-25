package handler

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor/proxmoxtest"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
)

func newVMSnapshotFixture(t *testing.T) (*patchScriptFixture, *proxmoxtest.Server) {
	t.Setenv("SESSION_SECRET", "test")
	f := newPatchScriptFixture(t)
	perms := store.NewPermissionsStore(f.d)
	if err := perms.UpsertRole(context.Background(), &models.RolePermission{Role: "boss", CanViewHosts: true, CanManageSettings: true}); err != nil {
		t.Fatal(err)
	}
	enc, err := util.NewEncryption()
	if err != nil {
		t.Fatal(err)
	}
	h := NewVMSnapshotsHandler(f.d, perms, store.NewAuditLogsStore(f.d), enc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.router.Get("/hypervisors", h.ListHypervisors)
	f.router.Post("/hypervisors", h.CreateHypervisor)
	f.router.Put("/hypervisors/{id}", h.UpdateHypervisor)
	f.router.Delete("/hypervisors/{id}", h.DeleteHypervisor)
	f.router.Get("/vms", h.ListVMs)
	f.router.Get("/host-vms", h.ListHostVMs)
	f.router.Put("/host-vms/{hostId}", h.SetHostVM)
	f.router.Delete("/host-vms/{hostId}", h.ResetHostVM)
	f.router.Get("/snapshots", h.ListSnapshots)
	f.router.Delete("/snapshots/{id}", h.DeleteSnapshot)
	return f, proxmoxtest.New(t, map[int]*proxmoxtest.Guest{100: {Node: "pve", Type: "qemu", Name: "web", MAC: "BC:24:11:00:00:01"}})
}

func (f *patchScriptFixture) want(status int, method, path, as string, body any) map[string]any {
	f.t.Helper()
	got, out := f.do(method, path, as, body)
	if got != status {
		f.t.Fatalf("%s %s = %d, %v", method, path, got, out)
	}
	return out
}

func TestHypervisorConnection(t *testing.T) {
	f, pve := newVMSnapshotFixture(t)
	body := map[string]any{"name": "Home", "kind": "proxmox", "url": pve.URL, "username": proxmoxtest.TokenID, "secret": proxmoxtest.Secret}

	cert, _ := f.want(http.StatusConflict, "POST", "/hypervisors", "boss", body)["certificate"].(map[string]any)
	if cert["fingerprint"] != pve.Fingerprint() {
		t.Fatalf("certificate = %v", cert)
	}
	body["cert_fingerprint"] = cert["fingerprint"]
	body["secret"] = "wrong"
	f.want(http.StatusBadGateway, "POST", "/hypervisors", "boss", body)
	body["secret"] = proxmoxtest.Secret
	created := f.want(http.StatusCreated, "POST", "/hypervisors", "boss", body)
	path := "/hypervisors/" + created["id"].(string)

	var secret string
	if err := f.d.RawQueryRow(context.Background(), `SELECT secret FROM hypervisors`).Scan(&secret); err != nil || strings.Contains(secret, proxmoxtest.Secret) {
		t.Errorf("stored secret = %q, %v", secret, err)
	}
	// Without a new secret the name can change, but not where the saved one is sent.
	body["secret"], body["name"] = "", "Office"
	if out := f.want(http.StatusOK, "PUT", path, "boss", body); out["name"] != "Office" || out["secret"] != nil {
		t.Errorf("updated = %v", out)
	}
	body["url"] = "https://127.0.0.1:1"
	f.want(http.StatusBadRequest, "PUT", path, "boss", body)

	one := func(as string) map[string]any {
		return f.want(http.StatusOK, "GET", "/hypervisors", as, nil)["hypervisors"].([]any)[0].(map[string]any)
	}
	if one("boss")["url"] != pve.URL || one("patcher")["url"] != nil || one("patcher")["name"] != "Office" {
		t.Errorf("list = %v, %v", one("boss"), one("patcher"))
	}
	f.want(http.StatusNoContent, "DELETE", path, "boss", nil)
	f.want(http.StatusNotFound, "DELETE", path, "boss", nil)
}

func TestHypervisorRequestIsChecked(t *testing.T) {
	f, pve := newVMSnapshotFixture(t)
	for field, value := range map[string]string{"name": "", "kind": "hyperv", "url": "http://pve", "username": "root@pam", "secret": "", "cert_fingerprint": "x"} {
		body := map[string]any{"name": "Home", "kind": "proxmox", "url": pve.URL, "username": proxmoxtest.TokenID, "secret": proxmoxtest.Secret, "cert_fingerprint": pve.Fingerprint()}
		body[field] = value
		f.want(http.StatusBadRequest, "POST", "/hypervisors", "boss", body)
	}
}

func TestVMIsChosenByHand(t *testing.T) {
	f, pve := newVMSnapshotFixture(t)
	id := f.want(http.StatusCreated, "POST", "/hypervisors", "boss", map[string]any{
		"name": "Home", "kind": "proxmox", "url": pve.URL, "username": proxmoxtest.TokenID, "secret": proxmoxtest.Secret, "cert_fingerprint": pve.Fingerprint(),
	})["id"]
	host := f.host("ubuntu")
	if vms := f.want(http.StatusOK, "GET", "/vms", "boss", nil)["vms"].([]any); len(vms) != 1 {
		t.Fatalf("vms = %v", vms)
	}
	f.want(http.StatusBadGateway, "PUT", "/host-vms/"+host, "boss", map[string]any{"hypervisor_id": id, "ref": "555"})
	f.want(http.StatusNotFound, "PUT", "/host-vms/unknown", "boss", map[string]any{"hypervisor_id": id, "ref": "100"})
	f.want(http.StatusOK, "PUT", "/host-vms/"+host, "boss", map[string]any{"hypervisor_id": id, "ref": "100"})
	vm := func() any {
		return f.want(http.StatusOK, "GET", "/host-vms", "boss", nil)["hosts"].([]any)[0].(map[string]any)["vm"]
	}
	if m, _ := vm().(map[string]any); m["name"] != "web" || m["manual"] != true {
		t.Errorf("vm = %v", vm())
	}
	f.want(http.StatusNoContent, "DELETE", "/host-vms/"+host, "boss", nil)
	if vm() != nil {
		t.Errorf("vm = %v", vm())
	}
}

func TestRunKeepsSnapshotChoiceOnApproval(t *testing.T) {
	f, _ := newVMSnapshotFixture(t)
	host := f.host("ubuntu")
	trigger := map[string]any{"host_id": host, "patch_type": "patch_all", "pending_approval": true, "snapshot_keep_days": 31}
	f.want(http.StatusBadRequest, "POST", "/trigger", "patcher", trigger)
	trigger["snapshot_keep_days"], trigger["snapshot_optional"] = 5, true
	run := f.want(http.StatusOK, "POST", "/trigger", "patcher", trigger)["patch_run_id"].(string)
	snapshot := f.want(http.StatusOK, "GET", "/runs/"+run, "patcher", nil)["snapshot"].(map[string]any)
	if snapshot["status"] != "pending" || snapshot["keep_days"] != 5.0 || snapshot["required"] != false {
		t.Errorf("snapshot = %v", snapshot)
	}
	// There is no queue in this test, so the approved run ends as cancelled.
	func() {
		defer func() { _ = recover() }()
		f.do("POST", "/runs/"+run+"/approve", "patcher", nil)
	}()
	var days int
	var required bool
	if err := f.d.RawQueryRow(context.Background(), `SELECT snapshot_keep_days, snapshot_required FROM patch_runs WHERE validation_run_id = $1`, run).Scan(&days, &required); err != nil || days != 5 || required {
		t.Errorf("approved run: %d, %v, %v", days, required, err)
	}
}

func TestSnapshotIsDeletedOnRequest(t *testing.T) {
	f, _ := newVMSnapshotFixture(t)
	f.exec(`INSERT INTO hypervisors (id, name, kind, url, username, secret) VALUES ('h', 'Home', 'proxmox', 'https://x', 'u', 's')`)
	for _, status := range []string{"ready", "creating"} {
		f.exec(`INSERT INTO vm_snapshots (id, host_name, hypervisor_id, status, delete_after) VALUES ($1::text, 'web', 'h', $1, NOW() + INTERVAL '2 days')`, status)
	}
	if list := f.want(http.StatusOK, "GET", "/snapshots", "patcher", nil)["snapshots"].([]any); len(list) != 2 {
		t.Errorf("snapshots = %v", list)
	}
	f.want(http.StatusAccepted, "DELETE", "/snapshots/ready", "patcher", nil)
	f.want(http.StatusConflict, "DELETE", "/snapshots/creating", "patcher", nil)
	var due bool
	if err := f.d.RawQueryRow(context.Background(), `SELECT delete_after <= NOW() FROM vm_snapshots WHERE id = 'ready'`).Scan(&due); err != nil || !due {
		t.Errorf("due = %v, %v", due, err)
	}
}
