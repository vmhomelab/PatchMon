package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/hypervisor"
	"github.com/PatchMon/PatchMon/server-source-code/internal/middleware"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/PatchMon/PatchMon/server-source-code/internal/vmsnapshot"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxHypervisorName   = 100
	maxHypervisorField  = 500
	invalidSnapshotDays = "A snapshot can be kept for 1 to 30 days"
)

var (
	proxmoxTokenID  = regexp.MustCompile(`^[^@!\s=]+@[^@!\s=]+![^@!\s=]+$`)
	certFingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func validSnapshotDays(days *int32) bool {
	return days == nil || *days >= vmsnapshot.MinKeepDays && *days <= vmsnapshot.MaxKeepDays
}

// VMSnapshotsHandler manages the connections to hypervisors, which VM each host runs in, and
// the snapshots taken before patching.
type VMSnapshotsHandler struct {
	db          database.DBProvider
	permissions *store.PermissionsStore
	audit       *store.AuditLogsStore
	enc         *util.Encryption
	snapshots   *vmsnapshot.Service
	log         *slog.Logger
}

// NewVMSnapshotsHandler creates the handler.
func NewVMSnapshotsHandler(db database.DBProvider, permissions *store.PermissionsStore, audit *store.AuditLogsStore, enc *util.Encryption, log *slog.Logger) *VMSnapshotsHandler {
	return &VMSnapshotsHandler{db: db, permissions: permissions, audit: audit, enc: enc, snapshots: vmsnapshot.New(enc, log), log: log}
}

type hypervisorRequest struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Username string `json:"username"`
	// Secret may be empty on an update to keep the saved one.
	Secret          string `json:"secret"`
	CertFingerprint string `json:"cert_fingerprint"`
}

// validate cleans the request up and returns what is wrong with it, or "".
func (req *hypervisorRequest) validate() string {
	req.Name, req.Username, req.Secret = strings.TrimSpace(req.Name), strings.TrimSpace(req.Username), strings.TrimSpace(req.Secret)
	switch {
	case req.Name == "" || utf8.RuneCountInString(req.Name) > maxHypervisorName:
		return "The name must have between 1 and 100 characters"
	case req.Kind != hypervisor.KindProxmox && req.Kind != hypervisor.KindVSphere:
		return "Choose Proxmox VE or VMware vSphere"
	case req.Username == "" || len(req.Username) > maxHypervisorField || len(req.Secret) > maxHypervisorField:
		return "Enter the account"
	case req.Kind == hypervisor.KindProxmox && !proxmoxTokenID.MatchString(req.Username):
		return "The token ID must look like user@pve!name"
	case req.CertFingerprint != "" && !certFingerprint.MatchString(req.CertFingerprint):
		return "Invalid certificate fingerprint"
	}
	url, err := hypervisor.NormalizeURL(req.Kind, req.URL)
	if err != nil {
		return "Invalid address: " + err.Error()
	}
	req.URL = url
	return ""
}

func (h *VMSnapshotsHandler) hypervisorResponse(r *http.Request, row db.Hypervisor, snapshots int32) map[string]any {
	out := map[string]any{"id": row.ID, "name": row.Name, "kind": row.Kind}
	if roleHas(r, h.permissions, func(p *models.RolePermission) bool { return p.CanManageSettings }) {
		out["url"], out["username"], out["cert_fingerprint"] = row.Url, row.Username, row.CertFingerprint
		out["last_checked_at"], out["last_error"], out["snapshot_count"] = pgTimeToISOPtr(row.LastCheckedAt), row.LastError, snapshots
	}
	return out
}

// ListHypervisors handles GET /patching/hypervisors.
func (h *VMSnapshotsHandler) ListHypervisors(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	rows, err := q.ListHypervisors(r.Context())
	if err != nil {
		h.fail(w, "list hypervisors", err)
		return
	}
	counts, err := q.CountExistingVMSnapshots(r.Context())
	if err != nil {
		h.fail(w, "count snapshots", err)
		return
	}
	byID := map[string]int32{}
	for _, c := range counts {
		byID[c.HypervisorID] = c.Count
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		out[i] = h.hypervisorResponse(r, row, byID[row.ID])
	}
	JSON(w, http.StatusOK, map[string]any{"hypervisors": out})
}

