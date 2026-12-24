import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowUpCircle } from "lucide-react";
import { useEffect, useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { useHostCommand } from "../../hooks/useHostCommand";
import { formatError } from "../../utils/api";
import { hostCommandsAPI, isCommandActive } from "../../utils/hostCommandsApi";
import { CommandOutput } from "../host/CommandHistory";
import CommandStatusBadge from "../host/CommandStatusBadge";
import { Check } from "../patching/ScheduleTimeFields";
import ModalPortal from "../ui/ModalPortal";

const UPDATABLE = ["update_available", "recreate_needed"];

export const isUpdatable = (container) =>
	UPDATABLE.includes(container.update_status);

export const RemoveOldImageCheck = ({ checked, onChange }) => (
	<Check
		label="Delete the replaced image"
		hint="Only after a successful update, and only when no container uses it and it has no other tag."
		checked={checked}
		onChange={(e) => onChange(e.target.checked)}
	/>
);

/** Shown only when an update is known and the role may install it. */
export const UpdateContainerButton = ({
	container,
	onClick,
	className = "text-primary-600 hover:text-primary-900 dark:text-primary-400 dark:hover:text-primary-300 inline-flex items-center gap-1 text-sm",
}) => {
	const { canManageDocker } = useAuth();
	if (!isUpdatable(container) || !canManageDocker()) {
		return null;
	}
	return (
		<button
			type="button"
			onClick={() => onClick(container)}
			className={className}
			title={`Update ${container.name}`}
		>
			<ArrowUpCircle className="h-4 w-4" />
			Update
		</button>
	);
};

/**
 * Confirms a container update, then follows it. The container gets a new ID on the way, so
 * render this where it stays mounted when the container's row or page goes away.
 * `onClose` receives whether the update has ended.
 */
const UpdateContainerModal = ({ container, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [commandId, setCommandId] = useState(null);
	const [removeOld, setRemoveOld] = useState(true);
	const { data: command } = useHostCommand(container.host_id, commandId);
	const ended = Boolean(command) && !isCommandActive(command);
	const image = `${container.image_name}:${container.image_tag}`;

	const update = useMutation({
		mutationFn: () =>
			hostCommandsAPI.updateContainers([container.id], removeOld),
		onSuccess: (result) => {
			setCommandId(result.commands[0].id);
			queryClient.invalidateQueries({
				queryKey: ["host-commands", container.host_id],
			});
		},
		onError: (err) => toast.error(formatError(err)),
	});

	useEffect(() => {
		if (ended) queryClient.invalidateQueries({ queryKey: ["docker"] });
	}, [ended, queryClient]);

	return (
		<ModalPortal>
			<div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-[120] p-4">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="update-container-title"
					className="bg-white dark:bg-secondary-800 rounded-lg p-6 w-full max-w-2xl max-h-full overflow-y-auto"
				>
					<div className="flex flex-wrap items-center gap-3 mb-4">
						<h3
							id="update-container-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white break-all"
						>
							{commandId
								? `Updating ${container.name}`
								: `Update ${container.name}?`}
						</h3>
						{command && <CommandStatusBadge status={command.status} />}
					</div>

					{commandId ? (
						<div className="mb-6 space-y-3">
							<CommandOutput commandId={commandId} hostId={container.host_id} />
							{!ended && (
								<p className="text-xs text-secondary-500 dark:text-secondary-300">
									The update continues if you close this window. You find the
									result on the Docker page of the host.
								</p>
							)}
						</div>
					) : (
						<div className="space-y-3 mb-6 text-sm text-secondary-700 dark:text-white">
							<p>
								The agent pulls the newest image for{" "}
								<code className="break-all">{image}</code> and recreates the
								container with the same settings, volumes and networks. It is
								unavailable for a short time. Containers that share its network
								are recreated with it.
							</p>
							<p>
								If the new container does not start or fails its health check,
								the previous one is restored. Changes the new version already
								made to your data are not undone, so back up databases first.
							</p>
							<RemoveOldImageCheck
								checked={removeOld}
								onChange={setRemoveOld}
							/>
						</div>
					)}

					<div className="flex justify-end gap-3">
						<button
							type="button"
							onClick={() => onClose(ended)}
							className="btn-outline"
							disabled={update.isPending}
						>
							{commandId ? "Close" : "Cancel"}
						</button>
						{!commandId && (
							<button
								type="button"
								onClick={() => update.mutate()}
								className="btn-primary disabled:opacity-50 disabled:cursor-not-allowed"
								disabled={update.isPending}
							>
								{update.isPending ? "Starting..." : "Update container"}
							</button>
						)}
					</div>
				</div>
			</div>
		</ModalPortal>
	);
};

/**
 * Holds the update dialog for a page and hands `children` the function that opens it, so
 * the dialog survives when the page switches to a loading or an error view.
 */
export const ContainerUpdateScope = ({ onClosed, children }) => {
	const [target, setTarget] = useState(null);
	return (
		<>
			{children(setTarget)}
			{target && (
				<UpdateContainerModal
					container={target}
					onClose={(ended) => {
						setTarget(null);
						onClosed?.(target, ended);
					}}
				/>
			)}
		</>
	);
};

export default UpdateContainerModal;
