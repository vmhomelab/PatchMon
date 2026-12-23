import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { FileUp, Play, Power, RefreshCw, Square } from "lucide-react";
import { useRef, useState } from "react";
import CommandStatusBadge from "../../components/host/CommandStatusBadge";
import RebootHostModal from "../../components/host/RebootHostModal";
import UninstallUpdateModal from "../../components/host/UninstallUpdateModal";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { formatDate, formatError, formatInstallDate } from "../../utils/api";
import {
	canCancelCommand,
	commandLabel,
	hostCommandsAPI,
	isCommandActive,
} from "../../utils/hostCommandsApi";

const MAX_SCRIPT_BYTES = 256 * 1024;
const POLL_ACTIVE_MS = 2000;
const POLL_IDLE_MS = 15000;

const TIMEOUT_OPTIONS = [
	[60, "1 minute"],
	[600, "10 minutes"],
	[1800, "30 minutes"],
	[3600, "1 hour"],
	[21600, "6 hours"],
];

const Section = ({ title, actions, children }) => (
	<section className="card p-4 space-y-3">
		<div className="flex flex-wrap items-center justify-between gap-2">
			<h4 className="text-base font-semibold text-secondary-900 dark:text-white">
				{title}
			</h4>
			{actions}
		</div>
		{children}
	</section>
);

const PowerShellRunner = ({ host, isConnected, onStarted }) => {
	const toast = useToast();
	const fileInput = useRef(null);
	const [script, setScript] = useState("");
	const [timeout, setTimeoutSeconds] = useState(600);

	const run = useMutation({
		mutationFn: () => hostCommandsAPI.runPowerShell([host.id], script, timeout),
		onSuccess: (result) => onStarted(result.commands[0].id),
		onError: (err) => toast.error(formatError(err)),
	});

	const loadFile = async (e) => {
		const file = e.target.files?.[0];
		e.target.value = "";
		if (!file) return;
		if (file.size > MAX_SCRIPT_BYTES) {
			toast.error("The script is larger than 256 KB");
			return;
		}
		setScript((await file.text()).replace(/^\uFEFF/, ""));
	};

	return (
		<Section
			title="PowerShell"
			actions={
				<button
					type="button"
					onClick={() => fileInput.current?.click()}
					className="btn-outline flex items-center gap-2 text-sm"
				>
					<FileUp className="h-4 w-4" />
					Load script file
				</button>
			}
		>
			<input
				ref={fileInput}
				type="file"
				accept=".ps1,.txt"
				onChange={loadFile}
				className="hidden"
				aria-label="Script file"
			/>
			<textarea
				value={script}
				onChange={(e) => setScript(e.target.value)}
				onKeyDown={(e) => {
					if (
						e.key === "Enter" &&
						(e.ctrlKey || e.metaKey) &&
						script.trim() &&
						isConnected &&
						!run.isPending
					) {
						e.preventDefault();
						run.mutate();
					}
				}}
				rows={8}
				spellCheck={false}
				aria-label="PowerShell script"
				placeholder={"Get-Service | Where-Object Status -eq 'Stopped'"}
				className="w-full font-mono text-sm px-3 py-2 border border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-900 text-secondary-900 dark:text-white focus:ring-2 focus:ring-primary-500 focus:border-transparent"
			/>
			<div className="flex flex-wrap items-center gap-3">
				<button
					type="button"
					onClick={() => run.mutate()}
					disabled={!script.trim() || !isConnected || run.isPending}
					title={isConnected ? "Run (Ctrl+Enter)" : "Agent is not connected"}
					className="btn-primary flex items-center gap-2 text-sm disabled:opacity-50 disabled:cursor-not-allowed"
				>
					<Play className="h-4 w-4" />
					{run.isPending ? "Starting..." : "Run"}
				</button>
				<label className="flex items-center gap-2 text-sm text-secondary-700 dark:text-white">
					Time limit
					<select
						value={timeout}
						onChange={(e) => setTimeoutSeconds(Number(e.target.value))}
						className="text-sm border border-secondary-300 dark:border-secondary-600 rounded px-2 py-1 bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white min-h-[36px]"
					>
						{TIMEOUT_OPTIONS.map(([seconds, label]) => (
							<option key={seconds} value={seconds}>
								{label}
							</option>
						))}
					</select>
				</label>
				<p className="text-xs text-secondary-500 dark:text-secondary-300">
					Runs as SYSTEM and cannot ask for input. The script and its output are
					stored on the server, so do not put passwords in it. The host must
					allow it with <code>powershell-enabled: true</code>.
				</p>
			</div>
		</Section>
	);
};

