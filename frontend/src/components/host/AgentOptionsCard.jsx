import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, Lock, Settings2 } from "lucide-react";
import { useEffect, useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { adminHostsAPI, formatError } from "../../utils/api";

const CONFIRM_TIMEOUT_MS = 20000;
const REMOTE_CONFIG_COMMAND = "patchmon-agent config remote-config on";
const WINDOWS_REMOTE_CONFIG_COMMAND =
	'& "C:\\Program Files\\PatchMon\\patchmon-agent.exe" config remote-config on';

const ACCESS_SWITCHES = [
	["ssh_proxy", "SSH proxy", "SSH terminal through the agent."],
	["rdp_proxy", "RDP proxy", "Remote Desktop in the browser."],
	[
		"powershell",
		"PowerShell",
		"Commands and scripts from Remote Actions, run as SYSTEM.",
	],
	[
		"patch_scripts",
		"Patch scripts",
		"Scripts before and after patching, run as root or SYSTEM.",
	],
];

const LOG_LEVELS = [
	["debug", "Debug"],
	["info", "Info"],
	["warn", "Warning"],
	["error", "Error"],
];

const INTERVAL_HOURS = [1, 3, 6, 12, 24, 48, 168];

const SELECT_CLASS =
	"text-sm border border-secondary-300 dark:border-secondary-600 rounded px-2 py-1 bg-white dark:bg-secondary-800 text-secondary-900 dark:text-white min-h-[44px] md:min-h-[36px] disabled:opacity-50";

const Row = ({ label, description, children }) => (
	<div className="flex items-center justify-between gap-4 py-2">
		<div className="min-w-0">
			<p className="text-sm text-secondary-900 dark:text-white">{label}</p>
			<p className="text-xs text-secondary-600 dark:text-secondary-300">
				{description}
			</p>
		</div>
		<div className="flex-shrink-0">{children}</div>
	</div>
);

const Switch = ({ label, checked, disabled, onChange }) => (
	<button
		type="button"
		role="switch"
		aria-checked={checked}
		aria-label={label}
		disabled={disabled}
		onClick={() => onChange(!checked)}
		className={`relative inline-flex h-5 w-9 items-center rounded-md transition-colors after:absolute after:-inset-3 after:content-[''] md:after:hidden focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2 disabled:opacity-50 disabled:cursor-not-allowed ${
			checked
				? "bg-primary-600 dark:bg-primary-500"
				: "bg-secondary-300 dark:bg-secondary-500"
		}`}
	>
		<span
			className={`inline-block h-3 w-3 transform rounded-md bg-white transition-transform ${
				checked ? "translate-x-5" : "translate-x-1"
			}`}
		/>
	</button>
);

/**
 * Shows the settings in the config.yml of a host's agent and changes them. The
 * values are those the agent reported, so a change counts once it reports again.
 */
const AgentOptionsCard = ({ hostId, isWindows, isConnected, canManage }) => {
	const toast = useToast();
	const queryClient = useQueryClient();
	const queryKey = ["host-agent-options", hostId];
	const [draft, setDraft] = useState({});
	// The reported_at from before the change that the agent has yet to confirm.
	const [waiting, setWaiting] = useState(null);

	const { data, isLoading, error } = useQuery({
		queryKey,
		queryFn: () => adminHostsAPI.agentOptions(hostId).then((res) => res.data),
		refetchInterval: waiting ? 1500 : 30000,
	});
	const options = data?.options;
	const reportedAt = data?.reported_at;

	const save = useMutation({
		mutationFn: (changes) => adminHostsAPI.updateAgentOptions(hostId, changes),
		onMutate: () => ({ before: reportedAt }),
		onSuccess: (_res, _changes, context) => {
			setWaiting({ before: context.before });
			queryClient.invalidateQueries({ queryKey });
		},
		onError: (err) => toast.error(formatError(err)),
	});

	useEffect(() => {
		if (!waiting) return;
		if (reportedAt !== waiting.before) {
			setWaiting(null);
			setDraft({});
			if (options?.error) toast.error("The agent refused the change");
			else toast.success("The agent has saved the settings");
			return;
		}
		const timer = setTimeout(() => {
			setWaiting(null);
			toast.error("The agent has not confirmed the change yet");
		}, CONFIRM_TIMEOUT_MS);
		return () => clearTimeout(timer);
	}, [waiting, reportedAt, options?.error, toast]);

	const value = (key) => draft[key] ?? options[key];
	const set = (key) => (next) => setDraft((d) => ({ ...d, [key]: next }));
	const busy = save.isPending || Boolean(waiting);
	const locked = !canManage || !isConnected || busy;

	let body;
	if (isLoading) {
		body = <Loader2 className="h-5 w-5 animate-spin text-primary-600" />;
	} else if (error) {
		body = (
			<p className="text-sm text-danger-600 dark:text-danger-400">
				{formatError(error)}
			</p>
		);
	} else if (!options) {
		body = (
			<p className="text-sm text-secondary-600 dark:text-secondary-300">
				The agent has not reported its settings yet. It does so once it is
				connected and up to date.
			</p>
		);
	} else {
		const available = (key) => options.available?.includes(key);
		const changes = Object.fromEntries(
			Object.entries(draft).filter(([key, v]) => v !== options[key]),
		);
		const changed = Object.keys(changes).length > 0;
		const intervals = [
			...new Set([...INTERVAL_HOURS, options.docker_update_check_hours]),
		].sort((a, b) => a - b);
		const levels = LOG_LEVELS.some(([v]) => v === options.log_level)
			? LOG_LEVELS
			: [[options.log_level, options.log_level], ...LOG_LEVELS];
		body = (
			<>
				{options.error && (
					<p
						role="alert"
						className="text-sm text-danger-600 dark:text-danger-400 mb-2 break-words"
					>
						The last change was refused: {options.error}
					</p>
				)}
				<h5 className="text-xs font-semibold uppercase tracking-wide text-secondary-500 dark:text-secondary-300">
					Access to the host
				</h5>
				{!options.remote_config && (
					<div className="flex items-start gap-2 mt-2 p-3 rounded-md border border-secondary-200 dark:border-secondary-600 bg-white dark:bg-secondary-800 text-xs text-secondary-700 dark:text-secondary-200">
						<Lock className="h-4 w-4 flex-shrink-0" />
						<div className="min-w-0">
							<p>
								These switches are locked. To change them here, run this once on
								the host{" "}
								{isWindows ? "in PowerShell as Administrator" : "as root"}:
							</p>
							<code className="block mt-1 break-all select-all">
								{isWindows
									? WINDOWS_REMOTE_CONFIG_COMMAND
									: `sudo ${REMOTE_CONFIG_COMMAND}`}
							</code>
						</div>
					</div>
				)}
				<div className="divide-y divide-secondary-200 dark:divide-secondary-600">
					{ACCESS_SWITCHES.filter(([key]) => available(key)).map(
						([key, label, description]) => (
							<Row key={key} label={label} description={description}>
								<Switch
									label={label}
									checked={value(key)}
									disabled={locked || !options.remote_config}
									onChange={set(key)}
								/>
							</Row>
						),
					)}
				</div>
				<h5 className="mt-4 text-xs font-semibold uppercase tracking-wide text-secondary-500 dark:text-secondary-300">
					Agent
				</h5>
				<div className="divide-y divide-secondary-200 dark:divide-secondary-600">
					<Row label="Log level" description="How much the agent logs.">
						<select
							aria-label="Log level"
							value={value("log_level")}
							disabled={locked}
							onChange={(e) => set("log_level")(e.target.value)}
							className={SELECT_CLASS}
						>
							{levels.map(([v, label]) => (
								<option key={v} value={v}>
									{label}
								</option>
							))}
						</select>
					</Row>
					<Row
						label="Docker update check"
						description="Looks for newer container images. Needs the Docker integration."
					>
						<div className="flex items-center gap-3">
							<select
								aria-label="Docker update check interval"
								value={value("docker_update_check_hours")}
								disabled={locked || !value("docker_update_check")}
								onChange={(e) =>
									set("docker_update_check_hours")(Number(e.target.value))
								}
								className={SELECT_CLASS}
							>
								{intervals.map((h) => (
									<option key={h} value={h}>
										{h === 1 ? "Every hour" : `Every ${h} hours`}
									</option>
								))}
							</select>
							<Switch
								label="Docker update check"
								checked={value("docker_update_check")}
								disabled={locked}
								onChange={set("docker_update_check")}
							/>
						</div>
					</Row>
					{available("apk_secdb") && (
						<Row
							label="Alpine security database"
							description="Marks which package updates fix security problems."
						>
							<Switch
								label="Alpine security database"
								checked={value("apk_secdb")}
								disabled={locked}
								onChange={set("apk_secdb")}
							/>
						</Row>
					)}
				</div>
				{canManage && (
					<div className="flex flex-wrap items-center gap-3 mt-3">
						<button
							type="button"
							onClick={() => save.mutate(changes)}
							disabled={locked || !changed}
							className="btn-primary text-sm disabled:opacity-50 disabled:cursor-not-allowed"
						>
							{busy ? "Saving..." : "Save"}
						</button>
						{changed && !busy && (
							<button
								type="button"
								onClick={() => setDraft({})}
								className="btn-outline text-sm"
							>
								Discard
							</button>
						)}
						{!isConnected && (
							<p className="text-xs text-warning-600 dark:text-warning-400">
								The agent must be connected to change its settings.
							</p>
						)}
					</div>
				)}
			</>
		);
	}

	return (
		<div className="bg-secondary-50 dark:bg-secondary-700 rounded-lg p-4 border border-secondary-200 dark:border-secondary-600">
			<div className="flex items-center gap-3 mb-3">
				<Settings2 className="h-5 w-5 text-primary-600 dark:text-primary-400" />
				<h4 className="text-sm font-medium text-secondary-900 dark:text-white">
					Agent settings
				</h4>
			</div>
			{body}
		</div>
	);
};

export default AgentOptionsCard;
