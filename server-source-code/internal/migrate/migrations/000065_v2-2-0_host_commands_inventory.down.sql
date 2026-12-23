DROP TABLE IF EXISTS host_blocked_updates;
DROP TABLE IF EXISTS host_commands;
ALTER TABLE role_permissions DROP COLUMN IF EXISTS can_run_scripts;
ALTER TABLE host_packages
    DROP COLUMN IF EXISTS publisher,
    DROP COLUMN IF EXISTS installed_at;
