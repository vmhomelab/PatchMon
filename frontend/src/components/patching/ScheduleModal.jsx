import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useAuth } from "../../contexts/AuthContext";
import { useSettings } from "../../contexts/SettingsContext";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import { fromCron, toCron, WEEKDAYS } from "../../utils/patchSchedule";
import { hostOsType, isWindowsOs } from "../../utils/windowsPatching";
import ModalPortal from "../ui/ModalPortal";
import ScriptSetSelect from "./ScriptSetSelect";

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
});

const toggle = (list, value) =>
	list.includes(value) ? list.filter((v) => v !== value) : [...list, value];

const Check = ({ label, hint, ...props }) => (
	<label className="flex items-start gap-2 text-sm text-secondary-900 dark:text-white">
		<input type="checkbox" className="mt-0.5" {...props} />
		<span>
			{label}
			{hint && (
				<span className="block text-xs text-secondary-500 dark:text-secondary-400">
					{hint}
				</span>
			)}
		</span>
	</label>
);

const TargetList = ({ title, items, selected, onToggle, empty }) => (
	<fieldset>
		<legend className="text-sm font-medium text-secondary-700 dark:text-white mb-1">
			{title}
		</legend>
		<div className="max-h-40 overflow-y-auto rounded border border-secondary-300 dark:border-secondary-600 p-2 space-y-1.5">
			{items.length === 0 && (
				<p className="text-sm text-secondary-500 dark:text-secondary-400">
					{empty}
				</p>
			)}
			{items.map(({ id, name }) => (
				<Check
					key={id}
					label={name}
					checked={selected.includes(id)}
					onChange={() => onToggle(id)}
				/>
			))}
		</div>
	</fieldset>
);

const ScheduleModal = ({ schedule, hosts, hostGroups, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const { canManageHosts } = useAuth();
	const { settings } = useSettings();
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
		!form.time ||
		hostIds.length + groupIds.length === 0 ||
		(form.frequency === "weekly" && form.weekdays.length === 0);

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

						<div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
							<label className="block text-sm font-medium text-secondary-700 dark:text-white">
								Repeat
								<select
									value={form.frequency}
									onChange={(e) => set({ frequency: e.target.value })}
									className="input w-full mt-1"
								>
									<option value="daily">Every day</option>
									<option value="weekly">On weekdays of your choice</option>
									<option value="monthly">Once a month</option>
								</select>
							</label>
							<label className="block text-sm font-medium text-secondary-700 dark:text-white">
								Time ({settings?.timezone || "UTC"})
								<input
									type="time"
									value={form.time}
									onChange={(e) => set({ time: e.target.value })}
									required
									className="input w-full mt-1"
								/>
							</label>
						</div>
						{form.frequency === "weekly" && (
							<fieldset className="flex flex-wrap gap-x-4 gap-y-2">
								<legend className="sr-only">Weekdays</legend>
								{WEEKDAYS.map(([day, name]) => (
									<Check
										key={day}
										label={name}
										checked={form.weekdays.includes(day)}
										onChange={() =>
											set({ weekdays: toggle(form.weekdays, day) })
										}
									/>
								))}
							</fieldset>
						)}
						{form.frequency === "monthly" && (
							<label className="block text-sm font-medium text-secondary-700 dark:text-white">
								Day of the month
								<select
									value={form.monthDay}
									onChange={(e) => set({ monthDay: Number(e.target.value) })}
									className="input w-full mt-1"
								>
									{Array.from({ length: 28 }, (_, i) => i + 1).map((day) => (
										<option key={day} value={day}>
											{day}
										</option>
									))}
								</select>
							</label>
						)}

						<div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
							<TargetList
								title="Host groups"
								items={hostGroups.map((g) => ({ id: g.id, name: g.name }))}
								selected={groupIds}
								onToggle={(id) => set({ groupIds: toggle(groupIds, id) })}
								empty="No host groups yet"
							/>
							<TargetList
								title="Hosts"
								items={hosts.map((h) => ({
									id: h.id,
									name: h.friendly_name || h.hostname || h.id,
								}))}
								selected={hostIds}
								onToggle={(id) => set({ hostIds: toggle(hostIds, id) })}
								empty="No hosts yet"
							/>
						</div>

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
