import { scriptsUnfinished } from "../../utils/patchRun";
import CommandStatusBadge from "../host/CommandStatusBadge";

const TITLES = { before: "Before patching", after: "After patching" };
const ENDED = [
	"completed",
	"failed",
	"cancelled",
	"timed_out",
	"agent_disconnected",
];

const RunScript = ({ script, runEnded }) => {
	const waiting = script.status === "pending";
	return (
		<div className="space-y-2">
			<div className="flex flex-wrap items-center gap-3 text-sm text-secondary-900 dark:text-white">
				<h4 className="font-medium">{TITLES[script.phase]}</h4>
				{waiting ? (
					<span className="badge-secondary w-fit">
						{runEnded ? "Not run" : "Waiting"}
					</span>
				) : (
					<CommandStatusBadge status={script.status} />
				)}
				{script.exit_code != null && <span>Exit code {script.exit_code}</span>}
			</div>
			{script.error_message && script.exit_code == null && (
				<p className="text-sm text-danger-700 dark:text-danger-300 break-words">
					{script.error_message}
				</p>
			)}
			{script.output_hidden ? (
				<p className="text-sm text-secondary-500 dark:text-secondary-300">
					Your role may not see the script and its output.
				</p>
			) : (
				<>
					<details>
						<summary className="cursor-pointer text-sm text-secondary-600 dark:text-white">
							Script
						</summary>
						<pre className="mt-2 p-3 rounded-md bg-secondary-100 dark:bg-secondary-900 text-secondary-900 dark:text-white text-xs overflow-auto max-h-64">
							{script.script}
						</pre>
					</details>
					{!waiting && (
						<pre className="p-3 rounded-md bg-black text-green-400 text-xs overflow-auto max-h-64">
							{script.output ||
								(script.status === "running"
									? "Waiting for output..."
									: "No output")}
						</pre>
					)}
				</>
			)}
		</div>
	);
};

// Shows the scripts of a patch run and what they printed.
const RunScriptsCard = ({ run }) => {
	if (!run.scripts?.length) return null;
	return (
		<section className="card p-4 sm:p-6 space-y-4">
			<h3 className="text-lg font-medium text-secondary-900 dark:text-white">
				Scripts: {run.scripts[0].set_name}
			</h3>
			{run.scripts.map((script) => (
				<RunScript
					key={script.phase}
					script={script}
					runEnded={ENDED.includes(run.status) && !scriptsUnfinished(run)}
				/>
			))}
		</section>
	);
};

export default RunScriptsCard;
