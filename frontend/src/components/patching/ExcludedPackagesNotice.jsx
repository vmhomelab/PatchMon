import { useQuery } from "@tanstack/react-query";
import { matchesPattern } from "../../utils/packagePattern";
import { patchingAPI } from "../../utils/patchingApi";
import { Check } from "./ScheduleTimeFields";

export const useExclusions = () =>
	useQuery({
		queryKey: ["patching-exclusions"],
		queryFn: patchingAPI.getExclusions,
	});

// Says in the patch wizard what a run leaves out. Selected packages can be updated anyway.
// packageNames is null when a run installs all updates.
const ExcludedPackagesNotice = ({
	packageNames,
	include,
	onChange,
	disabled = false,
}) => {
	const { data: rules = [] } = useExclusions();
	if (rules.length === 0) return null;
	if (!packageNames)
		return (
			<p className="text-xs text-secondary-500 dark:text-secondary-400">
				Linux packages that are excluded for a host under Patching, Exclusions
				are left out.
			</p>
		);
	const excluded = packageNames.filter((name) =>
		rules.some((rule) => rule.patterns.some((p) => matchesPattern(p, name))),
	);
	if (excluded.length === 0) return null;
	return (
		<div className="rounded-lg border border-warning-200 dark:border-warning-700 bg-warning-50 dark:bg-warning-900/30 p-3 space-y-2">
			<p className="text-sm text-warning-800 dark:text-warning-200 break-words">
				Excluded from updates on some or all hosts: {excluded.join(", ")}
			</p>
			<Check
				label="Update these packages anyway"
				hint="Otherwise they are left out on the hosts where they are excluded."
				checked={include}
				disabled={disabled}
				onChange={(e) => onChange(e.target.checked)}
			/>
		</div>
	);
};

export default ExcludedPackagesNotice;
