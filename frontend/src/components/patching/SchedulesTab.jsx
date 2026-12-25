import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarClock, Edit, Play, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useConfirm } from "../../contexts/ConfirmContext";
import { useToast } from "../../contexts/ToastContext";
import {
	adminHostsAPI,
	formatDate,
	formatError,
	hostGroupsAPI,
} from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import { describeCron, describeResult } from "../../utils/patchSchedule";
import ScheduleModal from "./ScheduleModal";
import { useScriptSets } from "./ScriptSetSelect";
import { daysLabel } from "./SnapshotFields";

const plural = (count, word) => `${count} ${word}${count === 1 ? "" : "s"}`;

const targetSummary = (schedule) =>
	[
		schedule.host_group_ids.length > 0 &&
			plural(schedule.host_group_ids.length, "group"),
		schedule.host_ids.length > 0 && plural(schedule.host_ids.length, "host"),
	]
		.filter(Boolean)
		.join(", ");

const Fact = ({ label, children }) => (
	<div className="min-w-0">
		<dt className="text-xs text-secondary-500 dark:text-secondary-400">
			{label}
		</dt>
		<dd className="text-sm text-secondary-900 dark:text-white break-words">
			{children}
		</dd>
	</div>
);

const SchedulesTab = () => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const confirm = useConfirm();
	const { canManagePatching, canManageHosts, canRunScripts } = useAuth();
	const [editing, setEditing] = useState(null); // a schedule, or {} for a new one

	const {
		data: schedules = [],
		isLoading,
		error,
	} = useQuery({
		queryKey: ["patching-schedules"],
		queryFn: patchingAPI.getSchedules,
		refetchInterval: 30 * 1000,
	});
	const { data: hostGroups } = useQuery({
		queryKey: ["hostGroups"],
		queryFn: () => hostGroupsAPI.list().then((res) => res.data),
	});
	const { data: hostsData } = useQuery({
		queryKey: ["hosts-list", "all"],
		queryFn: () => adminHostsAPI.list({ all: true }).then((res) => res.data),
	});
	const { data: scriptSets = [] } = useScriptSets(
		schedules.some((s) => s.script_set_id),
	);
	const scriptsName = (schedule) =>
		scriptSets.find((s) => s.id === schedule.script_set_id)?.name;
	// The form drops targets it does not know, so it must not open before they are loaded.
	const targetsLoaded = Boolean(hostGroups && hostsData);

	const refresh = () =>
		queryClient.invalidateQueries({ queryKey: ["patching-schedules"] });
	const onError = (err) => toast.error(formatError(err));
	const run = useMutation({
		mutationFn: (schedule) => patchingAPI.runSchedule(schedule.id),
		onSuccess: () => {
			refresh();
			toast.success("The schedule starts within a minute");
		},
		onError,
	});
	const remove = useMutation({
		mutationFn: (schedule) => patchingAPI.deleteSchedule(schedule.id),
		onSuccess: () => {
			refresh();
			toast.success("Schedule deleted");
		},
		onError,
	});

	const askRun = async (schedule) => {
		const ok = await confirm({
			title: "Run schedule now",
			message: `Install updates now on the hosts of "${schedule.name}"?${
				schedule.script_set_id
					? " The scripts of the schedule run on them before and after."
					: ""
			}${
				schedule.reboot_if_needed
					? " Hosts that need it are restarted afterwards."
					: ""
			}`,
			confirmLabel: "Run now",
		});
		if (ok) run.mutate(schedule);
	};
	const askDelete = async (schedule) => {
		const ok = await confirm({
			title: "Delete schedule",
			message: `Delete the schedule "${schedule.name}"? Runs that have already started continue.`,
			confirmLabel: "Delete schedule",
		});
		if (ok) remove.mutate(schedule);
	};

	return (
		<div className="mt-4 space-y-4">
			<div className="flex flex-wrap items-center justify-between gap-3">
				<p className="text-sm text-secondary-600 dark:text-secondary-400">
					A schedule installs updates regularly and without approval on the
					hosts you choose.
				</p>
				{canManagePatching() && (
					<button
						type="button"
						onClick={() => setEditing({})}
						disabled={!targetsLoaded}
						className="btn-primary flex items-center gap-2"
					>
						<Plus className="h-4 w-4" />
						Create schedule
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
			{!isLoading && !error && schedules.length === 0 && (
				<div className="card p-8 text-center text-secondary-500 dark:text-secondary-400">
					<CalendarClock className="h-8 w-8 mx-auto mb-2" />
					No schedules yet. Create one to patch hosts regularly.
				</div>
			)}
			{schedules.map((schedule) => {
				const skipped = schedule.last_result?.skipped || [];
				return (
					<section
						key={schedule.id}
						aria-label={schedule.name}
						className="card p-4 space-y-3"
					>
						<div className="flex flex-wrap items-center justify-between gap-3">
							<h3 className="font-medium text-secondary-900 dark:text-white break-words min-w-0">
								{schedule.name}
								{!schedule.enabled && (
									<span className="ml-2 px-2 py-0.5 rounded text-xs font-medium bg-secondary-200 text-secondary-700 dark:bg-secondary-600 dark:text-white">
										Off
									</span>
								)}
							</h3>
							{canManagePatching() && (
								<div className="flex items-center gap-2">
									<button
										type="button"
										onClick={() => askRun(schedule)}
										disabled={
											!schedule.enabled ||
											run.isPending ||
											(schedule.reboot_if_needed && !canManageHosts()) ||
											(schedule.script_set_id && !canRunScripts())
										}
										className="btn-outline flex items-center gap-2 text-sm disabled:opacity-50 disabled:cursor-not-allowed"
									>
										<Play className="h-4 w-4" />
										Run now
									</button>
									<button
										type="button"
										onClick={() => setEditing(schedule)}
										disabled={!targetsLoaded}
										aria-label={`Edit ${schedule.name}`}
										title="Edit"
										className="btn-outline p-2"
									>
										<Edit className="h-4 w-4" />
									</button>
									<button
										type="button"
										onClick={() => askDelete(schedule)}
										aria-label={`Delete ${schedule.name}`}
										title="Delete"
										className="btn-outline p-2 text-danger-600 dark:text-danger-400"
									>
										<Trash2 className="h-4 w-4" />
									</button>
								</div>
							)}
						</div>
						<dl className="grid grid-cols-2 lg:grid-cols-5 gap-3">
							<Fact label="When">{describeCron(schedule.cron_expr)}</Fact>
							<Fact label="Applies to">{targetSummary(schedule)}</Fact>
							<Fact label="Installs">
								{schedule.security_only ? "Security updates" : "All updates"}
								{schedule.reboot_if_needed && ", restarts if needed"}
								{schedule.snapshot_keep_days && (
									<span className="block text-xs text-secondary-500 dark:text-secondary-400">
										Snapshot before, kept for{" "}
										{daysLabel(schedule.snapshot_keep_days)}
									</span>
								)}
								{schedule.script_set_id && (
									<span className="block text-xs text-secondary-500 dark:text-secondary-400">
										Scripts: {scriptsName(schedule) || "…"}
									</span>
								)}
							</Fact>
							<Fact label="Next run">
								{schedule.enabled
									? formatDate(schedule.next_run_at, schedule.timezone)
									: "–"}
							</Fact>
							<Fact label="Last run">
								{schedule.last_run_at
									? formatDate(schedule.last_run_at, schedule.timezone)
									: "Never"}
								{schedule.last_result && (
									<span className="block text-xs text-secondary-500 dark:text-secondary-400">
										{describeResult(schedule.last_result)}
									</span>
								)}
							</Fact>
						</dl>
						{skipped.length > 0 && (
							<ul className="text-sm text-warning-800 dark:text-warning-200 space-y-1">
								{skipped.map((s) => (
									<li key={s.host_id}>
										{s.host_name}: {s.reason}
									</li>
								))}
							</ul>
						)}
					</section>
				);
			})}

			{editing && (
				<ScheduleModal
					schedule={editing.id ? editing : null}
					hosts={[...(hostsData.data || [])].sort((a, b) =>
						(a.friendly_name || "").localeCompare(b.friendly_name || ""),
					)}
					hostGroups={hostGroups}
					onClose={() => setEditing(null)}
				/>
			)}
		</div>
	);
};

export default SchedulesTab;
