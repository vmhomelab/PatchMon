-- name: ListHypervisors :many
SELECT * FROM hypervisors ORDER BY name, id;

-- name: GetHypervisor :one
SELECT * FROM hypervisors WHERE id = $1;

-- name: CreateHypervisor :one
INSERT INTO hypervisors (id, name, kind, url, username, secret, cert_fingerprint)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateHypervisor :one
UPDATE hypervisors
SET name = $2, url = $3, username = $4, secret = $5, cert_fingerprint = $6, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteHypervisor :execrows
DELETE FROM hypervisors WHERE id = $1;

-- name: SetHypervisorChecked :exec
UPDATE hypervisors SET last_checked_at = NOW(), last_error = $2 WHERE id = $1;

-- name: ListHostsForVMMatch :many
SELECT h.id, h.friendly_name, h.network_interfaces, v.hypervisor_id, v.vm_ref, v.vm_name, v.manual
FROM hosts h
LEFT JOIN host_vms v ON v.host_id = h.id
ORDER BY h.friendly_name, h.id;

-- name: GetHostVM :one
SELECT v.*, h.network_interfaces
FROM host_vms v JOIN hosts h ON h.id = v.host_id
WHERE v.host_id = $1;

-- name: SetHostVM :exec
INSERT INTO host_vms (host_id, hypervisor_id, vm_ref, vm_name, manual)
VALUES ($1, $2, $3, $4, true)
ON CONFLICT (host_id) DO UPDATE
SET hypervisor_id = EXCLUDED.hypervisor_id, vm_ref = EXCLUDED.vm_ref, vm_name = EXCLUDED.vm_name, manual = true, updated_at = NOW();

-- name: SetMatchedHostVM :exec
-- Never replaces a VM that a user has chosen.
INSERT INTO host_vms (host_id, hypervisor_id, vm_ref, vm_name, manual)
VALUES ($1, $2, $3, $4, false)
ON CONFLICT (host_id) DO UPDATE
SET hypervisor_id = EXCLUDED.hypervisor_id, vm_ref = EXCLUDED.vm_ref, vm_name = EXCLUDED.vm_name, updated_at = NOW()
WHERE NOT host_vms.manual;

-- name: DeleteMatchedHostVM :exec
DELETE FROM host_vms WHERE host_id = $1 AND NOT manual;

-- name: DeleteHostVM :execrows
DELETE FROM host_vms WHERE host_id = $1;

-- name: InsertVMSnapshot :one
INSERT INTO vm_snapshots (id, patch_run_id, host_id, host_name, hypervisor_id, vm_ref, vm_name, name, status, error_message, delete_after)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetVMSnapshot :one
SELECT * FROM vm_snapshots WHERE id = $1;

-- name: GetVMSnapshotByRun :one
SELECT * FROM vm_snapshots WHERE patch_run_id = sqlc.arg('patch_run_id')::text;

-- name: UpdateVMSnapshot :exec
UPDATE vm_snapshots
SET status = $2, task_ref = $3, error_message = $4, delete_after = $5, next_attempt_at = $6, completed_at = $7, deleted_at = $8
WHERE id = $1;

-- name: ListExistingVMSnapshots :many
-- Snapshots that are on a hypervisor, or may be.
SELECT s.id, s.patch_run_id, s.host_id, s.host_name, s.vm_name, s.name, s.status, s.error_message, s.delete_after, s.created_at,
    h.name AS hypervisor_name, h.kind AS hypervisor_kind
FROM vm_snapshots s
JOIN hypervisors h ON h.id = s.hypervisor_id
WHERE s.delete_after IS NOT NULL
ORDER BY s.created_at DESC;

-- name: CountExistingVMSnapshots :many
SELECT hypervisor_id::text AS hypervisor_id, COUNT(*)::int AS count
FROM vm_snapshots
WHERE hypervisor_id IS NOT NULL AND delete_after IS NOT NULL
GROUP BY hypervisor_id;

-- name: ExpireVMSnapshot :execrows
UPDATE vm_snapshots SET delete_after = NOW(), next_attempt_at = NULL WHERE id = $1 AND status IN ('ready', 'failed') AND delete_after IS NOT NULL;

-- name: ListVMSnapshotsToTend :many
-- Snapshots to delete or being deleted, and those whose run was ended while they were being
-- created. The queue looks after a snapshot as long as its run is waiting for it.
SELECT s.* FROM vm_snapshots s
LEFT JOIN patch_runs r ON r.id = s.patch_run_id
WHERE s.hypervisor_id IS NOT NULL AND s.delete_after IS NOT NULL
  AND (s.next_attempt_at IS NULL OR s.next_attempt_at <= sqlc.arg('now'))
  AND (r.id IS NULL OR r.status NOT IN ('queued', 'running'))
  AND (s.status IN ('creating', 'deleting') OR s.delete_after <= sqlc.arg('now'))
ORDER BY s.hypervisor_id, (s.status = 'deleting') DESC, s.delete_after, s.id;
