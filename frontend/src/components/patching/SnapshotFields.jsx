import { useQuery } from "@tanstack/react-query";
import { patchingAPI } from "../../utils/patchingApi";
import { Check } from "./ScheduleTimeFields";

const KEEP_OPTIONS = [1, 2, 3, 5, 7, 14, 30];
const DEFAULT_KEEP_DAYS = 3;

export const NO_SNAPSHOT = { keepDays: null, optional: false };

export const snapshotBody = ({ keepDays, optional }) => ({
	snapshot_keep_days: keepDays,
	snapshot_optional: Boolean(keepDays) && optional,
});

export const daysLabel = (days) => `${days} day${days === 1 ? "" : "s"}`;

export const useHypervisors = () =>
	useQuery({
		queryKey: ["patching-hypervisors"],
		queryFn: patchingAPI.getHypervisors,
	});

// Chooses whether a snapshot of the VM is taken before patching. It is hidden while there is
// no hypervisor to take one on.
const SnapshotFields = ({ value, onChange, disabled = false }) => {
	const { data: hypervisors = [] } = useHypervisors();
	const { keepDays, optional } = value;
	if (hypervisors.length === 0 && !keepDays) return null;
	const options = KEEP_OPTIONS.includes(keepDays ?? DEFAULT_KEEP_DAYS)
		? KEEP_OPTIONS
		: [...KEEP_OPTIONS, keepDays].sort((a, b) => a - b);

	return (
		<fieldset disabled={disabled} className="space-y-3">
			<Check
				label="Take a snapshot of the VM before patching"
				hint="Patching starts once the snapshot exists. Patchhaven deletes it later. A snapshot is not a backup."
				checked={Boolean(keepDays)}
				onChange={(e) =>
					onChange({
						...value,
						keepDays: e.target.checked ? DEFAULT_KEEP_DAYS : null,
					})
				}
			/>
			{keepDays && (
				<div className="pl-6 space-y-3">
					<label className="block text-sm font-medium text-secondary-700 dark:text-white">
						Delete the snapshot after
						<select
							value={keepDays}
							onChange={(e) =>
								onChange({ ...value, keepDays: Number(e.target.value) })
							}
							className="input w-full mt-1"
						>
							{options.map((days) => (
								<option key={days} value={days}>
									{daysLabel(days)}
								</option>
							))}
						</select>
					</label>
					<Check
						label="Also patch hosts without a snapshot"
						hint="For example physical servers. Otherwise the run fails and nothing is installed when no snapshot can be taken."
						checked={optional}
						onChange={(e) => onChange({ ...value, optional: e.target.checked })}
					/>
				</div>
			)}
		</fieldset>
	);
};

export default SnapshotFields;
