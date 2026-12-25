import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Edit, PackageX, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useConfirm } from "../../contexts/ConfirmContext";
import { useToast } from "../../contexts/ToastContext";
import { adminHostsAPI, formatError, hostGroupsAPI } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import { useExclusions } from "./ExcludedPackagesNotice";
import ExclusionModal from "./ExclusionModal";

const names = (ids, items) =>
	ids
		.map((id) => items.find((item) => item.id === id))
		.filter(Boolean)
		.map((item) => item.name || item.friendly_name || item.hostname);

const ExclusionsTab = () => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const confirm = useConfirm();
	const { canManagePatching } = useAuth();
	const [editing, setEditing] = useState(null); // a rule, or {} for a new one

	const { data: exclusions = [], isLoading, error } = useExclusions();
	const { data: hostGroups } = useQuery({
		queryKey: ["hostGroups"],
		queryFn: () => hostGroupsAPI.list().then((res) => res.data),
	});
	const { data: hostsData } = useQuery({
		queryKey: ["hosts-list", "all"],
		queryFn: () => adminHostsAPI.list({ all: true }).then((res) => res.data),
	});
	const hosts = hostsData?.data || [];
	// The form drops targets it does not know, so it must not open before they are loaded.
	const targetsLoaded = Boolean(hostGroups && hostsData);

	const remove = useMutation({
		mutationFn: (exclusion) => patchingAPI.deleteExclusion(exclusion.id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["patching-exclusions"] });
			toast.success("Exclusion deleted");
		},
		onError: (err) => toast.error(formatError(err)),
	});
	const askDelete = async (exclusion) => {
		const ok = await confirm({
			title: "Delete exclusion",
			message: `Delete the exclusion "${exclusion.name}"? The next patch run updates its packages again.`,
			confirmLabel: "Delete exclusion",
		});
		if (ok) remove.mutate(exclusion);
	};
	const targets = (exclusion) => {
		if (exclusion.all_hosts) return "All Linux hosts";
		if (!targetsLoaded) return "…";
		return (
			[
				...names(exclusion.host_group_ids, hostGroups),
				...names(exclusion.host_ids, hosts),
			].join(", ") || "No hosts, because they were deleted"
		);
	};

	return (
		<div className="mt-4 space-y-4">
			<div className="flex flex-wrap items-start justify-between gap-3">
				<div className="text-sm text-secondary-600 dark:text-secondary-400 max-w-3xl space-y-1">
					<p>
						Patch runs and schedules leave these Linux packages at their
						installed version. Updates that need a newer version of them are
						skipped too.
					</p>
					<p>
						The packages are still listed as outdated. To update one anyway,
						select it and confirm that in the patch wizard. Updates that someone
						starts on the host itself are not affected.
					</p>
				</div>
				{canManagePatching() && (
					<button
						type="button"
						onClick={() => setEditing({})}
						disabled={!targetsLoaded}
						className="btn-primary flex items-center gap-2"
					>
						<Plus className="h-4 w-4" />
						Create exclusion
					</button>
				)}
			</div>
			{error && (
				<p className="text-sm text-danger-600 dark:text-danger-400">
					{formatError(error)}
				</p>
			)}
			{isLoading && (
				<div className="card p-8 text-center text-secondary-500">
					Loading...
				</div>
			)}
			{!isLoading && !error && exclusions.length === 0 && (
				<div className="card p-8 text-center text-secondary-500 dark:text-secondary-400">
					<PackageX className="h-8 w-8 mx-auto mb-2" />
					No exclusions yet. All packages are updated.
				</div>
			)}
			{exclusions.map((exclusion) => (
				<section
					key={exclusion.id}
					aria-label={exclusion.name}
					className="card p-4 flex flex-wrap items-center justify-between gap-3"
				>
					<div className="min-w-0 space-y-1">
						<h3 className="font-medium text-secondary-900 dark:text-white break-words">
							{exclusion.name}
						</h3>
						<p className="flex flex-wrap gap-1">
							{exclusion.patterns.map((pattern) => (
								<code
									key={pattern}
									className="px-2 py-0.5 rounded text-xs bg-secondary-100 text-secondary-800 dark:bg-secondary-700 dark:text-white"
								>
									{pattern}
								</code>
							))}
						</p>
						<p className="text-sm text-secondary-500 dark:text-secondary-400 break-words">
							Applies to: {targets(exclusion)}
						</p>
					</div>
					{canManagePatching() && (
						<div className="flex items-center gap-2">
							<button
								type="button"
								onClick={() => setEditing(exclusion)}
								disabled={!targetsLoaded}
								aria-label={`Edit ${exclusion.name}`}
								title="Edit"
								className="btn-outline p-2"
							>
								<Edit className="h-4 w-4" />
							</button>
							<button
								type="button"
								onClick={() => askDelete(exclusion)}
								aria-label={`Delete ${exclusion.name}`}
								title="Delete"
								className="btn-outline p-2 text-danger-600 dark:text-danger-400"
							>
								<Trash2 className="h-4 w-4" />
							</button>
						</div>
					)}
				</section>
			))}
			{editing && (
				<ExclusionModal
					exclusion={editing.id ? editing : null}
					hosts={[...hosts].sort((a, b) =>
						(a.friendly_name || "").localeCompare(b.friendly_name || ""),
					)}
					hostGroups={hostGroups}
					onClose={() => setEditing(null)}
				/>
			)}
		</div>
	);
};

export default ExclusionsTab;
