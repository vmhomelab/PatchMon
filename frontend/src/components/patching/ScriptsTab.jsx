import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Edit, Plus, SquareTerminal, Trash2 } from "lucide-react";
import { useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useConfirm } from "../../contexts/ConfirmContext";
import { useToast } from "../../contexts/ToastContext";
import { formatDate, formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import ScriptSetModal from "./ScriptSetModal";
import { useScriptSets } from "./ScriptSetSelect";

const platforms = (set) =>
	[set.has_unix && "Linux and FreeBSD", set.has_windows && "Windows"]
		.filter(Boolean)
		.join(", ");

const ScriptsTab = () => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const confirm = useConfirm();
	const { canRunScripts } = useAuth();
	const [editing, setEditing] = useState(null); // a set, or {} for a new one
	const { data: sets = [], isLoading, error } = useScriptSets();

	const remove = useMutation({
		mutationFn: (set) => patchingAPI.deleteScriptSet(set.id),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["patching-script-sets"] });
			toast.success("Scripts deleted");
		},
		onError: (err) => toast.error(formatError(err)),
	});
	const askDelete = async (set) => {
		const ok = await confirm({
			title: "Delete scripts",
			message: `Delete the scripts "${set.name}"? Runs that already exist keep them.`,
			confirmLabel: "Delete scripts",
		});
		if (ok) remove.mutate(set);
	};

	return (
		<div className="mt-4 space-y-4">
			<div className="flex flex-wrap items-start justify-between gap-3">
				<div className="text-sm text-secondary-600 dark:text-secondary-400 max-w-3xl space-y-1">
					<p>
						Scripts that run on a host before and after patching, for example a
						backup and a check of its services. Choose them when you patch a
						host or in a schedule.
					</p>
					<p>
						A host only runs them if its administrator has set{" "}
						<code>patch-scripts-enabled: true</code> under{" "}
						<code>integrations</code> in the agent's config.yml. This cannot be
						switched on from here.
					</p>
				</div>
				{canRunScripts() && (
					<button
						type="button"
						onClick={() => setEditing({})}
						className="btn-primary flex items-center gap-2"
					>
						<Plus className="h-4 w-4" />
						Create scripts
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
			{!isLoading && !error && sets.length === 0 && (
				<div className="card p-8 text-center text-secondary-500 dark:text-secondary-400">
					<SquareTerminal className="h-8 w-8 mx-auto mb-2" />
					No scripts yet.
				</div>
			)}
			{sets.map((set) => (
				<section
					key={set.id}
					aria-label={set.name}
					className="card p-4 flex flex-wrap items-center justify-between gap-3"
				>
					<div className="min-w-0">
						<h3 className="font-medium text-secondary-900 dark:text-white break-words">
							{set.name}
						</h3>
						<p className="text-sm text-secondary-500 dark:text-secondary-400">
							{platforms(set)}, changed {formatDate(set.updated_at)}
						</p>
					</div>
					{canRunScripts() && (
						<div className="flex items-center gap-2">
							<button
								type="button"
								onClick={() => setEditing(set)}
								aria-label={`Edit ${set.name}`}
								title="Edit"
								className="btn-outline p-2"
							>
								<Edit className="h-4 w-4" />
							</button>
							<button
								type="button"
								onClick={() => askDelete(set)}
								aria-label={`Delete ${set.name}`}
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
				<ScriptSetModal
					set={editing.id ? editing : null}
					onClose={() => setEditing(null)}
				/>
			)}
		</div>
	);
};

export default ScriptsTab;
