// Package vmsnapshot takes snapshots of the VMs that hosts run in before they are patched,
// and deletes them some days later.
package vmsnapshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/singleflight"
)

// Statuses of a snapshot. A failed one can still turn up on the hypervisor, for example after
// a timeout, so it is looked for once more when it would have been deleted.
const (
	StatusCreating = "creating"
	StatusReady    = "ready"
	StatusFailed   = "failed"
	StatusDeleting = "deleting"
	StatusDeleted  = "deleted"
)

// Limits for how many days a snapshot is kept.
const (
	MinKeepDays = 1
	MaxKeepDays = 30
)

const (
	createTimeout    = 30 * time.Minute
	deleteTimeout    = 6 * time.Hour
	retryDelete      = time.Hour
	forgetMissingVM  = 7 * 24 * time.Hour
	maxDeletes       = 3 // at a time on one hypervisor, because deleting causes disk load
	maxErrorLength   = 500
	description      = "Created by Patchhaven before patching. Patchhaven deletes it automatically."
	notFinishedInMin = "The snapshot was not finished within 30 minutes"
)

var (
	errNoHypervisor = errors.New("no connection to a Proxmox or vSphere server is set up")
	errNoVM         = errors.New("no VM was found for this host. Assign it under Patching > Snapshots")
)

// Service talks to the hypervisors of a database.
type Service struct {
	enc     *util.Encryption
	log     *slog.Logger
	now     func() time.Time
	connect func(context.Context, hypervisor.Config) (hypervisor.Client, error)
	matches singleflight.Group
}

// New creates the service.
func New(enc *util.Encryption, log *slog.Logger) *Service {
	return &Service{enc: enc, log: log, now: time.Now, connect: hypervisor.Connect}
}

// Connect opens the saved connection to a hypervisor.
func (s *Service) Connect(ctx context.Context, h db.Hypervisor) (hypervisor.Client, error) {
	if s.enc == nil {
		return nil, errors.New("the server has no key to decrypt the secret of the connection")
	}
	secret, err := s.enc.Decrypt(h.Secret)
	if err != nil {
		return nil, errors.New("the secret of the connection could not be decrypted. Enter it again")
	}
	return s.connect(ctx, hypervisor.Config{Kind: h.Kind, URL: h.Url, Username: h.Username, Secret: secret, Fingerprint: h.CertFingerprint})
}

// ListVMs lists the VMs of a hypervisor and notes whether that worked.
func (s *Service) ListVMs(ctx context.Context, d *database.DB, h db.Hypervisor) ([]hypervisor.VM, error) {
	vms, err := s.listVMs(ctx, h)
	var message *string
	if err != nil {
		message = errorText(err)
	}
	if dbErr := d.Queries.SetHypervisorChecked(ctx, db.SetHypervisorCheckedParams{ID: h.ID, LastError: message}); dbErr != nil {
		return nil, dbErr
	}
	return vms, err
}

func (s *Service) listVMs(ctx context.Context, h db.Hypervisor) ([]hypervisor.VM, error) {
	c, err := s.Connect(ctx, h)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.ListVMs(ctx)
}

func normalizeMAC(mac string) string {
	mac = strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(mac))
	if len(mac) != 12 || mac == "000000000000" || mac == "ffffffffffff" {
		return ""
	}
	return mac
}

func hostMACs(interfaces []byte) map[string]bool {
	var list []struct {
		MAC string `json:"macAddress"`
	}
	_ = json.Unmarshal(interfaces, &list)
	macs := map[string]bool{}
	for _, i := range list {
		if mac := normalizeMAC(i.MAC); mac != "" {
			macs[mac] = true
		}
	}
	return macs
}

func hasMAC(vm hypervisor.VM, macs map[string]bool) bool {
	for _, mac := range vm.MACs {
		if macs[normalizeMAC(mac)] {
			return true
		}
	}
	return false
}

type candidate struct {
	hypervisor db.Hypervisor
	vm         hypervisor.VM
}

// Match assigns to each host the VM that has one of its MAC addresses, unless a user has
// chosen a VM or several fit. It returns what went wrong with hypervisors that did not answer.
func (s *Service) Match(ctx context.Context, d *database.DB) (problems []string, err error) {
	// Hosts of one schedule all start at once and would each ask the hypervisor for everything.
	v, err, _ := s.matches.Do(fmt.Sprintf("%p", d), func() (any, error) { return s.match(context.WithoutCancel(ctx), d) })
	problems, _ = v.([]string)
	return problems, err
}

