ALTER TABLE hosts ADD COLUMN IF NOT EXISTS disk_used_percent DOUBLE PRECISION;

INSERT INTO alert_config (id, alert_type, is_enabled, default_severity, auto_assign_enabled, notification_enabled, metadata, category, check_interval_minutes, updated_at)
VALUES
    (gen_random_uuid()::TEXT, 'host_disk_usage_exceeded', true, 'warning', false, true, '{"threshold": 90}', 'host', 30, NOW()),
    (gen_random_uuid()::TEXT, 'host_disk_usage_resolved', true, 'informational', false, true, NULL, 'host', NULL, NOW())
ON CONFLICT (alert_type) DO NOTHING;

-- Show the warning in Reporting out of the box, as migration 000023 does for host_down.
INSERT INTO notification_routes (id, destination_id, event_types, min_severity, host_group_ids, host_ids, match_rules, enabled, created_at, updated_at)
SELECT 'internal-disk-usage', 'internal-alerts', '["host_disk_usage_exceeded"]'::jsonb, 'informational', '[]'::jsonb, '[]'::jsonb, NULL, true, NOW(), NOW()
WHERE EXISTS (SELECT 1 FROM notification_destinations WHERE id = 'internal-alerts')
ON CONFLICT (id) DO NOTHING;
