CREATE TABLE IF NOT EXISTS package_exclusions (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    patterns TEXT[] NOT NULL,
    all_hosts BOOLEAN NOT NULL DEFAULT false,
    host_ids TEXT[] NOT NULL DEFAULT '{}',
    host_group_ids TEXT[] NOT NULL DEFAULT '{}',
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE patch_runs
    ADD COLUMN IF NOT EXISTS excluded_packages TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS include_excluded BOOLEAN NOT NULL DEFAULT false;