const CommandOutput = ({ command, hostId }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const { data, error, isLoading } = useQuery({
		queryKey: ["host-commands", hostId, "detail", command.id],
		queryFn: () => hostCommandsAPI.get(command.id),
		refetchInterval: (query) =>
			!query.state.data || isCommandActive(query.state.data)
				? POLL_ACTIVE_MS
				: false,
	});
	const cancel = useMutation({
		mutationFn: () => hostCommandsAPI.cancel(command.id),
		onSettled: () =>
			queryClient.invalidateQueries({ queryKey: ["host-commands", hostId] }),
		onError: (err) => toast.error(formatError(err)),
	});

	if (isLoading) {
		return <RefreshCw className="h-5 w-5 animate-spin text-primary-600" />;
	}
	if (error) {
		return (
			<p className="text-sm text-danger-600 dark:text-danger-400">
				{formatError(error)}
			</p>
		);
	}
	return (
		<div className="space-y-3">
			{canCancelCommand(data) && (
				<button
					type="button"
					onClick={() => cancel.mutate()}
					disabled={cancel.isPending}
					className="btn-outline flex items-center gap-2 text-sm"
				>
					<Square className="h-4 w-4" />
					Stop
				</button>
			)}
			{data.error_message && (
				<p className="text-sm text-danger-700 dark:text-danger-300 bg-danger-50 dark:bg-danger-900/30 border border-danger-200 dark:border-danger-700 rounded-md p-3 whitespace-pre-wrap break-words">
					{data.error_message}
				</p>
			)}
			{data.reboot_required && (
				<p className="text-sm text-warning-800 dark:text-warning-200">
					A restart is needed to finish this change.
				</p>
			)}
			{data.output_hidden ? (
				<p className="text-sm text-secondary-500 dark:text-white">
					Your role may not see the script and its output.
				</p>
			) : (
				<>
					{data.script && (
						<details>
							<summary className="cursor-pointer text-sm text-secondary-600 dark:text-white">
								Script
							</summary>
							<pre className="mt-2 p-3 rounded-md bg-secondary-100 dark:bg-secondary-900 text-secondary-900 dark:text-white text-xs overflow-auto max-h-64">
								{data.script}
							</pre>
						</details>
					)}
					<pre
						data-testid="command-output"
						className="p-3 rounded-md bg-black text-green-400 text-xs overflow-auto max-h-96 min-h-[3rem]"
					>
						{data.output ||
							(isCommandActive(data) ? "Waiting for output..." : "No output")}
					</pre>
				</>
			)}
		</div>
	);
};

const History = ({ hostId, commands, openId, setOpenId }) => (
	<Section title="History">
		{commands.length === 0 ? (
			<p className="text-sm text-secondary-500 dark:text-white">
				Nothing has been run on this host yet.
			</p>
		) : (
			<ul className="divide-y divide-secondary-200 dark:divide-secondary-600">
				{commands.map((c) => (
					<li key={c.id} className="py-2">
						<button
							type="button"
							onClick={() => setOpenId(openId === c.id ? null : c.id)}
							aria-expanded={openId === c.id}
							className="w-full flex flex-wrap items-center gap-x-4 gap-y-1 text-left text-sm text-secondary-900 dark:text-white hover:text-primary-600 dark:hover:text-primary-400"
						>
							<CommandStatusBadge status={c.status} />
							<span className="font-medium">{commandLabel(c)}</span>
							{c.exit_code != null && <span>Exit code {c.exit_code}</span>}
							<span className="text-secondary-500 dark:text-secondary-300 sm:ml-auto">
								{formatDate(c.created_at)}
								{c.triggered_by ? ` by ${c.triggered_by}` : ""}
							</span>
						</button>
						{openId === c.id && (
							<div className="mt-3">
								<CommandOutput command={c} hostId={hostId} />
							</div>
						)}
					</li>
				))}
			</ul>
		)}
	</Section>
);

