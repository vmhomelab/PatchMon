DROP TABLE IF EXISTS patch_run_scripts;
ALTER TABLE patch_schedules DROP COLUMN IF EXISTS script_set_id;
DROP TABLE IF EXISTS patch_script_sets;
