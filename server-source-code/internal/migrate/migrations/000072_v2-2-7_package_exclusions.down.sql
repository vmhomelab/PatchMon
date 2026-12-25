ALTER TABLE patch_runs
    DROP COLUMN IF EXISTS include_excluded,
    DROP COLUMN IF EXISTS excluded_packages;
DROP TABLE IF EXISTS package_exclusions;