// CreateHypervisor handles POST /patching/hypervisors.
func (h *VMSnapshotsHandler) CreateHypervisor(w http.ResponseWriter, r *http.Request) {
	req, ok := h.readHypervisor(w, r)
	if !ok {
		return
	}
	if req.Secret == "" {
		Error(w, http.StatusBadRequest, "Enter the secret or password")
		return
	}
	secret, ok := h.check(w, r, req)
	if !ok {
		return
	}
	row, err := h.db.DB(r.Context()).Queries.CreateHypervisor(r.Context(), db.CreateHypervisorParams{
		ID: uuid.New().String(), Name: req.Name, Kind: req.Kind, Url: req.URL, Username: req.Username, Secret: secret, CertFingerprint: req.CertFingerprint,
	})
	if err != nil {
		h.fail(w, "create hypervisor", err)
		return
	}
	h.recordHypervisor(r, "hypervisor_created", row)
	JSON(w, http.StatusCreated, h.hypervisorResponse(r, row, 0))
}

// UpdateHypervisor handles PUT /patching/hypervisors/{id}.
func (h *VMSnapshotsHandler) UpdateHypervisor(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	old, err := q.GetHypervisor(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load hypervisor", err)
		return
	}
	req, ok := h.readHypervisor(w, r)
	if !ok {
		return
	}
	if req.Kind != old.Kind {
		Error(w, http.StatusBadRequest, "The type of a connection cannot be changed")
		return
	}
	if req.Secret == "" {
		// Otherwise the saved secret could be sent to a server of someone's choice.
		if req.URL != old.Url || req.Username != old.Username {
			Error(w, http.StatusBadRequest, "Enter the secret or password again when you change the address or the account")
			return
		}
		if h.enc != nil {
			req.Secret, err = h.enc.Decrypt(old.Secret)
		}
		if err != nil || req.Secret == "" {
			Error(w, http.StatusBadRequest, "The saved secret cannot be read any more. Enter it again")
			return
		}
	}
	secret, ok := h.check(w, r, req)
	if !ok {
		return
	}
	row, err := q.UpdateHypervisor(r.Context(), db.UpdateHypervisorParams{
		ID: old.ID, Name: req.Name, Url: req.URL, Username: req.Username, Secret: secret, CertFingerprint: req.CertFingerprint,
	})
	if err != nil {
		h.fail(w, "update hypervisor", err)
		return
	}
	h.recordHypervisor(r, "hypervisor_updated", row)
	JSON(w, http.StatusOK, h.hypervisorResponse(r, row, 0))
}

// DeleteHypervisor handles DELETE /patching/hypervisors/{id}. Snapshots stay on the server.
func (h *VMSnapshotsHandler) DeleteHypervisor(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	row, err := q.GetHypervisor(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load hypervisor", err)
		return
	}
	if _, err := q.DeleteHypervisor(r.Context(), row.ID); err != nil {
		h.fail(w, "delete hypervisor", err)
		return
	}
	h.recordHypervisor(r, "hypervisor_deleted", row)
	w.WriteHeader(http.StatusNoContent)
}

func (h *VMSnapshotsHandler) readHypervisor(w http.ResponseWriter, r *http.Request) (req hypervisorRequest, ok bool) {
	if err := decodeJSON(r, &req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return req, false
	}
	if msg := req.validate(); msg != "" {
		Error(w, http.StatusBadRequest, msg)
		return req, false
	}
	return req, true
}

// check signs in to the server and returns the encrypted secret. When the certificate is not
// trusted it answers with its fingerprint, for the user to confirm.
func (h *VMSnapshotsHandler) check(w http.ResponseWriter, r *http.Request, req hypervisorRequest) (string, bool) {
	if h.enc == nil {
		Error(w, http.StatusServiceUnavailable, "The server has no key to encrypt the secret with")
		return "", false
	}
	secret, err := h.enc.Encrypt(req.Secret)
	if err != nil {
		h.fail(w, "encrypt secret", err)
		return "", false
	}
	client, err := h.snapshots.Connect(r.Context(), db.Hypervisor{Kind: req.Kind, Url: req.URL, Username: req.Username, Secret: secret, CertFingerprint: req.CertFingerprint})
	var vms []hypervisor.VM
	if err == nil {
		vms, err = client.ListVMs(r.Context())
		client.Close()
	}
	var cert *hypervisor.CertificateError
	switch {
	case errors.As(err, &cert):
		JSON(w, http.StatusConflict, map[string]any{
			"error":       "The certificate of the server is not trusted",
			"certificate": map[string]any{"fingerprint": cert.Fingerprint, "subject": cert.Subject, "not_after": cert.NotAfter.UTC().Format(time.RFC3339)},
		})
		return "", false
	case err != nil:
		Error(w, http.StatusBadGateway, "The connection does not work: "+err.Error())
		return "", false
	case len(vms) == 0:
		Error(w, http.StatusBadGateway, "The connection works, but the account sees no VMs. Check its permissions")
		return "", false
	}
	return secret, true
}

