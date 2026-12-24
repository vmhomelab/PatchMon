-- name: InsertHostCommand :exec
INSERT INTO host_commands (id, host_id, kind, script, kb, block_reinstall, timeout_seconds, delay_seconds, triggered_by_user_id, container_id, container_name, remove_old_image, skip_image_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: PruneHostCommands :exec
-- Keeps the newest commands of a host; one still in progress is never removed.
DELETE FROM host_commands
WHERE host_commands.host_id = sqlc.arg('host_id')
  AND host_commands.status NOT IN ('pending', 'running')
  AND host_commands.id NOT IN (
      SELECT hc.id FROM host_commands hc
      WHERE hc.host_id = sqlc.arg('host_id')
      ORDER BY hc.created_at DESC LIMIT sqlc.arg('keep')
  );

-- name: ClaimHostCommand :one
UPDATE host_commands
SET status = 'running', started_at = NOW()
WHERE id = $1 AND host_id = $2 AND status = 'pending'
RETURNING *;

-- name: AppendHostCommandOutput :execrows
UPDATE host_commands
SET output = LEFT(output || sqlc.arg('chunk')::text, sqlc.arg('max_length')::int)
WHERE id = $1 AND host_id = $2 AND status = 'running';

-- name: FinishHostCommand :one
UPDATE host_commands
SET status = sqlc.arg('status'),
    output = sqlc.arg('output'),
    exit_code = sqlc.narg('exit_code'),
    error_message = sqlc.narg('error_message'),
    reboot_required = sqlc.narg('reboot_required'),
    completed_at = NOW()
WHERE id = $1 AND host_id = $2 AND status = 'running'
RETURNING *;

-- name: FailPendingHostCommand :execrows
UPDATE host_commands
SET status = 'failed', error_message = sqlc.arg('error_message')::text, completed_at = NOW()
WHERE id = $1 AND status = 'pending';

-- name: CancelPendingHostCommand :execrows
UPDATE host_commands
SET status = 'cancelled', completed_at = NOW()
WHERE id = $1 AND status = 'pending';

-- name: FailStaleHostCommands :exec
-- An agent picks a command up within seconds and always reports within its time limit, so a
-- command past either deadline was lost, for example because the host restarted.
UPDATE host_commands
SET status = 'failed',
    error_message = CASE WHEN status = 'pending'
        THEN sqlc.arg('not_picked_up')::text
        ELSE sqlc.arg('no_result')::text END,
    completed_at = NOW()
WHERE (status = 'pending' AND created_at < NOW() - INTERVAL '2 minutes')
   OR (status = 'running' AND started_at < NOW() - make_interval(secs => timeout_seconds) - INTERVAL '10 minutes');

-- name: ListHostCommands :many
SELECT c.id, c.host_id, h.friendly_name AS host_name, c.kind, c.status, c.kb, c.block_reinstall, c.container_name,
       c.exit_code, c.error_message, c.reboot_required, c.created_at, c.started_at, c.completed_at,
       u.username AS triggered_by
FROM host_commands c
JOIN hosts h ON h.id = c.host_id
LEFT JOIN users u ON u.id = c.triggered_by_user_id
WHERE sqlc.arg('host_id')::text = '' OR c.host_id = sqlc.arg('host_id')::text
ORDER BY c.created_at DESC, c.id
LIMIT sqlc.arg('max_rows');

-- name: GetHostCommand :one
SELECT sqlc.embed(c), h.friendly_name AS host_name, h.api_id, u.username AS triggered_by
FROM host_commands c
JOIN hosts h ON h.id = c.host_id
LEFT JOIN users u ON u.id = c.triggered_by_user_id
WHERE c.id = $1;

-- name: BlockHostUpdate :exec
INSERT INTO host_blocked_updates (host_id, kb) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: UnblockHostUpdate :exec
DELETE FROM host_blocked_updates WHERE host_id = $1 AND kb = $2;

-- name: ListHostBlockedUpdates :many
SELECT kb, created_at FROM host_blocked_updates WHERE host_id = $1 ORDER BY created_at DESC;

-- name: ListInstalledHostUpdates :many
SELECT p.id AS package_id, p.name AS kb, hp.is_security_update, hp.installed_at
FROM host_packages hp
JOIN packages p ON p.id = hp.package_id
WHERE hp.host_id = $1
  AND p.category = 'Windows Update'
  AND NOT hp.needs_update
  AND p.name ~ '^KB[0-9]{6,8}$'
ORDER BY hp.installed_at DESC NULLS LAST, p.name DESC;
