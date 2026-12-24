import { useSettings } from "../../contexts/SettingsContext";
import { WEEKDAYS } from "../../utils/patchSchedule";

export const toggle = (list, value) =>
	list.includes(value) ? list.filter((v) => v !== value) : [...list, value];

export const Check = ({ label, hint, ...props }) => (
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

export const isTimeComplete = (form) =>
	Boolean(form.time) &&
	(form.frequency !== "weekly" || form.weekdays.length > 0);

/** Day and time of a schedule, as the fields that fromCron returns. */
const ScheduleTimeFields = ({ form, onChange }) => {
	const { settings } = useSettings();
	return (
		<>
			<div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
				<label className="block text-sm font-medium text-secondary-700 dark:text-white">
					Repeat
					<select
						value={form.frequency}
						onChange={(e) => onChange({ frequency: e.target.value })}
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
						onChange={(e) => onChange({ time: e.target.value })}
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
								onChange({ weekdays: toggle(form.weekdays, day) })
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
						onChange={(e) => onChange({ monthDay: Number(e.target.value) })}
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
		</>
	);
};

export default ScheduleTimeFields;
