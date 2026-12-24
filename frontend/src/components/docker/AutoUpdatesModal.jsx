import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { dockerAPI, formatDate, formatError } from "../../utils/api";
import { describeResult, fromCron, toCron } from "../../utils/patchSchedule";
import ScheduleTimeFields, {
	Check,
	isTimeComplete,
} from "../patching/ScheduleTimeFields";
import ModalPortal from "../ui/ModalPortal";
import { AUTO_UPDATE_FAILED } from "./AutoUpdateToggle";

const textClass = "text-sm text-secondary-700 dark:text-white";

const LastRun = ({ data }) => {
	if (!data.last_run_at || !data.last_result) return null;
	return (
		<div className={textClass}>
			<p>
				Last time, {formatDate(data.last_run_at)}:{" "}
				{describeResult(data.last_result)}
			</p>
			{data.last_result.skipped?.length > 0 && (
				<ul className="mt-1 list-disc pl-5 text-xs text-secondary-500 dark:text-secondary-300">
					{data.last_result.skipped.map((s) => (
						<li key={`${s.host_name}/${s.container_name}`}>
							{s.container_name} on {s.host_name}: {s.reason}
						</li>
					))}
				</ul>
			)}
		</div>
	);
};

const AutoUpdatesForm = ({ data, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [form, setForm] = useState(() => ({
		...fromCron(data.cron_expr),
		removeOldImages: data.remove_old_images,
	}));
	const set = (change) => setForm((f) => ({ ...f, ...change }));
	const save = useMutation({
		mutationFn: () =>
			dockerAPI.saveAutoUpdates({
				cron_expr: toCron(form),
				remove_old_images: form.removeOldImages,
			}),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["docker", "auto-updates"] });
			toast.success("Automatic updates saved");
			onClose();
		},
		onError: (err) => toast.error(formatError(err)),
	});

	return (
		<form
			onSubmit={(e) => {
				e.preventDefault();
				save.mutate();
			}}
			className="space-y-5"
		>
			<p className={textClass}>
				Only containers that you switch on are updated automatically. Use the
				Auto switch next to a container for that. If a new version does not come
				up, the previous one is restored and that version is not tried again.
			</p>
			<ScheduleTimeFields form={form} onChange={set} />
			<Check
				label="Delete replaced images"
				hint="Only the image that the update replaced, and only when no container uses it and it has no other tag."
				checked={form.removeOldImages}
				onChange={(e) => set({ removeOldImages: e.target.checked })}
			/>
			<div>
				<h4 className="text-sm font-medium text-secondary-900 dark:text-white mb-1">
					Switched on ({data.containers.length})
				</h4>
				{data.containers.length === 0 ? (
					<p className="text-sm text-secondary-500 dark:text-secondary-300">
						No container is updated automatically.
					</p>
				) : (
					<ul className="max-h-48 overflow-y-auto divide-y divide-secondary-200 dark:divide-secondary-600">
						{data.containers.map((c) => (
							<li key={c.id} className={`${textClass} py-1.5`}>
								<span className="font-medium">{c.name}</span> on {c.host_name}
								{c.failed && (
									<span className="block text-xs text-warning-700 dark:text-warning-300">
										{AUTO_UPDATE_FAILED}
									</span>
								)}
							</li>
						))}
					</ul>
				)}
			</div>
			<LastRun data={data} />
			<div className="flex justify-end gap-3">
				<button type="button" onClick={onClose} className="btn-outline">
					Cancel
				</button>
				<button
					type="submit"
					className="btn-primary"
					disabled={!isTimeComplete(form) || save.isPending}
				>
					Save
				</button>
			</div>
		</form>
	);
};

/** When automatic container updates run, for which containers, and how it went last time. */
const AutoUpdatesModal = ({ onClose }) => {
	const { data, error } = useQuery({
		queryKey: ["docker", "auto-updates"],
		queryFn: dockerAPI.getAutoUpdates,
	});
	return (
		<ModalPortal>
			<div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-[120] p-4">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="auto-updates-title"
					className="bg-white dark:bg-secondary-800 rounded-lg p-6 w-full max-w-2xl max-h-full overflow-y-auto"
				>
					<h3
						id="auto-updates-title"
						className="text-lg font-semibold text-secondary-900 dark:text-white mb-4"
					>
						Automatic container updates
					</h3>
					{data ? (
						<AutoUpdatesForm data={data} onClose={onClose} />
					) : (
						<div className="flex items-center justify-between gap-3">
							{error ? (
								<p className="text-sm text-danger-600 dark:text-danger-400">
									{formatError(error)}
								</p>
							) : (
								<RefreshCw className="h-5 w-5 animate-spin text-primary-600" />
							)}
							<button type="button" onClick={onClose} className="btn-outline">
								Close
							</button>
						</div>
					)}
				</div>
			</div>
		</ModalPortal>
	);
};

export default AutoUpdatesModal;