const InstalledUpdates = ({ host, isConnected, hasActive, onStarted }) => {
	const toast = useToast();
	const [target, setTarget] = useState(null);
	const { data, isLoading, error } = useQuery({
		queryKey: ["host-installed-updates", host.id],
		queryFn: () => hostCommandsAPI.installedUpdates(host.id),
		// The agent reports its new inventory right after a removal.
		refetchInterval: hasActive ? POLL_IDLE_MS : 60000,
	});
	const unblock = useMutation({
		mutationFn: (kb) => hostCommandsAPI.unblockUpdate([host.id], kb),
		onSuccess: (result) => onStarted(result.commands[0].id),
		onError: (err) => toast.error(formatError(err)),
	});
	const updates = data?.updates || [];
	const blocked = data?.blocked || [];

	return (
		<Section title="Installed Windows updates">
			{isLoading && (
				<RefreshCw className="h-5 w-5 animate-spin text-primary-600" />
			)}
			{error && (
				<p className="text-sm text-danger-600 dark:text-danger-400">
					{formatError(error)}
				</p>
			)}
			{data && updates.length === 0 && (
				<p className="text-sm text-secondary-500 dark:text-white">
					The agent has not reported any installed updates.
				</p>
			)}
			{updates.length > 0 && (
				<div className="overflow-auto max-h-80">
					<table className="min-w-full text-sm">
						<thead>
							<tr className="text-left text-xs uppercase tracking-wider text-secondary-500 dark:text-white">
								<th className="py-2 pr-4 font-medium">Update</th>
								<th className="py-2 pr-4 font-medium">Installed</th>
								<th className="py-2 pr-4 font-medium">Type</th>
								<th className="py-2 font-medium">
									<span className="sr-only">Actions</span>
								</th>
							</tr>
						</thead>
						<tbody className="divide-y divide-secondary-200 dark:divide-secondary-600 text-secondary-900 dark:text-white">
							{updates.map((u) => (
								<tr key={u.package_id}>
									<td className="py-2 pr-4 font-medium">
										<a
											href={`https://support.microsoft.com/help/${u.kb.slice(2)}`}
											target="_blank"
											rel="noopener noreferrer"
											className="hover:text-primary-600 dark:hover:text-primary-400"
										>
											{u.kb}
										</a>
									</td>
									<td className="py-2 pr-4 whitespace-nowrap">
										{formatInstallDate(u.installed_at) || "Unknown"}
									</td>
									<td className="py-2 pr-4">
										{u.is_security_update ? "Security" : "Update"}
									</td>
									<td className="py-2 text-right">
										<button
											type="button"
											onClick={() => setTarget(u.kb)}
											disabled={!isConnected}
											title={isConnected ? undefined : "Agent is not connected"}
											className="btn-outline text-xs disabled:opacity-50 disabled:cursor-not-allowed"
										>
											Uninstall
										</button>
									</td>
								</tr>
							))}
						</tbody>
					</table>
				</div>
			)}
			{blocked.length > 0 && (
				<div className="pt-3 border-t border-secondary-200 dark:border-secondary-600">
					<h5 className="text-sm font-medium text-secondary-900 dark:text-white mb-2">
						Blocked updates
					</h5>
					<ul className="space-y-2">
						{blocked.map((b) => (
							<li
								key={b.kb}
								className="flex items-center justify-between gap-3 text-sm text-secondary-900 dark:text-white"
							>
								<span>
									{b.kb}
									<span className="text-secondary-500 dark:text-secondary-300">
										{" "}
										since {formatDate(b.blocked_at)}
									</span>
								</span>
								<button
									type="button"
									onClick={() => unblock.mutate(b.kb)}
									disabled={!isConnected || unblock.isPending}
									className="btn-outline text-xs disabled:opacity-50 disabled:cursor-not-allowed"
								>
									Allow again
								</button>
							</li>
						))}
					</ul>
				</div>
			)}
			{target && (
				<UninstallUpdateModal
					kb={target}
					host={host}
					onClose={() => setTarget(null)}
				/>
			)}
		</Section>
	);
};

const RemoteActionsTab = ({ host, isConnected }) => {
	const queryClient = useQueryClient();
	const { canRunScripts, canManageHosts, canManagePatching, hasModule } =
		useAuth();
	const [openId, setOpenId] = useState(null);
	const [showReboot, setShowReboot] = useState(false);
	const { data, error } = useQuery({
		queryKey: ["host-commands", host.id, "list"],
		queryFn: () => hostCommandsAPI.list(host.id),
		refetchInterval: (query) =>
			(query.state.data?.commands || []).some(isCommandActive)
				? POLL_ACTIVE_MS
				: POLL_IDLE_MS,
	});
	const commands = data?.commands || [];

	const handleStarted = (id) => {
		setOpenId(id);
		queryClient.invalidateQueries({ queryKey: ["host-commands", host.id] });
	};

	return (
		<div className="space-y-4">
			{!isConnected && (
				<p className="text-sm text-warning-800 dark:text-warning-200 bg-warning-50 dark:bg-warning-900/30 border border-warning-200 dark:border-warning-700 rounded-md p-3">
					The agent is not connected. Actions are available once the host is
					online.
				</p>
			)}
			{canManageHosts() && (
				<Section
					title="Reboot"
					actions={
						<button
							type="button"
							onClick={() => setShowReboot(true)}
							disabled={!isConnected}
							className="btn-outline flex items-center gap-2 text-sm disabled:opacity-50 disabled:cursor-not-allowed"
						>
							<Power className="h-4 w-4" />
							Reboot host
						</button>
					}
				/>
			)}
			{canRunScripts() && (
				<PowerShellRunner
					host={host}
					isConnected={isConnected}
					onStarted={handleStarted}
				/>
			)}
			{error && (
				<p className="text-sm text-danger-600 dark:text-danger-400">
					{formatError(error)}
				</p>
			)}
			<History
				hostId={host.id}
				commands={commands}
				openId={openId}
				setOpenId={setOpenId}
			/>
			{canManagePatching() && hasModule("patching") && (
				<InstalledUpdates
					host={host}
					isConnected={isConnected}
					hasActive={commands.some(isCommandActive)}
					onStarted={handleStarted}
				/>
			)}
			{showReboot && (
				<RebootHostModal host={host} onClose={() => setShowReboot(false)} />
			)}
		</div>
	);
};

export default RemoteActionsTab;
