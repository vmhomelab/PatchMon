ALTER TABLE host_commands
    ADD COLUMN IF NOT EXISTS remove_old_image BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS skip_image_id TEXT NOT NULL DEFAULT '';

ALTER TABLE host_commands DROP CONSTRAINT IF EXISTS host_commands_kind_check;
ALTER TABLE host_commands ADD CONSTRAINT host_commands_kind_check
    CHECK (kind IN ('powershell', 'reboot', 'uninstall_update', 'unblock_update', 'docker_update', 'docker_auto_update'));

CREATE TABLE IF NOT EXISTS container_auto_update_settings (
    id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    cron_expr TEXT NOT NULL DEFAULT '0 4 * * *',
    timezone TEXT NOT NULL DEFAULT '',
    remove_old_images BOOLEAN NOT NULL DEFAULT true,
    next_run_at TIMESTAMP(3),
    last_run_at TIMESTAMP(3),
    last_result JSONB
);
INSERT INTO container_auto_update_settings (id) VALUES (true) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS container_auto_updates (
    host_id TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    container_name TEXT NOT NULL,
    failed_image_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (host_id, container_name)
);

INSERT INTO alert_config (id, alert_type, is_enabled, default_severity, auto_assign_enabled, notification_enabled, category, updated_at)
VALUES (gen_random_uuid()::TEXT, 'container_auto_update_failed', true, 'error', false, true, 'docker', NOW())
ON CONFLICT (alert_type) DO NOTHING;
