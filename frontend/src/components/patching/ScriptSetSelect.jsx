import { useQuery } from "@tanstack/react-query";
import { useAuth } from "../../contexts/AuthContext";
import { patchingAPI } from "../../utils/patchingApi";

export const useScriptSets = (enabled = true) =>
	useQuery({
		queryKey: ["patching-script-sets"],
		queryFn: patchingAPI.getScriptSets,
		enabled,
	});

const missingFor = (set) => {
	if (!set.has_windows) return "Windows hosts are patched without a script.";
	if (!set.has_unix)
		return "Linux and FreeBSD hosts are patched without a script.";
	return "";
};

// Chooses the scripts that run on the hosts before and after patching. It is hidden while
// there is nothing to choose.
const ScriptSetSelect = ({ value, onChange, disabled = false }) => {
	const { canRunScripts } = useAuth();
	const allowed = canRunScripts();
	const { data: sets = [] } = useScriptSets(allowed || Boolean(value));
	const selected = sets.find((s) => s.id === value);
	// Without the permission, a choice made by someone else can only be taken back.
	const options = allowed ? sets : selected ? [selected] : [];
	if (options.length === 0) return null;

	return (
		<div>
			<label className="block text-sm font-medium text-secondary-700 dark:text-white">
				Scripts before and after patching
				<select
					value={value}
					onChange={(e) => onChange(e.target.value)}
					disabled={disabled}
					className="input w-full mt-1"
				>
					<option value="">None</option>
					{options.map((s) => (
						<option key={s.id} value={s.id}>
							{s.name}
						</option>
					))}
				</select>
			</label>
			{selected && (
				<p className="mt-1 text-xs text-secondary-500 dark:text-secondary-400">
					Each host must allow scripts in its own configuration. Otherwise the
					run fails and nothing is installed. {missingFor(selected)}
				</p>
			)}
		</div>
	);
};

export default ScriptSetSelect;
