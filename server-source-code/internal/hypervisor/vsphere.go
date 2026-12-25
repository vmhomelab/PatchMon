package hypervisor

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/vmware/govmomi/fault"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/property"
	"github.com/vmware/govmomi/session"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"
)

var vmProperties = []string{"name", "config.template", "config.hardware.device"}

type vsphere struct {
	client  *vim25.Client
	session *session.Manager
}

func newVSphere(ctx context.Context, cfg Config, u *url.URL) (*vsphere, error) {
	sdk := *u
	sdk.Path = "/sdk"
	soapClient := soap.NewClient(&sdk, false)
	guarded := newHTTPClient(cfg, u.Hostname())
	soapClient.Timeout = guarded.Timeout
	soapClient.CheckRedirect = guarded.CheckRedirect
	source, target := guarded.Transport.(*http.Transport), soapClient.DefaultTransport()
	target.DialTLSContext = nil
	target.DialContext, target.TLSClientConfig = source.DialContext, source.TLSClientConfig

	client, err := vim25.NewClient(ctx, soapClient)
	if err != nil {
		return nil, vsphereError(err)
	}
	v := &vsphere{client: client, session: session.NewManager(client)}
	if err := v.session.Login(ctx, url.UserPassword(cfg.Username, cfg.Secret)); err != nil {
		return nil, vsphereError(err)
	}
	return v, nil
}

func (v *vsphere) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = v.session.Logout(ctx)
	v.client.CloseIdleConnections()
}

func vsphereError(err error) error {
	switch {
	case err == nil:
		return nil
	case fault.Is(err, &types.InvalidLogin{}):
		return errors.New("vSphere refused the user name or password") //nolint:staticcheck // a name
	case fault.Is(err, &types.ManagedObjectNotFound{}):
		return ErrVMNotFound
	case fault.Is(err, &types.TaskInProgress{}):
		return ErrBusy
	case fault.Is(err, &types.NoPermission{}):
		return errors.New("the vSphere account lacks a privilege for this operation")
	case fault.Is(err, &types.RestrictedVersion{}):
		return errors.New("the license of this ESXi server does not allow snapshots through its API")
	}
	return err
}

func (v *vsphere) ref(id string) types.ManagedObjectReference {
	return types.ManagedObjectReference{Type: "VirtualMachine", Value: id}
}

func toVM(m mo.VirtualMachine) VM {
	vm := VM{Ref: m.Self.Value, Name: m.Name}
	if m.Config == nil {
		return vm
	}
	for _, device := range m.Config.Hardware.Device {
		if nic, ok := device.(types.BaseVirtualEthernetCard); ok {
			vm.MACs = append(vm.MACs, nic.GetVirtualEthernetCard().MacAddress)
		}
	}
	return vm
}

func (v *vsphere) ListVMs(ctx context.Context) ([]VM, error) {
	container, err := view.NewManager(v.client).CreateContainerView(ctx, v.client.ServiceContent.RootFolder, []string{"VirtualMachine"}, true)
	if err != nil {
		return nil, vsphereError(err)
	}
	defer func() { _ = container.Destroy(context.WithoutCancel(ctx)) }()
	var found []mo.VirtualMachine
	if err := container.Retrieve(ctx, []string{"VirtualMachine"}, vmProperties, &found); err != nil {
		return nil, vsphereError(err)
	}
	vms := make([]VM, 0, len(found))
	for _, m := range found {
		if m.Config == nil || !m.Config.Template {
			vms = append(vms, toVM(m))
		}
	}
	return vms, nil
}

func (v *vsphere) VM(ctx context.Context, ref string) (VM, error) {
	var m mo.VirtualMachine
	if err := property.DefaultCollector(v.client).RetrieveOne(ctx, v.ref(ref), vmProperties, &m); err != nil {
		return VM{}, vsphereError(err)
	}
	return toVM(m), nil
}

func (v *vsphere) StartSnapshot(ctx context.Context, ref, name, description string) (string, error) {
	task, err := object.NewVirtualMachine(v.client, v.ref(ref)).CreateSnapshot(ctx, name, description, false, false)
	if err != nil {
		return "", vsphereError(err)
	}
	return task.Reference().Value, nil
}

func (v *vsphere) findSnapshot(ctx context.Context, ref, name string) (*types.ManagedObjectReference, error) {
	var m mo.VirtualMachine
	if err := property.DefaultCollector(v.client).RetrieveOne(ctx, v.ref(ref), []string{"snapshot"}, &m); err != nil {
		return nil, vsphereError(err)
	}
	if m.Snapshot == nil {
		return nil, nil
	}
	var find func([]types.VirtualMachineSnapshotTree) *types.ManagedObjectReference
	find = func(trees []types.VirtualMachineSnapshotTree) *types.ManagedObjectReference {
		for _, t := range trees {
			if t.Name == name {
				return &t.Snapshot
			}
			if found := find(t.ChildSnapshotList); found != nil {
				return found
			}
		}
		return nil
	}
	return find(m.Snapshot.RootSnapshotList), nil
}

func (v *vsphere) HasSnapshot(ctx context.Context, ref, name string) (bool, error) {
	found, err := v.findSnapshot(ctx, ref, name)
	return found != nil, err
}

func (v *vsphere) StartDelete(ctx context.Context, ref, name string) (string, error) {
	found, err := v.findSnapshot(ctx, ref, name)
	if err != nil {
		return "", err
	}
	if found == nil {
		return "", errors.New("the snapshot no longer exists")
	}
	// Snapshots that someone took afterwards stay.
	res, err := methods.RemoveSnapshot_Task(ctx, v.client, &types.RemoveSnapshot_Task{This: *found, RemoveChildren: false, Consolidate: types.NewBool(true)})
	if err != nil {
		return "", vsphereError(err)
	}
	return res.Returnval.Value, nil
}

func (v *vsphere) TaskDone(ctx context.Context, task string) (bool, error, error) {
	var t mo.Task
	err := property.DefaultCollector(v.client).RetrieveOne(ctx, types.ManagedObjectReference{Type: "Task", Value: task}, []string{"info"}, &t)
	if fault.Is(err, &types.ManagedObjectNotFound{}) {
		// vCenter forgets tasks some minutes after they ended.
		return true, nil, nil
	}
	if err != nil {
		return false, nil, vsphereError(err)
	}
	switch t.Info.State {
	case types.TaskInfoStateSuccess:
		return true, nil, nil
	case types.TaskInfoStateError:
		if t.Info.Error == nil {
			return true, errors.New("the vSphere task failed"), nil
		}
		if _, ok := t.Info.Error.Fault.(*types.TaskInProgress); ok {
			return true, ErrBusy, nil
		}
		return true, errors.New("vSphere: " + t.Info.Error.LocalizedMessage), nil //nolint:staticcheck // a name
	}
	return false, nil, nil
}