// ListVMs handles GET /patching/vms, for choosing a VM by hand.
func (h *VMSnapshotsHandler) ListVMs(w http.ResponseWriter, r *http.Request) {
	d := h.db.DB(r.Context())
	rows, err := d.Queries.ListHypervisors(r.Context())
	if err != nil {
		h.fail(w, "list hypervisors", err)
		return
	}
	vms, problems := []map[string]string{}, []string{}
	for _, row := range rows {
		found, err := h.snapshots.ListVMs(r.Context(), d, row)
		if err != nil {
			problems = append(problems, row.Name+": "+err.Error())
		}
		for _, vm := range found {
			vms = append(vms, map[string]string{"hypervisor_id": row.ID, "hypervisor_name": row.Name, "ref": vm.Ref, "name": vm.Name})
		}
	}
	slices.SortStableFunc(vms, func(a, b map[string]string) int { return strings.Compare(a["name"], b["name"]) })
	JSON(w, http.StatusOK, map[string]any{"vms": vms, "problems": problems})
}

// ListHostVMs handles GET /patching/host-vms.
func (h *VMSnapshotsHandler) ListHostVMs(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.DB(r.Context()).Queries.ListHostsForVMMatch(r.Context())
	if err != nil {
		h.fail(w, "list host VMs", err)
		return
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		out[i] = map[string]any{"host_id": row.ID, "host_name": row.FriendlyName, "vm": nil}
		if row.HypervisorID != nil {
			out[i]["vm"] = map[string]any{"hypervisor_id": row.HypervisorID, "ref": row.VmRef, "name": row.VmName, "manual": row.Manual}
		}
	}
	JSON(w, http.StatusOK, map[string]any{"hosts": out})
}

// MatchHostVMs handles POST /patching/host-vms/match.
func (h *VMSnapshotsHandler) MatchHostVMs(w http.ResponseWriter, r *http.Request) {
	problems, err := h.snapshots.Match(r.Context(), h.db.DB(r.Context()))
	if err != nil {
		h.fail(w, "match hosts", err)
		return
	}
	if problems == nil {
		problems = []string{}
	}
	JSON(w, http.StatusOK, map[string]any{"problems": problems})
}

