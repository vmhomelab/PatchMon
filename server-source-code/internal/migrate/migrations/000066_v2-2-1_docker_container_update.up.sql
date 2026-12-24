ALTER TABLE host_commands
    ADD COLUMN IF NOT EXISTS container_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS container_name TEXT NOT NULL DEFAULT '';

ALTER TABLE host_commands DROP CONSTRAINT IF EXISTS host_commands_kind_check;
ALTER TABLE host_commands ADD CONSTRAINT host_commands_kind_check
    CHECK (kind IN ('powershell', 'reboot', 'uninstall_update', 'unblock_update', 'docker_update'));
