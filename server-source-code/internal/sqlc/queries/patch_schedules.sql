-- name: ListPatchSchedules :many
SELECT * FROM patch_schedules ORDER BY name, id;

-- name: GetPatchSchedule :one
SELECT * FROM patch_schedules WHERE id = $1;

-- name: CreatePatchSchedule :one
INSERT INTO patch_schedules (id, name, enabled, cron_expr, timezone, host_ids, host_group_ids, security_only, include_apps, reboot_if_needed, start_window_minutes, next_run_at, script_set_id, snapshot_keep_days, snapshot_required)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING *;

-- name: UpdatePatchSchedule :one
UPDATE patch_schedules
SET name = $2, enabled = $3, cron_expr = $4, timezone = $5, host_ids = $6, host_group_ids = $7,
    security_only = $8, include_apps = $9, reboot_if_needed = $10, start_window_minutes = $11, next_run_at = $12, script_set_id = $13,
    snapshot_keep_days = $14, snapshot_required = $15, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeletePatchSchedule :execrows
DELETE FROM patch_schedules WHERE id = $1;

-- name: MovePatchSchedule :exec
UPDATE patch_schedules SET next_run_at = $2, timezone = $3 WHERE id = $1;

-- name: ClaimPatchSchedule :execrows
-- Moves a due schedule on to its next time. Matching the time the caller read makes sure
-- that a schedule starts once, and not at all when it was edited or switched off meanwhile.
UPDATE patch_schedules
SET next_run_at = sqlc.arg('next_run_at'), last_run_at = sqlc.arg('last_run_at'), last_result = NULL
WHERE id = sqlc.arg('id') AND enabled AND next_run_at = sqlc.arg('due_at');

-- name: SetPatchScheduleResult :exec
UPDATE patch_schedules SET last_result = $2 WHERE id = $1;

-- name: ListPatchScheduleHosts :many
SELECT h.id, h.friendly_name, h.api_id, h.os_type, h.package_manager, h.agent_version
FROM hosts h
WHERE h.id = ANY(sqlc.arg('host_ids')::text[])
   OR EXISTS (
       SELECT 1 FROM host_group_memberships m
       WHERE m.host_id = h.id AND m.host_group_id = ANY(sqlc.arg('host_group_ids')::text[])
   )
ORDER BY h.friendly_name, h.id;

-- name: ListPendingSecurityUpdates :many
SELECT p.name, hp.wua_guid, hp.wua_revision_number, hp.wua_kb
FROM host_packages hp
JOIN packages p ON p.id = hp.package_id
WHERE hp.host_id = $1 AND hp.needs_update AND hp.is_security_update
ORDER BY p.name;

-- name: ListPatchRunsForReboot :many
-- Runs that ended well and still owe their host a restart check. The post-patch report says
-- whether a restart is needed, so a run waits for it unless the agent already asked for one.
SELECT pr.id, pr.host_id, pr.created_at, h.api_id, h.friendly_name,
    (COALESCE(h.needs_reboot, false) OR COALESCE(pr.reboot_required, false))::boolean AS reboot_needed,
    (COALESCE(pr.reboot_required, false) OR h.awaiting_post_patch_report_run_id IS DISTINCT FROM pr.id)::boolean AS report_received
FROM patch_runs pr
JOIN hosts h ON h.id = pr.host_id
WHERE pr.reboot_if_needed AND pr.status = 'completed' AND pr.completed_at < sqlc.arg('completed_before');

-- name: ClearPatchRunReboot :execrows
UPDATE patch_runs SET reboot_if_needed = false WHERE id = $1 AND reboot_if_needed;
