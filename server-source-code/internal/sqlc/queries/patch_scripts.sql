-- name: ListPatchScriptSets :many
SELECT * FROM patch_script_sets ORDER BY name, id;

-- name: GetPatchScriptSet :one
SELECT * FROM patch_script_sets WHERE id = $1;

-- name: CreatePatchScriptSet :one
INSERT INTO patch_script_sets (id, name, unix_before, unix_after, windows_before, windows_after, timeout_seconds)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdatePatchScriptSet :one
UPDATE patch_script_sets
SET name = $2, unix_before = $3, unix_after = $4, windows_before = $5, windows_after = $6, timeout_seconds = $7, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeletePatchScriptSet :execrows
DELETE FROM patch_script_sets WHERE id = $1;

-- name: InsertPatchRunScript :exec
INSERT INTO patch_run_scripts (patch_run_id, phase, set_name, script, timeout_seconds)
VALUES ($1, $2, $3, $4, $5);

-- name: CopyPatchRunScripts :exec
-- An approved run gets the scripts that were chosen for the validated one.
INSERT INTO patch_run_scripts (patch_run_id, phase, set_name, script, timeout_seconds)
SELECT sqlc.arg('to_run_id')::text, s.phase, s.set_name, s.script, s.timeout_seconds
FROM patch_run_scripts s WHERE s.patch_run_id = sqlc.arg('from_run_id')::text;

-- name: ListPatchRunScripts :many
SELECT * FROM patch_run_scripts WHERE patch_run_id = $1 ORDER BY phase DESC;

-- name: PatchRunHasScripts :one
SELECT EXISTS(SELECT 1 FROM patch_run_scripts WHERE patch_run_id = $1);

-- name: ClaimPatchRunScripts :many
-- Hands the scripts of a running patch run to its host, once.
UPDATE patch_run_scripts s
SET claimed_at = NOW()
FROM patch_runs r
WHERE r.id = s.patch_run_id AND r.id = sqlc.arg('patch_run_id') AND r.host_id = sqlc.arg('host_id')
  AND r.status = 'running' AND NOT r.dry_run AND s.claimed_at IS NULL
RETURNING s.phase, s.script, s.timeout_seconds;

-- name: StartPatchRunScript :execrows
UPDATE patch_run_scripts SET status = 'running', started_at = NOW()
WHERE patch_run_id = $1 AND phase = $2 AND status = 'pending' AND claimed_at IS NOT NULL;

-- name: AppendPatchRunScriptOutput :execrows
UPDATE patch_run_scripts
SET output = LEFT(output || sqlc.arg('chunk')::text, sqlc.arg('max_length')::int)
WHERE patch_run_id = sqlc.arg('patch_run_id') AND phase = sqlc.arg('phase') AND status = 'running';

-- name: FinishPatchRunScript :execrows
-- Also accepts a script whose start was never reported because the server was away.
UPDATE patch_run_scripts
SET status = sqlc.arg('status'), output = sqlc.arg('output'), exit_code = sqlc.narg('exit_code'),
    error_message = sqlc.narg('error_message'), completed_at = NOW()
WHERE patch_run_id = sqlc.arg('patch_run_id') AND phase = sqlc.arg('phase')
  AND status IN ('pending', 'running') AND claimed_at IS NOT NULL;

-- name: FailUnclaimedPatchRuns :many
-- An agent fetches the scripts right after it starts a run. One that never does is too old to
-- know them, and it has ignored the whole run.
UPDATE patch_runs
SET status = 'failed', error_message = sqlc.arg('error_message')::text, completed_at = NOW(), updated_at = NOW()
WHERE patch_runs.status = 'running' AND NOT patch_runs.dry_run
  AND patch_runs.updated_at < NOW() - INTERVAL '5 minutes'
  AND EXISTS (SELECT 1 FROM patch_run_scripts s WHERE s.patch_run_id = patch_runs.id AND s.claimed_at IS NULL)
RETURNING id, host_id, (SELECT COALESCE(NULLIF(h.friendly_name, ''), h.hostname, '') FROM hosts h WHERE h.id = patch_runs.host_id)::text AS host_name;
