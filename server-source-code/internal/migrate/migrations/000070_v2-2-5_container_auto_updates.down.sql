DELETE FROM alert_config WHERE alert_type = 'container_auto_update_failed';

DROP TABLE IF EXISTS container_auto_updates;
DROP TABLE IF EXISTS container_auto_update_settings;

DELETE FROM host_commands WHERE kind = 'docker_auto_update';

ALTER TABLE host_commands DROP CONSTRAINT IF EXISTS host_commands_kind_check;
ALTER TABLE host_commands ADD CONSTRAINT host_commands_kind_check
    CHECK (kind IN ('powershell', 'reboot', 'uninstall_update', 'unblock_update', 'docker_update'));

ALTER TABLE host_commands
    DROP COLUMN IF EXISTS skip_image_id,
    DROP COLUMN IF EXISTS remove_old_image;
