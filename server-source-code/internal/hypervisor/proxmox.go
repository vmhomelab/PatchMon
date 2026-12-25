package hypervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"
)

const (
	proxmoxParallel    = 8
	proxmoxMaxResponse = 32 << 20
)

var (
	proxmoxNIC = regexp.MustCompile(`^net\d+$`)
	macAddress = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b`)
)

type proxmox struct {
	base  string
	token string
	http  *http.Client
}

type proxmoxGuest struct {
	VMID     int    `json:"vmid"`
	Node     string `json:"node"`
	Type     string `json:"type"` // qemu or lxc
	Name     string `json:"name"`
	Template int    `json:"template"`
}

func (g proxmoxGuest) path() string {
	return fmt.Sprintf("/nodes/%s/%s/%d", url.PathEscape(g.Node), url.PathEscape(g.Type), g.VMID)
}

func newProxmox(cfg Config, u *url.URL) *proxmox {
	return &proxmox{
		base:  strings.TrimSuffix(cfg.URL, "/") + "/api2/json",
		token: "PVEAPIToken=" + cfg.Username + "=" + cfg.Secret,
		http:  newHTTPClient(cfg, u.Hostname()),
	}
}

func (p *proxmox) Close() { p.http.CloseIdleConnections() }

func (p *proxmox) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", p.token)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, proxmoxMaxResponse))
	if err != nil {
		return err
	}
	var envelope struct {
		Data   json.RawMessage   `json:"data"`
		Errors map[string]string `json:"errors"`
	}
	parseErr := json.Unmarshal(b, &envelope)
	if resp.StatusCode != http.StatusOK {
		// Proxmox puts its message into the status line.
		message := strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)))
		for field, e := range envelope.Errors {
			message += fmt.Sprintf(" (%s: %s)", field, strings.TrimSpace(e))
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return errors.New("Proxmox refused the API token. Check the token ID and the secret") //nolint:staticcheck // shown to users
		}
		return proxmoxError(message)
	}
	if parseErr != nil {
		return errors.New("the server does not answer like Proxmox VE")
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(envelope.Data, out)
}

func proxmoxError(message string) error {
	if strings.Contains(message, "is locked") || strings.Contains(message, "can't lock file") {
		return fmt.Errorf("%w: %s", ErrBusy, message)
	}
	return errors.New("Proxmox: " + message) //nolint:staticcheck // a name
}

func (p *proxmox) guests(ctx context.Context) ([]proxmoxGuest, error) {
	var guests []proxmoxGuest
	if err := p.do(ctx, http.MethodGet, "/cluster/resources?type=vm", nil, &guests); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(guests, func(g proxmoxGuest) bool { return g.Template != 0 }), nil
}

// guest looks the VM up every time, because it may have moved to another node.
func (p *proxmox) guest(ctx context.Context, ref string) (proxmoxGuest, error) {
	guests, err := p.guests(ctx)
	if err != nil {
		return proxmoxGuest{}, err
	}
	for _, g := range guests {
		if strconv.Itoa(g.VMID) == ref {
			return g, nil
		}
	}
	return proxmoxGuest{}, ErrVMNotFound
}

func (p *proxmox) load(ctx context.Context, g proxmoxGuest) (VM, error) {
	vm := VM{Ref: strconv.Itoa(g.VMID), Name: g.Name}
	var config map[string]any
	if err := p.do(ctx, http.MethodGet, g.path()+"/config", nil, &config); err != nil {
		return vm, err
	}
	for key, value := range config {
		if s, ok := value.(string); ok && proxmoxNIC.MatchString(key) {
			if mac := macAddress.FindString(s); mac != "" {
				vm.MACs = append(vm.MACs, mac)
			}
		}
	}
	return vm, nil
}

// ListVMs leaves out the addresses of VMs that cannot be read, such as those on a node that
// is off.
func (p *proxmox) ListVMs(ctx context.Context) ([]VM, error) {
	guests, err := p.guests(ctx)
	if err != nil {
		return nil, err
	}
	vms := make([]VM, len(guests))
	var g errgroup.Group
	g.SetLimit(proxmoxParallel)
	for i, guest := range guests {
		g.Go(func() error {
			vms[i], _ = p.load(ctx, guest)
			return nil
		})
	}
	_ = g.Wait()
	return vms, ctx.Err()
}

func (p *proxmox) VM(ctx context.Context, ref string) (VM, error) {
	g, err := p.guest(ctx, ref)
	if err != nil {
		return VM{}, err
	}
	return p.load(ctx, g)
}

func (p *proxmox) StartSnapshot(ctx context.Context, ref, name, description string) (string, error) {
	g, err := p.guest(ctx, ref)
	if err != nil {
		return "", err
	}
	var task string
	err = p.do(ctx, http.MethodPost, g.path()+"/snapshot", url.Values{"snapname": {name}, "description": {description}}, &task)
	return task, err
}

func (p *proxmox) StartDelete(ctx context.Context, ref, name string) (string, error) {
	g, err := p.guest(ctx, ref)
	if err != nil {
		return "", err
	}
	var task string
	err = p.do(ctx, http.MethodDelete, g.path()+"/snapshot/"+url.PathEscape(name), nil, &task)
	return task, err
}

func (p *proxmox) HasSnapshot(ctx context.Context, ref, name string) (bool, error) {
	g, err := p.guest(ctx, ref)
	if err != nil {
		return false, err
	}
	var snapshots []struct {
		Name string `json:"name"`
	}
	if err := p.do(ctx, http.MethodGet, g.path()+"/snapshot", nil, &snapshots); err != nil {
		return false, err
	}
	for _, s := range snapshots {
		if s.Name == name {
			return true, nil
		}
	}
	return false, nil
}

func (p *proxmox) TaskDone(ctx context.Context, task string) (bool, error, error) {
	// UPID:<node>:<pid>:...
	parts := strings.Split(task, ":")
	if len(parts) < 3 {
		return false, nil, fmt.Errorf("unexpected Proxmox task %q", task)
	}
	var status struct {
		Status     string `json:"status"`
		ExitStatus string `json:"exitstatus"`
	}
	if err := p.do(ctx, http.MethodGet, "/nodes/"+url.PathEscape(parts[1])+"/tasks/"+url.PathEscape(task)+"/status", nil, &status); err != nil {
		return false, nil, err
	}
	switch {
	case status.Status != "stopped":
		return false, nil, nil
	case status.ExitStatus == "OK" || strings.HasPrefix(status.ExitStatus, "WARNINGS"):
		return true, nil, nil
	}
	return true, proxmoxError(status.ExitStatus), nil
}