func (s *Service) match(ctx context.Context, d *database.DB) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	hypervisors, err := d.Queries.ListHypervisors(ctx)
	if err != nil {
		return nil, err
	}
	if len(hypervisors) == 0 {
		return nil, errNoHypervisor
	}
	var problems []string
	var all []candidate
	for _, h := range hypervisors {
		vms, err := s.ListVMs(ctx, d, h)
		if err != nil {
			problems = append(problems, h.Name+": "+err.Error())
		}
		for _, vm := range vms {
			all = append(all, candidate{h, vm})
		}
	}
	hosts, err := d.Queries.ListHostsForVMMatch(ctx)
	if err != nil {
		return problems, err
	}
	for _, host := range hosts {
		if host.Manual != nil && *host.Manual {
			continue
		}
		macs := hostMACs(host.NetworkInterfaces)
		var found []candidate
		for _, c := range all {
			if hasMAC(c.vm, macs) {
				found = append(found, c)
			}
		}
		switch {
		case len(found) == 1:
			c := found[0]
			err = d.Queries.SetMatchedHostVM(ctx, db.SetMatchedHostVMParams{HostID: host.ID, HypervisorID: c.hypervisor.ID, VmRef: c.vm.Ref, VmName: c.vm.Name})
		case host.HypervisorID != nil && (len(found) > 1 || len(problems) == 0):
			err = d.Queries.DeleteMatchedHostVM(ctx, host.ID)
		}
		if err != nil {
			return problems, err
		}
	}
	return problems, nil
}

type target struct {
	hypervisorID string
	client       hypervisor.Client
	vm           hypervisor.VM
}

// find returns the VM of a host with an open connection to its hypervisor.
func (s *Service) find(ctx context.Context, d *database.DB, hostID string) (target, error) {
	t, err := s.assigned(ctx, d, hostID)
	if err == nil || !errors.Is(err, errNoVM) {
		return t, err
	}
	problems, err := s.Match(ctx, d)
	if err != nil {
		return target{}, err
	}
	t, err = s.assigned(ctx, d, hostID)
	if errors.Is(err, errNoVM) && len(problems) > 0 {
		return target{}, fmt.Errorf("%w. Not every connection works: %s", err, strings.Join(problems, "; "))
	}
	return t, err
}

// assigned opens the VM assigned to a host. An automatic assignment only counts as long as
// the VM still has the host's MAC address, because a wrong snapshot is worse than none.
func (s *Service) assigned(ctx context.Context, d *database.DB, hostID string) (target, error) {
	link, err := d.Queries.GetHostVM(ctx, hostID)
	if errors.Is(err, pgx.ErrNoRows) {
		return target{}, errNoVM
	}
	if err != nil {
		return target{}, err
	}
	h, err := d.Queries.GetHypervisor(ctx, link.HypervisorID)
	if err != nil {
		return target{}, err
	}
	client, err := s.Connect(ctx, h)
	if err != nil {
		return target{}, fmt.Errorf("%s: %w", h.Name, err)
	}
	vm, err := client.VM(ctx, link.VmRef)
	if err == nil && (link.Manual || hasMAC(vm, hostMACs(link.NetworkInterfaces))) {
		return target{h.ID, client, vm}, nil
	}
	client.Close()
	if err == nil || errors.Is(err, hypervisor.ErrVMNotFound) && !link.Manual {
		return target{}, errNoVM
	}
	return target{}, fmt.Errorf("%s: %w", h.Name, err)
}

// Progress says how the snapshot of a run is getting on.
type Progress int

const (
	// Waiting means that the snapshot is still being created.
	Waiting Progress = iota
	// Done means that the snapshot exists.
	Done
	// Failed means that there is none.
	Failed
)

// Prepare starts the snapshot of a run, or checks on it. Call it again until it no longer
// returns Waiting. The snapshot says why it failed.
func (s *Service) Prepare(ctx context.Context, d *database.DB, run *db.GetPatchRunByIDRow) (Progress, string, error) {
	snap, err := d.Queries.GetVMSnapshotByRun(ctx, run.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		snap, err = s.begin(ctx, d, run)
	} else if err == nil && snap.Status == StatusCreating {
		err = s.advance(ctx, d, &snap)
	}
	if err != nil {
		return Waiting, "", err
	}
	switch snap.Status {
	case StatusCreating:
		return Waiting, "", nil
	case StatusReady:
		return Done, "", nil
	case StatusFailed:
		if snap.ErrorMessage != nil {
			return Failed, *snap.ErrorMessage, nil
		}
	}
	return Failed, "The snapshot no longer exists", nil
}

