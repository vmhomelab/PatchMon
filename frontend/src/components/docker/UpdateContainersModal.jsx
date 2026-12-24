import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Layers } from "lucide-react";
import { useEffect, useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { hostCommandsAPI, isCommandActive } from "../../utils/hostCommandsApi";
import CommandHistory from "../host/CommandHistory";
import { Check, toggle } from "../patching/ScheduleTimeFields";
import ModalPortal from "../ui/ModalPortal";
import { isUpdatable, RemoveOldImageCheck } from "./UpdateContainer";

const MAX_CONTAINERS = 100;
const POLL_MS = 2000;

const UpdateContainersModal = ({ containers, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	// The list behind the dialog changes while containers are replaced.
	const [offered] = useState(containers);
	const [selected, setSelected] = useState([]);
	const [removeOld, setRemoveOld] = useState(true);
	const [result, setResult] = useState(null);
	const [openId, setOpenId] = useState(null);
	const allSelected = selected.length === offered.length;

	const update = useMutation({
		mutationFn: () => hostCommandsAPI.updateContainers(selected, removeOld),
		onSuccess: setResult,
		onError: (err) => toast.error(formatError(err)),
	});

	const ids = (result?.commands || []).map((c) => c.id);
	const mine = (data) =>
		(data?.commands || []).filter((c) => ids.includes(c.id));
	const { data } = useQuery({
		queryKey: ["host-commands", "", "batch", ids[0]],
		queryFn: () => hostCommandsAPI.list("", 200),
		enabled: ids.length > 0,
		refetchInterval: (query) =>
			!query.state.data || mine(query.state.data).some(isCommandActive)
				? POLL_MS
				: false,
	});
	const commands = mine(data);
	const done = commands.filter((c) => !isCommandActive(c)).length;
	const ended = Boolean(data) && done === commands.length;

	useEffect(() => {
		if (ended) queryClient.invalidateQueries({ queryKey: ["docker"] });
	}, [ended, queryClient]);

	return (
		<ModalPortal>
			<div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-[120] p-4">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="update-containers-title"
					className="bg-white dark:bg-secondary-800 rounded-lg p-6 w-full max-w-2xl max-h-full overflow-y-auto space-y-4"
				>
					<h3
						id="update-containers-title"
						className="text-lg font-semibold text-secondary-900 dark:text-white"
					>
						Update containers
					</h3>

					{result ? (
						<>
							<CommandHistory
								title={`${done} of ${ids.length} finished`}
								commands={commands}
								openId={openId}
								setOpenId={setOpenId}
								hostNames
							/>
							{result.rejected.length > 0 && (
								<div className="text-sm text-warning-800 dark:text-warning-200">
									<p>Not started:</p>
									<ul className="list-disc pl-5">
										{result.rejected.map((r) => (
											<li key={`${r.host_id}/${r.container_name}`}>
												{r.container_name
													? `${r.container_name} on ${r.host_name || r.host_id}: ${r.reason}`
													: r.reason}
											</li>
										))}
									</ul>
								</div>
							)}
							{!ended && (
								<p className="text-xs text-secondary-500 dark:text-secondary-300">
									Each host replaces one container at a time. The updates
									continue if you close this window. You find the results on the
									Docker page of each host.
								</p>
							)}
						</>
					) : (
						<>
							<div className="rounded border border-secondary-300 dark:border-secondary-600 p-3 space-y-2">
								<Check
									label={`Select all (${offered.length})`}
									checked={allSelected}
									onChange={() =>
										setSelected(allSelected ? [] : offered.map((c) => c.id))
									}
								/>
								<div className="max-h-64 overflow-y-auto space-y-2 border-t border-secondary-200 dark:border-secondary-600 pt-2">
									{offered.map((c) => (
										<Check
											key={c.id}
											label={c.name}
											hint={[
												`${c.image_name}:${c.image_tag}`,
												c.host?.friendly_name || c.host?.hostname,
											]
												.filter(Boolean)
												.join(" on ")}
											checked={selected.includes(c.id)}
											onChange={() => setSelected(toggle(selected, c.id))}
										/>
									))}
								</div>
							</div>
							<RemoveOldImageCheck
								checked={removeOld}
								onChange={setRemoveOld}
							/>
							<p className="text-sm text-secondary-700 dark:text-white">
								Each container is unavailable for a short time. If a new one
								does not come up, its previous version is restored. Changes a
								new version already made to your data are not undone, so back up
								databases first.
							</p>
							{selected.length > MAX_CONTAINERS && (
								<p className="text-sm text-danger-600 dark:text-danger-400">
									Select at most {MAX_CONTAINERS} containers at a time.
								</p>
							)}
						</>
					)}

					<div className="flex justify-end gap-3">
						<button
							type="button"
							onClick={onClose}
							className="btn-outline"
							disabled={update.isPending}
						>
							{result ? "Close" : "Cancel"}
						</button>
						{!result && (
							<button
								type="button"
								onClick={() => update.mutate()}
								className="btn-primary disabled:opacity-50 disabled:cursor-not-allowed"
								disabled={
									update.isPending ||
									selected.length === 0 ||
									selected.length > MAX_CONTAINERS
								}
							>
								{update.isPending
									? "Starting..."
									: `Update ${selected.length} container${selected.length === 1 ? "" : "s"}`}
							</button>
						)}
					</div>
				</div>
			</div>
		</ModalPortal>
	);
};

/** Opens the dialog for all listed containers with a known update. Hidden without any. */
const UpdateContainersButton = ({ containers }) => {
	const { canManageDocker } = useAuth();
	const [open, setOpen] = useState(false);
	const updatable = containers.filter(isUpdatable);
	return (
		<>
			{updatable.length > 0 && canManageDocker() && (
				<button
					type="button"
					onClick={() => setOpen(true)}
					className="btn-primary inline-flex items-center justify-center gap-2 whitespace-nowrap"
				>
					<Layers className="h-4 w-4" />
					Update several ({updatable.length})
				</button>
			)}
			{open && (
				<UpdateContainersModal
					containers={updatable}
					onClose={() => setOpen(false)}
				/>
			)}
		</>
	);
};

export default UpdateContainersButton;
