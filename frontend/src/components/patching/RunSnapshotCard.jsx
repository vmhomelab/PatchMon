import { Camera } from "lucide-react";
import { formatDate } from "../../utils/api";

const ENDED = ["completed", "failed", "cancelled", "timed_out"];

const describe = (snapshot, run) => {
	switch (snapshot.status) {
		case "pending":
			if (run.dry_run || run.status === "pending_approval") {
				return "The snapshot is taken when the run is approved.";
			}
			return ENDED.includes(run.status)
				? "No snapshot was taken."
				: "The snapshot is taken before patching starts.";
		case "creating":
			return "The snapshot is being created. Patching starts afterwards.";
		case "ready":
			return `Patchhaven deletes the snapshot after ${formatDate(snapshot.delete_after)}.`;
		case "deleting":
			return "The snapshot is being deleted.";
		case "deleted":
			return `The snapshot was deleted on ${formatDate(snapshot.deleted_at)}.`;
		default:
			return snapshot.required
				? "No snapshot could be taken."
				: "No snapshot could be taken. The host was patched without one, as chosen.";
	}
};

// Shows the VM snapshot that belongs to a patch run.
const RunSnapshotCard = ({ run }) => {
	const snapshot = run.snapshot;
	if (!snapshot) return null;
	return (
		<section className="card p-4 sm:p-6 space-y-2">
			<h3 className="flex items-center gap-2 text-lg font-medium text-secondary-900 dark:text-white">
				<Camera className="h-5 w-5" />
				Snapshot before patching
			</h3>
			<p className="text-sm text-secondary-700 dark:text-secondary-200">
				{describe(snapshot, run)}
			</p>
			{snapshot.name && (
				<p className="text-sm text-secondary-700 dark:text-secondary-200 break-words">
					<code>{snapshot.name}</code> on VM {snapshot.vm_name}
				</p>
			)}
			{snapshot.error_message && (
				<p className="text-sm text-danger-700 dark:text-danger-300 break-words">
					{snapshot.error_message}
				</p>
			)}
		</section>
	);
};

export default RunSnapshotCard;
