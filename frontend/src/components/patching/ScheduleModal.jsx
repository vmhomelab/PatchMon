import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import { fromCron, toCron } from "../../utils/patchSchedule";
import { hostOsType, isWindowsOs } from "../../utils/windowsPatching";
import ModalPortal from "../ui/ModalPortal";
import ScheduleTimeFields, {
	Check,
	isTimeComplete,
} from "./ScheduleTimeFields";
import ScriptSetSelect from "./ScriptSetSelect";
import SnapshotFields, { snapshotBody } from "./SnapshotFields";
import TargetFields from "./TargetFields";

const WINDOW_OPTIONS = [
	[30, "30 minutes"],
	[60, "1 hour"],
	[120, "2 hours"],
	[240, "4 hours"],
	[480, "8 hours"],
];

const initialForm = (schedule) => ({
	name: schedule?.name ?? "",
	enabled: schedule?.enabled ?? true,
	...fromCron(schedule?.cron_expr ?? "0 3 * * 0"),
	hostIds: schedule?.host_ids ?? [],
	groupIds: schedule?.host_group_ids ?? [],
	securityOnly: schedule?.security_only ?? true,
	includeApps: schedule?.include_apps ?? false,
	reboot: schedule?.reboot_if_needed ?? false,
	startWindow: schedule?.start_window_minutes ?? 120,
	scriptSetId: schedule?.script_set_id ?? "",
	snapshot: {
		keepDays: schedule?.snapshot_keep_days ?? null,
		optional: schedule?.snapshot_optional ?? false,
	},
});

const ScheduleModal = ({ schedule, hosts, hostGroups, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const { canManageHosts } = useAuth();
	const [form, setForm] = useState(() => initialForm(schedule));
	const set = (change) => setForm((f) => ({ ...f, ...change }));

	// Hosts and groups that were deleted meanwhile drop out when the schedule is saved.
	const hostIds = form.hostIds.filter((id) => hosts.some((h) => h.id === id));
	const groupIds = form.groupIds.filter((id) =>
		hostGroups.some((g) => g.id === id),
	);
	const hasWindowsHosts = hosts.some((h) => isWindowsOs(hostOsType(h)));
	const incomplete =
		!form.name.trim() ||
		hostIds.length + groupIds.length === 0 ||
		!isTimeComplete(form);

	const save = useMutation({
		mutationFn: () => {
			const data = {
				name: form.name.trim(),
				enabled: form.enabled,
				cron_expr: toCron(form),
				host_ids: hostIds,
				host_group_ids: groupIds,
				security_only: form.securityOnly,
				include_apps: !form.securityOnly && form.includeApps,
				reboot_if_needed: form.reboot,
				start_window_minutes: form.startWindow,
				script_set_id: form.scriptSetId || null,
				...snapshotBody(form.snapshot),
			};
			return schedule
				? patchingAPI.updateSchedule(schedule.id, data)
				: patchingAPI.createSchedule(data);
		},
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["patching-schedules"] });
			toast.success(schedule ? "Schedule updated" : "Schedule created");
			onClose();
		},
		onError: (err) => toast.error(formatError(err)),
	});

	return (
		<ModalPortal>
			<div className="fixed inset-0 z-[120] flex items-center justify-center p-4 bg-black/50">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="schedule-title"
					className="bg-white dark:bg-secondary-800 rounded-lg shadow-xl max-w-2xl w-full max-h-[90vh] overflow-y-auto"
				>
					<div className="flex items-center justify-between p-4 border-b border-secondary-200 dark:border-secondary-600">
						<h3
							id="schedule-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							{schedule ? "Edit schedule" : "Create schedule"}
						</h3>
						<button
							type="button"
							onClick={onClose}
							aria-label="Close"
							className="p-1 rounded text-secondary-600 dark:text-white hover:bg-secondary-100 dark:hover:bg-secondary-700"
						>
							<X className="h-5 w-5" />
						</button>
					</div>
					<form
						onSubmit={(e) => {
							e.preventDefault();
							save.mutate();
						}}
						className="p-4 space-y-5"
					>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Name
							<input
								type="text"
								value={form.name}
								onChange={(e) => set({ name: e.target.value })}
								maxLength={100}
								required
								placeholder="Security updates on Sunday"
								className="input w-full mt-1"
							/>
						</label>

						<ScheduleTimeFields form={form} onChange={set} />

						<TargetFields
							hosts={hosts}
							hostGroups={hostGroups}
							hostIds={hostIds}
							groupIds={groupIds}
							onChange={set}
						/>

						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Updates
							<select
								value={form.securityOnly ? "security" : "all"}
								onChange={(e) =>
									set({ securityOnly: e.target.value === "security" })
								}
								className="input w-full mt-1"
							>
								<option value="security">Security updates only</option>
								<option value="all">All updates</option>
							</select>
						</label>
						{!form.securityOnly && hasWindowsHosts && (
							<Check
								label="Also update applications on Windows (winget)"
								checked={form.includeApps}
								onChange={(e) => set({ includeApps: e.target.checked })}
							/>
						)}
						<ScriptSetSelect
							value={form.scriptSetId}
							onChange={(scriptSetId) => set({ scriptSetId })}
						/>
						<SnapshotFields
							value={form.snapshot}
							onChange={(snapshot) => set({ snapshot })}
						/>
						<Check
							label="Restart hosts that need it afterwards"
							hint={
								canManageHosts()
									? "Only after a successful run, one minute after the host reports that a restart is needed. Everything on the host stops during the restart."
									: "Needs the permission to manage hosts."
							}
							checked={form.reboot}
							disabled={!canManageHosts() && !form.reboot}
							onChange={(e) => set({ reboot: e.target.checked })}
						/>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Skip hosts that stay offline longer than
							<select
								value={form.startWindow}
								onChange={(e) => set({ startWindow: Number(e.target.value) })}
								className="input w-full mt-1"
							>
								{WINDOW_OPTIONS.map(([minutes, label]) => (
									<option key={minutes} value={minutes}>
										{label}
									</option>
								))}
							</select>
						</label>
						<Check
							label="Schedule is active"
							checked={form.enabled}
							onChange={(e) => set({ enabled: e.target.checked })}
						/>

						<div className="flex justify-end gap-3">
							<button type="button" onClick={onClose} className="btn-outline">
								Cancel
							</button>
							<button
								type="submit"
								className="btn-primary"
								disabled={incomplete || save.isPending}
							>
								{schedule ? "Save" : "Create"}
							</button>
						</div>
					</form>
				</div>
			</div>
		</ModalPortal>
	);
};

export default ScheduleModal;
