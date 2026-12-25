-- name: LockHostForServiceIssues :one
SELECT id FROM hosts WHERE id = $1 FOR UPDATE;

-- name: ListHostServiceIssues :many
SELECT * FROM host_service_issues WHERE host_id = $1 ORDER BY detected_at DESC, name;

-- name: DeleteHostServiceIssuesExcept :execrows
DELETE FROM host_service_issues WHERE host_id = $1 AND NOT (name = ANY(sqlc.arg('names')::text[]));

-- name: UpsertHostServiceIssue :exec
-- A service that went down again counts as new: it is reported even if the last time was dismissed.
INSERT INTO host_service_issues (host_id, name, display_name, state, trigger, patch_run_id, detected_at)
VALUES (sqlc.arg('host_id'), sqlc.arg('name'), sqlc.arg('display_name'), sqlc.arg('state'), sqlc.arg('trigger'),
        (SELECT r.id FROM patch_runs r WHERE r.id = sqlc.arg('patch_run_id')::text AND r.host_id = sqlc.arg('host_id')),
        sqlc.arg('detected_at'))
ON CONFLICT (host_id, name) DO UPDATE SET
    display_name = EXCLUDED.display_name, state = EXCLUDED.state, trigger = EXCLUDED.trigger,
    patch_run_id = EXCLUDED.patch_run_id, detected_at = EXCLUDED.detected_at,
    notified_at = CASE WHEN host_service_issues.detected_at = EXCLUDED.detected_at THEN host_service_issues.notified_at END,
    dismissed_at = CASE WHEN host_service_issues.detected_at = EXCLUDED.detected_at THEN host_service_issues.dismissed_at END;

-- name: MarkHostServiceIssuesNotified :exec
UPDATE host_service_issues SET notified_at = NOW() WHERE host_id = $1 AND name = ANY(sqlc.arg('names')::text[]);

-- name: DismissHostServiceIssues :many
UPDATE host_service_issues SET dismissed_at = NOW()
WHERE host_id = sqlc.arg('host_id') AND dismissed_at IS NULL
  AND (sqlc.arg('name')::text = '' OR name = sqlc.arg('name')::text)
RETURNING name;