func (s *Service) begin(ctx context.Context, d *database.DB, run *db.GetPatchRunByIDRow) (db.VmSnapshot, error) {
	now := s.now()
	hostName := run.HostID
	if run.HostFriendlyName != nil && *run.HostFriendlyName != "" {
		hostName = *run.HostFriendlyName
	}
	p := db.InsertVMSnapshotParams{ID: uuid.New().String(), PatchRunID: &run.ID, HostID: &run.HostID, HostName: hostName}
	t, err := s.find(ctx, d, run.HostID)
	if err != nil {
		if ctx.Err() != nil {
			return db.VmSnapshot{}, err
		}
		s.log.Warn("vm snapshot: no snapshot possible", "host_id", run.HostID, "patch_run_id", run.ID, "error", err)
		p.Status, p.ErrorMessage = StatusFailed, errorText(err)
		return d.Queries.InsertVMSnapshot(ctx, p)
	}
	defer t.client.Close()
	keep := time.Duration(*run.SnapshotKeepDays) * 24 * time.Hour
	p.HypervisorID, p.VmRef, p.VmName = &t.hypervisorID, t.vm.Ref, t.vm.Name
	// Proxmox allows 40 characters, letters, digits, - and _.
	p.Name = "patchmon-" + now.UTC().Format("20060102-1504") + "-" + strings.ReplaceAll(run.ID, "-", "")[:6]
	p.Status, p.DeleteAfter = StatusCreating, pgtime.From(now.Add(keep))
	// Saved first, so that no snapshot exists that Patchhaven does not know of.
	snap, err := d.Queries.InsertVMSnapshot(ctx, p)
	if err != nil {
		return snap, err
	}
	s.start(ctx, t.client, &snap)
	return snap, s.save(ctx, d, snap)
}

func (s *Service) start(ctx context.Context, c hypervisor.Client, snap *db.VmSnapshot) {
	task, err := c.StartSnapshot(ctx, snap.VmRef, snap.Name, description)
	switch {
	case err == nil:
		snap.TaskRef = task
	case errors.Is(err, hypervisor.ErrBusy):
		// A backup is running, for example.
		s.log.Info("vm snapshot: VM is busy, trying again", "vm", snap.VmName, "error", err)
	default:
		s.fail(snap, err.Error())
	}
}

func (s *Service) fail(snap *db.VmSnapshot, message string) {
	s.log.Warn("vm snapshot: failed", "vm", snap.VmName, "snapshot", snap.Name, "error", message)
	snap.Status, snap.ErrorMessage, snap.CompletedAt = StatusFailed, errorText(errors.New(message)), pgtime.From(s.now())
}

// advance checks on a snapshot that is being created.
func (s *Service) advance(ctx context.Context, d *database.DB, snap *db.VmSnapshot) error {
	err := s.poll(ctx, d, snap)
	if err != nil {
		// The hypervisor may only be away for a moment.
		s.log.Warn("vm snapshot: check failed, trying again", "vm", snap.VmName, "snapshot", snap.Name, "error", err)
	}
	if snap.Status == StatusCreating && s.now().After(snap.CreatedAt.Time.Add(createTimeout)) {
		message := notFinishedInMin
		if err != nil {
			message += ": " + err.Error()
		} else if snap.TaskRef == "" {
			message += ", because another operation, such as a backup, locks the VM"
		}
		s.fail(snap, message)
	}
	return s.save(ctx, d, *snap)
}

func (s *Service) poll(ctx context.Context, d *database.DB, snap *db.VmSnapshot) error {
	h, err := d.Queries.GetHypervisor(ctx, *snap.HypervisorID)
	if err != nil {
		return err
	}
	c, err := s.Connect(ctx, h)
	if err != nil {
		return err
	}
	defer c.Close()
	if snap.TaskRef != "" {
		done, taskErr, err := c.TaskDone(ctx, snap.TaskRef)
		if err != nil || !done {
			return err
		}
		if errors.Is(taskErr, hypervisor.ErrBusy) {
			snap.TaskRef = ""
			return nil
		}
		if taskErr != nil {
			s.fail(snap, taskErr.Error())
			return nil
		}
	}
	exists, err := c.HasSnapshot(ctx, snap.VmRef, snap.Name)
	switch {
	case err != nil:
		return err
	case exists:
		snap.Status, snap.TaskRef, snap.CompletedAt = StatusReady, "", pgtime.From(s.now())
	case snap.TaskRef != "":
		s.fail(snap, "The server reported success, but the snapshot does not exist")
	default:
		s.start(ctx, c, snap)
	}
	return nil
}

func (s *Service) save(ctx context.Context, d *database.DB, snap db.VmSnapshot) error {
	// The hypervisor has already done its part, so a cancelled request must not lose it.
	return d.Queries.UpdateVMSnapshot(context.WithoutCancel(ctx), db.UpdateVMSnapshotParams{
		ID: snap.ID, Status: snap.Status, TaskRef: snap.TaskRef, ErrorMessage: snap.ErrorMessage, DeleteAfter: snap.DeleteAfter,
		NextAttemptAt: snap.NextAttemptAt, CompletedAt: snap.CompletedAt, DeletedAt: snap.DeletedAt,
	})
}

