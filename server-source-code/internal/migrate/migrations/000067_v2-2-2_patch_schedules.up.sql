CREATE TABLE IF NOT EXISTS patch_schedules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT true,
    cron_expr TEXT NOT NULL,
    timezone TEXT NOT NULL,
    host_ids TEXT[] NOT NULL DEFAULT '{}',
    host_group_ids TEXT[] NOT NULL DEFAULT '{}',
    security_only BOOLEAN NOT NULL DEFAULT false,
    include_apps BOOLEAN NOT NULL DEFAULT true,
    reboot_if_needed BOOLEAN NOT NULL DEFAULT false,
    start_window_minutes INTEGER NOT NULL DEFAULT 120,
    next_run_at TIMESTAMP(3) NOT NULL,
    last_run_at TIMESTAMP(3),
    last_result JSONB,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE patch_runs
    ADD COLUMN IF NOT EXISTS schedule_name TEXT,
    ADD COLUMN IF NOT EXISTS start_before TIMESTAMP(3),
    ADD COLUMN IF NOT EXISTS reboot_if_needed BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX IF NOT EXISTS idx_patch_runs_reboot_if_needed ON patch_runs (completed_at) WHERE reboot_if_needed;
