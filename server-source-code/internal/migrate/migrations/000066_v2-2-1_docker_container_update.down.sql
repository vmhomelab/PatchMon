DELETE FROM host_commands WHERE kind = 'docker_update';

ALTER TABLE host_commands DROP CONSTRAINT IF EXISTS host_commands_kind_check;
ALTER TABLE host_commands ADD CONSTRAINT host_commands_kind_check
    CHECK (kind IN ('powershell', 'reboot', 'uninstall_update', 'unblock_update'));

ALTER TABLE host_commands
    DROP COLUMN IF EXISTS container_name,
    DROP COLUMN IF EXISTS container_id;