// Tend deletes snapshots that have been kept long enough, and finishes those that no run
// waits for any more.
func (s *Service) Tend(ctx context.Context, d *database.DB) error {
	snaps, err := d.Queries.ListVMSnapshotsToTend(ctx, pgtime.From(s.now()))
	if err != nil {
		return err
	}
	clients := map[string]hypervisor.Client{}
	failed := map[string]error{}
	deleting := map[string]int{}
	defer func() {
		for _, c := range clients {
			c.Close()
		}
	}()
	for i := range snaps {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		snap := &snaps[i]
		if snap.Status == StatusCreating {
			if err := s.advance(ctx, d, snap); err != nil {
				return err
			}
			continue
		}
		id := *snap.HypervisorID
		if snap.Status != StatusDeleting && deleting[id] >= maxDeletes {
			continue
		}
		if clients[id] == nil && failed[id] == nil {
			h, err := d.Queries.GetHypervisor(ctx, id)
			if err != nil {
				return err
			}
			if c, err := s.Connect(ctx, h); err != nil {
				failed[id] = err
			} else {
				clients[id] = c
			}
		}
		err := failed[id]
		if err == nil {
			err = s.remove(ctx, clients[id], snap)
		}
		if err != nil {
			s.postpone(snap, err)
		}
		if snap.Status == StatusDeleting {
			deleting[id]++
		}
		if err := s.save(ctx, d, *snap); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) postpone(snap *db.VmSnapshot, err error) {
	if errors.Is(err, hypervisor.ErrBusy) {
		if snap.Status == StatusDeleting {
			snap.Status, snap.TaskRef = StatusReady, ""
		}
		snap.NextAttemptAt = pgtime.From(s.now().Add(5 * time.Minute))
		return
	}
	if errors.Is(err, hypervisor.ErrVMNotFound) && s.now().After(snap.DeleteAfter.Time.Add(forgetMissingVM)) {
		s.log.Warn("vm snapshot: giving up on a snapshot, its VM is gone", "vm", snap.VmName, "snapshot", snap.Name)
		s.gone(snap)
		return
	}
	s.log.Warn("vm snapshot: could not be deleted, trying again later", "vm", snap.VmName, "snapshot", snap.Name, "error", err)
	if snap.Status == StatusDeleting {
		snap.Status, snap.TaskRef = StatusReady, ""
	}
	snap.ErrorMessage = errorText(fmt.Errorf("could not be deleted: %w", err))
	snap.NextAttemptAt = pgtime.From(s.now().Add(retryDelete))
}

// gone notes that nothing is left to delete.
func (s *Service) gone(snap *db.VmSnapshot) {
	if snap.Status != StatusFailed {
		snap.Status, snap.ErrorMessage, snap.DeletedAt = StatusDeleted, nil, pgtime.From(s.now())
	}
	snap.TaskRef, snap.DeleteAfter, snap.NextAttemptAt = "", pgtype.Timestamp{}, pgtype.Timestamp{}
}

// remove starts to delete a snapshot, or checks on that.
func (s *Service) remove(ctx context.Context, c hypervisor.Client, snap *db.VmSnapshot) error {
	if snap.Status == StatusDeleting {
		done, taskErr, err := c.TaskDone(ctx, snap.TaskRef)
		switch {
		case err != nil:
			return err
		case !done:
			if s.now().After(snap.DeleteAfter.Time.Add(deleteTimeout)) && snap.ErrorMessage == nil {
				snap.ErrorMessage = errorText(errors.New("Deleting takes unusually long")) //nolint:staticcheck // shown to users
			}
			return nil
		case taskErr != nil:
			return taskErr
		}
	}
	exists, err := c.HasSnapshot(ctx, snap.VmRef, snap.Name)
	if err != nil {
		return err
	}
	if !exists {
		s.gone(snap)
		return nil
	}
	if snap.Status == StatusDeleting {
		return errors.New("the server reported success, but the snapshot still exists")
	}
	task, err := c.StartDelete(ctx, snap.VmRef, snap.Name)
	if err != nil {
		return err
	}
	snap.Status, snap.TaskRef, snap.ErrorMessage, snap.NextAttemptAt = StatusDeleting, task, nil, pgtype.Timestamp{}
	return nil
}

// errorText makes an error presentable: it starts with a capital letter and is not too long.
func errorText(err error) *string {
	text := []rune(strings.ToValidUTF8(strings.ReplaceAll(err.Error(), "\x00", ""), ""))
	if len(text) > maxErrorLength {
		text = append(text[:maxErrorLength], '…')
	}
	if len(text) > 0 {
		text[0] = unicode.ToUpper(text[0])
	}
	out := string(text)
	return &out
}
