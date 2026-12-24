DROP INDEX IF EXISTS idx_patch_runs_reboot_if_needed;
ALTER TABLE patch_runs
    DROP COLUMN IF EXISTS reboot_if_needed,
    DROP COLUMN IF EXISTS start_before,
    DROP COLUMN IF EXISTS schedule_name;
DROP TABLE IF EXISTS patch_schedules;
