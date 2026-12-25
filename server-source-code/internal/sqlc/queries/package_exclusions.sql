-- name: ListPackageExclusions :many
SELECT * FROM package_exclusions ORDER BY name, id;

-- name: GetPackageExclusion :one
SELECT * FROM package_exclusions WHERE id = $1;

-- name: CreatePackageExclusion :one
INSERT INTO package_exclusions (id, name, patterns, all_hosts, host_ids, host_group_ids)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdatePackageExclusion :one
UPDATE package_exclusions
SET name = $2, patterns = $3, all_hosts = $4, host_ids = $5, host_group_ids = $6, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeletePackageExclusion :execrows
DELETE FROM package_exclusions WHERE id = $1;

-- name: ListExcludedPackagesForHost :many
SELECT DISTINCT unnest(e.patterns)::text AS pattern
FROM package_exclusions e
WHERE e.all_hosts
   OR sqlc.arg('host_id')::text = ANY(e.host_ids)
   OR EXISTS (
       SELECT 1 FROM host_group_memberships m
       WHERE m.host_id = sqlc.arg('host_id')::text AND m.host_group_id = ANY(e.host_group_ids)
   )
ORDER BY pattern;

-- name: SetPatchRunExcludedPackages :exec
UPDATE patch_runs SET excluded_packages = $2 WHERE id = $1;

-- name: FailPatchRunsIgnoredForExclusions :many
-- An agent reports the start of a run at once. One that never does is too old to know
-- exclusions, and it has ignored the whole run.
UPDATE patch_runs
SET status = 'failed', error_message = sqlc.arg('error_message')::text, completed_at = NOW(), updated_at = NOW()
WHERE patch_runs.status = 'running' AND patch_runs.started_at IS NULL
  AND patch_runs.excluded_packages <> '{}'
  AND patch_runs.updated_at < NOW() - INTERVAL '5 minutes'
RETURNING id, host_id, (SELECT COALESCE(NULLIF(h.friendly_name, ''), h.hostname, '') FROM hosts h WHERE h.id = patch_runs.host_id)::text AS host_name;