// SetHostVM handles PUT /patching/host-vms/{hostId}.
func (h *VMSnapshotsHandler) SetHostVM(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HypervisorID string `json:"hypervisor_id"`
		Ref          string `json:"ref"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Ref == "" {
		Error(w, http.StatusBadRequest, "Choose a VM")
		return
	}
	d, hostID := h.db.DB(r.Context()), chi.URLParam(r, "hostId")
	row, err := d.Queries.GetHypervisor(r.Context(), body.HypervisorID)
	if err != nil {
		h.fail(w, "load hypervisor", err)
		return
	}
	client, err := h.snapshots.Connect(r.Context(), row)
	var vm hypervisor.VM
	if err == nil {
		vm, err = client.VM(r.Context(), body.Ref)
		client.Close()
	}
	if err != nil {
		Error(w, http.StatusBadGateway, "The VM could not be loaded: "+err.Error())
		return
	}
	err = d.Queries.SetHostVM(r.Context(), db.SetHostVMParams{HostID: hostID, HypervisorID: row.ID, VmRef: vm.Ref, VmName: vm.Name})
	if isForeignKeyViolation(err) {
		Error(w, http.StatusNotFound, "Host not found")
		return
	}
	if err != nil {
		h.fail(w, "assign VM", err)
		return
	}
	h.record(r, "host_vm_assigned", map[string]any{"host_id": hostID, "hypervisor_id": row.ID, "vm_ref": vm.Ref, "vm_name": vm.Name})
	JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ResetHostVM handles DELETE /patching/host-vms/{hostId}. The next search assigns a VM again.
func (h *VMSnapshotsHandler) ResetHostVM(w http.ResponseWriter, r *http.Request) {
	hostID := chi.URLParam(r, "hostId")
	n, err := h.db.DB(r.Context()).Queries.DeleteHostVM(r.Context(), hostID)
	if err != nil {
		h.fail(w, "reset VM", err)
		return
	}
	if n > 0 {
		h.record(r, "host_vm_reset", map[string]any{"host_id": truncateForLog(hostID, 64)})
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListSnapshots handles GET /patching/snapshots.
func (h *VMSnapshotsHandler) ListSnapshots(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.DB(r.Context()).Queries.ListExistingVMSnapshots(r.Context())
	if err != nil {
		h.fail(w, "list snapshots", err)
		return
	}
	out := make([]map[string]any, len(rows))
	for i, s := range rows {
		out[i] = map[string]any{
			"id": s.ID, "patch_run_id": s.PatchRunID, "host_id": s.HostID, "host_name": s.HostName, "vm_name": s.VmName, "name": s.Name,
			"status": s.Status, "error_message": s.ErrorMessage, "hypervisor_name": s.HypervisorName,
			"created_at": pgTimeToISOPtr(s.CreatedAt), "delete_after": pgTimeToISOPtr(s.DeleteAfter),
		}
	}
	JSON(w, http.StatusOK, map[string]any{"snapshots": out})
}

// DeleteSnapshot handles DELETE /patching/snapshots/{id}. The queue deletes it within a minute.
func (h *VMSnapshotsHandler) DeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	q := h.db.DB(r.Context()).Queries
	s, err := q.GetVMSnapshot(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, "load snapshot", err)
		return
	}
	n, err := q.ExpireVMSnapshot(r.Context(), s.ID)
	if err != nil {
		h.fail(w, "delete snapshot", err)
		return
	}
	if n == 0 {
		Error(w, http.StatusConflict, "This snapshot cannot be deleted now")
		return
	}
	h.record(r, "vm_snapshot_deleted", map[string]any{"snapshot_id": s.ID, "name": s.Name, "vm_name": s.VmName, "host_id": s.HostID})
	JSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (h *VMSnapshotsHandler) fail(w http.ResponseWriter, action string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		Error(w, http.StatusNotFound, "Not found")
		return
	}
	h.log.Error("vm snapshots: "+action, "error", err)
	Error(w, http.StatusInternalServerError, "The request could not be processed")
}

func (h *VMSnapshotsHandler) recordHypervisor(r *http.Request, event string, row db.Hypervisor) {
	h.record(r, event, map[string]any{"hypervisor_id": row.ID, "name": row.Name, "kind": row.Kind, "url": row.Url, "username": row.Username, "cert_fingerprint": row.CertFingerprint})
}

func (h *VMSnapshotsHandler) record(r *http.Request, event string, meta map[string]any) {
	actor, _ := r.Context().Value(middleware.UserIDKey).(string)
	if err := h.audit.Record(r.Context(), newAuditEntry(r, event, actor, "", true, meta)); err != nil {
		h.log.Error("vm snapshots: audit", "event", event, "error", err)
	}
}

// patchRunSnapshotResponse describes the snapshot of a run, or nil when none was asked for.
func patchRunSnapshotResponse(run *db.GetPatchRunByIDRow, s *db.VmSnapshot) map[string]any {
	if run.SnapshotKeepDays == nil {
		return nil
	}
	out := map[string]any{"status": "pending", "keep_days": run.SnapshotKeepDays, "required": run.SnapshotRequired}
	if s != nil {
		out["status"], out["name"], out["vm_name"], out["error_message"] = s.Status, s.Name, s.VmName, s.ErrorMessage
		out["created_at"], out["delete_after"], out["deleted_at"] = pgTimeToISOPtr(s.CreatedAt), pgTimeToISOPtr(s.DeleteAfter), pgTimeToISOPtr(s.DeletedAt)
	}
	return out
}
