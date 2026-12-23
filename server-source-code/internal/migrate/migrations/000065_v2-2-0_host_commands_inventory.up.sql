ALTER TABLE host_packages
    ADD COLUMN IF NOT EXISTS installed_at TIMESTAMP(3),
    ADD COLUMN IF NOT EXISTS publisher TEXT;

ALTER TABLE role_permissions ADD COLUMN IF NOT EXISTS can_run_scripts BOOLEAN NOT NULL DEFAULT false;

UPDATE role_permissions SET can_run_scripts = true WHERE role IN ('superadmin', 'admin');

CREATE TABLE IF NOT EXISTS host_commands (
    id TEXT PRIMARY KEY,
    host_id TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('powershell', 'reboot', 'uninstall_update', 'unblock_update')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'completed', 'failed', 'cancelled')),
    script TEXT NOT NULL DEFAULT '',
    kb TEXT NOT NULL DEFAULT '',
    block_reinstall BOOLEAN NOT NULL DEFAULT false,
    timeout_seconds INTEGER NOT NULL,
    delay_seconds INTEGER NOT NULL DEFAULT 0,
    output TEXT NOT NULL DEFAULT '',
    exit_code BIGINT,
    error_message TEXT,
    reboot_required BOOLEAN,
    triggered_by_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMP(3),
    completed_at TIMESTAMP(3)
);

CREATE INDEX IF NOT EXISTS idx_host_commands_host_created ON host_commands (host_id, created_at DESC);

CREATE TABLE IF NOT EXISTS host_blocked_updates (
    host_id TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    kb TEXT NOT NULL,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (host_id, kb)
);
