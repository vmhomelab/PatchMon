import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, Square } from "lucide-react";
import { useToast } from "../../contexts/ToastContext";
import { useHostCommand } from "../../hooks/useHostCommand";
import { formatDate, formatError } from "../../utils/api";
import {
	canCancelCommand,
	commandLabel,
	hostCommandsAPI,
	isCommandActive,
} from "../../utils/hostCommandsApi";
import CommandStatusBadge from "./CommandStatusBadge";

export const Section = ({ title, actions, children }) => (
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

export const CommandOutput = ({ commandId, hostId }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const { data, error, isLoading } = useHostCommand(hostId, commandId);
	const cancel = useMutation({
		mutationFn: () => hostCommandsAPI.cancel(commandId),
		onSettled: () =>
			queryClient.invalidateQueries({ queryKey: ["host-commands", hostId] }),
		onError: (err) => toast.error(formatError(err)),
	});

	if (isLoading) {
		return <RefreshCw className="h-5 w-5 animate-spin text-primary-600" />;
	}
	if (!data) {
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

const CommandHistory = ({
	title = "History",
	hostId,
	commands,
	openId,
	setOpenId,
	hostNames = false,
}) => (
	<Section title={title}>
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
							{hostNames && <span>{c.host_name}</span>}
							{c.exit_code != null && <span>Exit code {c.exit_code}</span>}
							<span className="text-secondary-500 dark:text-secondary-300 sm:ml-auto">
								{formatDate(c.created_at)}
								{c.triggered_by ? ` by ${c.triggered_by}` : ""}
							</span>
						</button>
						{openId === c.id && (
							<div className="mt-3">
								<CommandOutput commandId={c.id} hostId={hostId ?? c.host_id} />
							</div>
						)}
					</li>
				))}
			</ul>
		)}
	</Section>
);

export default CommandHistory;
