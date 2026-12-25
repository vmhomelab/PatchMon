CREATE TABLE IF NOT EXISTS hypervisors (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('proxmox', 'vsphere')),
    url TEXT NOT NULL,
    username TEXT NOT NULL,
    secret TEXT NOT NULL,
    cert_fingerprint TEXT NOT NULL DEFAULT '',
    last_checked_at TIMESTAMP(3),
    last_error TEXT,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS host_vms (
    host_id TEXT PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
    hypervisor_id TEXT NOT NULL REFERENCES hypervisors(id) ON DELETE CASCADE,
    vm_ref TEXT NOT NULL,
    vm_name TEXT NOT NULL,
    manual BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Outlives the run and the host, so that a snapshot is still deleted when they are gone.
CREATE TABLE IF NOT EXISTS vm_snapshots (
    id TEXT PRIMARY KEY,
    patch_run_id TEXT UNIQUE REFERENCES patch_runs(id) ON DELETE SET NULL,
    host_id TEXT REFERENCES hosts(id) ON DELETE SET NULL,
    host_name TEXT NOT NULL,
    hypervisor_id TEXT REFERENCES hypervisors(id) ON DELETE CASCADE,
    vm_ref TEXT NOT NULL DEFAULT '',
    vm_name TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('creating', 'ready', 'failed', 'deleting', 'deleted')),
    task_ref TEXT NOT NULL DEFAULT '',
    error_message TEXT,
    delete_after TIMESTAMP(3),
    next_attempt_at TIMESTAMP(3),
    completed_at TIMESTAMP(3),
    deleted_at TIMESTAMP(3),
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_vm_snapshots_delete_after ON vm_snapshots (delete_after) WHERE delete_after IS NOT NULL;

ALTER TABLE patch_runs
    ADD COLUMN IF NOT EXISTS snapshot_keep_days INTEGER,
    ADD COLUMN IF NOT EXISTS snapshot_required BOOLEAN NOT NULL DEFAULT true;

ALTER TABLE patch_schedules
    ADD COLUMN IF NOT EXISTS snapshot_keep_days INTEGER,
    ADD COLUMN IF NOT EXISTS snapshot_required BOOLEAN NOT NULL DEFAULT true;
