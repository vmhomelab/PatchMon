-- Services that ran before a patch run or restart and do not run now.
CREATE TABLE IF NOT EXISTS host_service_issues (
    host_id TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    trigger TEXT NOT NULL,
    patch_run_id TEXT REFERENCES patch_runs(id) ON DELETE SET NULL,
    detected_at TIMESTAMP(3) NOT NULL,
    notified_at TIMESTAMP(3),
    dismissed_at TIMESTAMP(3),
    PRIMARY KEY (host_id, name)
);
CREATE INDEX IF NOT EXISTS host_service_issues_patch_run_id_idx ON host_service_issues (patch_run_id);

INSERT INTO alert_config (id, alert_type, is_enabled, default_severity, auto_assign_enabled, notification_enabled, category, updated_at)
VALUES
    (gen_random_uuid()::TEXT, 'host_services_down', true, 'error', false, true, 'host', NOW()),
    (gen_random_uuid()::TEXT, 'host_services_recovered', true, 'informational', false, true, 'host', NOW())
ON CONFLICT (alert_type) DO NOTHING;

-- Show the warning in Reporting out of the box, as migration 000069 does for disk space.
INSERT INTO notification_routes (id, destination_id, event_types, min_severity, host_group_ids, host_ids, match_rules, enabled, created_at, updated_at)
SELECT 'internal-services-down', 'internal-alerts', '["host_services_down"]'::jsonb, 'informational', '[]'::jsonb, '[]'::jsonb, NULL, true, NOW(), NOW()
WHERE EXISTS (SELECT 1 FROM notification_destinations WHERE id = 'internal-alerts')
ON CONFLICT (id) DO NOTHING;
