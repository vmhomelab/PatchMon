CREATE TABLE IF NOT EXISTS patch_script_sets (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    unix_before TEXT NOT NULL DEFAULT '',
    unix_after TEXT NOT NULL DEFAULT '',
    windows_before TEXT NOT NULL DEFAULT '',
    windows_after TEXT NOT NULL DEFAULT '',
    timeout_seconds INTEGER NOT NULL,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE patch_schedules ADD COLUMN IF NOT EXISTS script_set_id TEXT REFERENCES patch_script_sets(id) ON DELETE RESTRICT;

CREATE TABLE IF NOT EXISTS patch_run_scripts (
    patch_run_id TEXT NOT NULL REFERENCES patch_runs(id) ON DELETE CASCADE,
    phase TEXT NOT NULL CHECK (phase IN ('before', 'after')),
    set_name TEXT NOT NULL,
    script TEXT NOT NULL,
    timeout_seconds INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'completed', 'failed', 'cancelled')),
    output TEXT NOT NULL DEFAULT '',
    exit_code BIGINT,
    error_message TEXT,
    claimed_at TIMESTAMP(3),
    started_at TIMESTAMP(3),
    completed_at TIMESTAMP(3),
    PRIMARY KEY (patch_run_id, phase)
);
