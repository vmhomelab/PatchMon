-- name: GetHostAgentOptions :one
SELECT * FROM host_agent_options WHERE host_id = $1;

-- name: UpsertHostAgentOptions :exec
INSERT INTO host_agent_options (host_id, options, reported_at) VALUES ($1, $2, clock_timestamp())
ON CONFLICT (host_id) DO UPDATE SET options = EXCLUDED.options, reported_at = EXCLUDED.reported_at;
