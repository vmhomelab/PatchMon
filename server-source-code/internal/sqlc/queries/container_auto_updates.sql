-- name: GetContainerAutoUpdateSettings :one
SELECT * FROM container_auto_update_settings;

-- name: UpdateContainerAutoUpdateSettings :one
UPDATE container_auto_update_settings
SET cron_expr = $1, timezone = $2, remove_old_images = $3, next_run_at = $4
RETURNING *;

-- name: MoveContainerAutoUpdates :exec
UPDATE container_auto_update_settings SET next_run_at = $1, timezone = $2;

-- name: ClaimContainerAutoUpdates :execrows
-- Moves the due updates on to their next time. Matching the time the caller read makes sure
-- that they start once, and not at all when the time was changed meanwhile.
UPDATE container_auto_update_settings
SET next_run_at = sqlc.arg('next_run_at'), last_run_at = sqlc.arg('last_run_at'), last_result = NULL
WHERE next_run_at = sqlc.arg('due_at');

-- name: SetContainerAutoUpdateResult :exec
UPDATE container_auto_update_settings SET last_result = $1;

-- name: EnableContainerAutoUpdate :exec
INSERT INTO container_auto_updates (host_id, container_name) VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: DisableContainerAutoUpdate :exec
DELETE FROM container_auto_updates WHERE host_id = $1 AND container_name = $2;

-- name: SetContainerFailedImage :exec
-- Remembers the image a container could not be updated to. An empty ID forgets it.
UPDATE container_auto_updates SET failed_image_id = $3 WHERE host_id = $1 AND container_name = $2;

-- name: ListContainerAutoUpdatesByHosts :many
SELECT host_id, container_name, failed_image_id FROM container_auto_updates
WHERE host_id = ANY(sqlc.arg('host_ids')::text[]);

-- name: ListAutoUpdatedContainers :many
SELECT sqlc.embed(dc), a.failed_image_id, h.friendly_name AS host_name, h.api_id
FROM container_auto_updates a
JOIN docker_containers dc ON dc.host_id = a.host_id AND dc.name = a.container_name
JOIN hosts h ON h.id = a.host_id
ORDER BY h.friendly_name, h.id, dc.name;

-- name: HasActiveContainerUpdate :one
SELECT EXISTS (
    SELECT 1 FROM host_commands
    WHERE host_id = $1 AND container_name = $2
      AND kind IN ('docker_update', 'docker_auto_update') AND status IN ('pending', 'running')
);

-- name: GetContainersByIDs :many
SELECT * FROM docker_containers WHERE id = ANY(sqlc.arg('ids')::text[]) ORDER BY host_id, name;
