ALTER TABLE patch_schedules DROP COLUMN IF EXISTS snapshot_required, DROP COLUMN IF EXISTS snapshot_keep_days;
ALTER TABLE patch_runs DROP COLUMN IF EXISTS snapshot_required, DROP COLUMN IF EXISTS snapshot_keep_days;
DROP TABLE IF EXISTS vm_snapshots;
DROP TABLE IF EXISTS host_vms;
DROP TABLE IF EXISTS hypervisors;
