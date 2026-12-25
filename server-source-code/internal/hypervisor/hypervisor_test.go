package hypervisor

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor/proxmoxtest"
	"github.com/vmware/govmomi/simulator"
)

func proxmoxGuests() map[int]*proxmoxtest.Guest {
	return map[int]*proxmoxtest.Guest{
		100: {Node: "pve1", Type: "qemu", Name: "web", MAC: "BC:24:11:00:00:01"},
		101: {Node: "pve2", Type: "lxc", Name: "db", MAC: "BC:24:11:00:00:02"},
		900: {Node: "pve1", Type: "qemu", Name: "tpl", MAC: "BC:24:11:00:00:03", Template: true},
	}
}

func waitForTask(t *testing.T, c Client, task string) {
	t.Helper()
	for range 100 {
		done, taskErr, err := c.TaskDone(t.Context(), task)
		if err != nil || taskErr != nil {
			t.Fatalf("task: %v, %v", taskErr, err)
		}
		if done {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the task never ended")
}

// createAndDelete goes through the life of a snapshot, with one of someone else beside it.
func createAndDelete(t *testing.T, c Client, ref string) {
	t.Helper()
	ctx := t.Context()
	has := func(name string, want bool) {
		t.Helper()
		if got, err := c.HasSnapshot(ctx, ref, name); err != nil || got != want {
			t.Fatalf("HasSnapshot(%s) = %v, %v", name, got, err)
		}
	}
	has("patchmon-1", false)
	for _, name := range []string{"patchmon-1", "later"} {
		task, err := c.StartSnapshot(ctx, ref, name, "test")
		if err != nil {
			t.Fatal(err)
		}
		waitForTask(t, c, task)
		has(name, true)
	}
	task, err := c.StartDelete(ctx, ref, "patchmon-1")
	if err != nil {
		t.Fatal(err)
	}
	waitForTask(t, c, task)
	has("patchmon-1", false)
	has("later", true)
}

func TestProxmox(t *testing.T) {
	srv := proxmoxtest.New(t, proxmoxGuests())
	cfg := Config{Kind: KindProxmox, URL: srv.URL, Username: proxmoxtest.TokenID, Secret: proxmoxtest.Secret, Fingerprint: srv.Fingerprint()}
	c, err := Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	vms, err := c.ListVMs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(vms, func(a, b VM) int { return len(b.Name) - len(a.Name) })
	if len(vms) != 2 || vms[0].Ref != "100" || !slices.Equal(vms[0].MACs, []string{"BC:24:11:00:00:01"}) || !slices.Equal(vms[1].MACs, []string{"BC:24:11:00:00:02"}) {
		t.Fatalf("vms = %+v", vms)
	}
	createAndDelete(t, c, "100")
	createAndDelete(t, c, "101")

	if _, err := c.VM(t.Context(), "555"); !errors.Is(err, ErrVMNotFound) {
		t.Errorf("missing VM: %v", err)
	}
	srv.Guests[100].Lock = "backup"
	task, err := c.StartSnapshot(t.Context(), "100", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	if done, taskErr, err := c.TaskDone(t.Context(), task); !done || !errors.Is(taskErr, ErrBusy) || err != nil {
		t.Errorf("locked VM: %v, %v, %v", done, taskErr, err)
	}

	cfg.Secret = "wrong"
	c, _ = Connect(t.Context(), cfg)
	if _, err := c.ListVMs(t.Context()); err == nil || err.Error() != "Proxmox refused the API token. Check the token ID and the secret" {
		t.Errorf("wrong secret: %v", err)
	}
}

func TestCertificateMustBePinnedOrValid(t *testing.T) {
	srv := proxmoxtest.New(t, proxmoxGuests())
	list := func(fingerprint string) error {
		c, err := Connect(t.Context(), Config{Kind: KindProxmox, URL: srv.URL, Username: proxmoxtest.TokenID, Secret: proxmoxtest.Secret, Fingerprint: fingerprint})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, err = c.ListVMs(t.Context())
		return err
	}
	var cert *CertificateError
	if err := list(""); !errors.As(err, &cert) || cert.Changed || cert.Fingerprint != srv.Fingerprint() {
		t.Errorf("no pin: %v", err)
	}
	if err := list(hex.EncodeToString(make([]byte, 32))); !errors.As(err, &cert) || !cert.Changed {
		t.Errorf("other pin: %v", err)
	}
	if err := list(srv.Fingerprint()); err != nil {
		t.Errorf("pinned: %v", err)
	}
}

func TestVSphere(t *testing.T) {
	model := simulator.VPX()
	if err := model.Create(); err != nil {
		t.Fatal(err)
	}
	defer model.Remove()
	model.Service.TLS = new(tls.Config)
	srv := model.Service.NewServer()
	defer srv.Close()
	password, _ := srv.URL.User.Password()
	cfg := Config{Kind: KindVSphere, URL: "https://" + srv.URL.Host, Username: srv.URL.User.Username(), Secret: password}

	var cert *CertificateError
	if _, err := Connect(t.Context(), cfg); !errors.As(err, &cert) {
		t.Fatalf("no pin: %v", err)
	}
	sum := sha256.Sum256(srv.Certificate().Raw)
	cfg.Fingerprint = hex.EncodeToString(sum[:])
	c, err := Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	vms, err := c.ListVMs(t.Context())
	if err != nil || len(vms) != model.Count().Machine {
		t.Fatalf("%d vms, %v", len(vms), err)
	}
	vm, err := c.VM(t.Context(), vms[0].Ref)
	if err != nil || vm.Name != vms[0].Name || len(vm.MACs) != 1 || !macAddress.MatchString(vm.MACs[0]) {
		t.Fatalf("vm = %+v, %v", vm, err)
	}
	createAndDelete(t, c, vm.Ref)
	if _, err := c.VM(t.Context(), "vm-999999"); !errors.Is(err, ErrVMNotFound) {
		t.Errorf("missing VM: %v", err)
	}
	if done, _, err := c.TaskDone(context.Background(), "task-999999"); !done || err != nil {
		t.Errorf("forgotten task: %v, %v", done, err)
	}
	cfg.Secret = ""
	if _, err := Connect(t.Context(), cfg); err == nil || err.Error() != "vSphere refused the user name or password" {
		t.Errorf("wrong password: %v", err)
	}
}

func TestNormalizeURL(t *testing.T) {
	for _, tc := range []struct{ kind, in, want string }{
		{KindProxmox, " 10.0.0.5 ", "https://10.0.0.5:8006"},
		{KindProxmox, "https://10.0.0.5:443/", "https://10.0.0.5:443"},
		{KindProxmox, "https://10.0.0.5:8006/#v1:0", "https://10.0.0.5:8006"},
		{KindVSphere, "https://10.0.0.6/ui", "https://10.0.0.6"},
		{KindVSphere, "[fd12::1]", "https://[fd12::1]"},
		{KindProxmox, "[fd12::1]", "https://[fd12::1]:8006"},
		{KindProxmox, "http://10.0.0.5", ""},
		{KindProxmox, "https://root:x@10.0.0.5", ""},
		{KindProxmox, "169.254.169.254", ""},
		{KindProxmox, "", ""},
	} {
		got, err := NormalizeURL(tc.kind, tc.in)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%q = %q, %v", tc.in, got, err)
		}
	}
}
