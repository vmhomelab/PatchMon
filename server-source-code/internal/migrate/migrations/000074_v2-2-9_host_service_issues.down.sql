DELETE FROM notification_routes WHERE id = 'internal-services-down';
DELETE FROM alert_config WHERE alert_type IN ('host_services_down', 'host_services_recovered');
DROP TABLE IF EXISTS host_service_issues;
