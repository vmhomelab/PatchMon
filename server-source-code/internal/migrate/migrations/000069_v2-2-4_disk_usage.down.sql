DELETE FROM notification_routes WHERE id = 'internal-disk-usage';
DELETE FROM alert_config WHERE alert_type IN ('host_disk_usage_exceeded', 'host_disk_usage_resolved');
ALTER TABLE hosts DROP COLUMN IF EXISTS disk_used_percent;
