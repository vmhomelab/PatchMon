import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import ModalPortal from "../ui/ModalPortal";

const TIMEOUT_OPTIONS = [
	[600, "10 minutes"],
	[1800, "30 minutes"],
	[3600, "1 hour"],
	[7200, "2 hours"],
	[21600, "6 hours"],
];

const PLATFORMS = [
	["unix", "Linux and FreeBSD (shell)"],
	["windows", "Windows (PowerShell)"],
];

const PHASES = [
	["before", "Before patching"],
	["after", "After patching"],
];

const PLACEHOLDERS = {
	unix_before: "#!/bin/bash\nset -e\n/usr/local/bin/backup.sh",
	unix_after: "systemctl is-active --quiet nginx",
	windows_before: "& 'C:\\Scripts\\backup.ps1'",
	windows_after: "if ((Get-Service W3SVC).Status -ne 'Running') { exit 1 }",
};

const ScriptSetModal = ({ set, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [platform, setPlatform] = useState(
		set && !set.has_unix ? "windows" : "unix",
	);
	const [form, setForm] = useState(() => ({
		name: set?.name ?? "",
		unix_before: set?.unix_before ?? "",
		unix_after: set?.unix_after ?? "",
		windows_before: set?.windows_before ?? "",
		windows_after: set?.windows_after ?? "",
		timeout_seconds: set?.timeout_seconds ?? 1800,
	}));
	const change = (values) => setForm((f) => ({ ...f, ...values }));
	const hasScript = Object.keys(PLACEHOLDERS).some((key) => form[key].trim());

	const save = useMutation({
		mutationFn: () =>
			set
				? patchingAPI.updateScriptSet(set.id, form)
				: patchingAPI.createScriptSet(form),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["patching-script-sets"] });
			toast.success(set ? "Scripts updated" : "Scripts created");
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
					aria-labelledby="script-set-title"
					className="bg-white dark:bg-secondary-800 rounded-lg shadow-xl max-w-2xl w-full max-h-[90vh] overflow-y-auto"
				>
					<div className="flex items-center justify-between p-4 border-b border-secondary-200 dark:border-secondary-600">
						<h3
							id="script-set-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							{set ? "Edit scripts" : "Create scripts"}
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
						className="p-4 space-y-4"
					>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Name
							<input
								type="text"
								value={form.name}
								onChange={(e) => change({ name: e.target.value })}
								maxLength={100}
								required
								placeholder="Backup and service check"
								className="input w-full mt-1"
							/>
						</label>
						<fieldset className="flex flex-wrap gap-2">
							<legend className="sr-only">Operating system</legend>
							{PLATFORMS.map(([id, label]) => (
								<button
									key={id}
									type="button"
									aria-pressed={platform === id}
									onClick={() => setPlatform(id)}
									className={`text-sm ${platform === id ? "btn-primary" : "btn-outline"}`}
								>
									{label}
								</button>
							))}
						</fieldset>
						{PHASES.map(([phase, label]) => {
							const key = `${platform}_${phase}`;
							return (
								<label
									key={key}
									className="block text-sm font-medium text-secondary-700 dark:text-white"
								>
									{label}
									<textarea
										value={form[key]}
										onChange={(e) => change({ [key]: e.target.value })}
										rows={6}
										spellCheck={false}
										placeholder={PLACEHOLDERS[key]}
										className="mt-1 w-full font-mono text-sm px-3 py-2 border border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-900 text-secondary-900 dark:text-white focus:ring-2 focus:ring-primary-500 focus:border-transparent"
									/>
								</label>
							);
						})}
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Time limit for each script
							<select
								value={form.timeout_seconds}
								onChange={(e) =>
									change({ timeout_seconds: Number(e.target.value) })
								}
								className="input w-full mt-1"
							>
								{!TIMEOUT_OPTIONS.some(([s]) => s === form.timeout_seconds) && (
									<option value={form.timeout_seconds}>
										{form.timeout_seconds} seconds
									</option>
								)}
								{TIMEOUT_OPTIONS.map(([seconds, label]) => (
									<option key={seconds} value={seconds}>
										{label}
									</option>
								))}
							</select>
						</label>
						<ul className="list-disc pl-5 space-y-1 text-xs text-secondary-500 dark:text-secondary-400">
							<li>
								If the first script ends with an exit code other than 0, nothing
								is installed and the second script does not run.
							</li>
							<li>
								The second script also runs when patching failed or was stopped.
								It runs before a restart, not after it.
							</li>
							<li>
								Scripts run as root or SYSTEM and cannot ask for input. They are
								stored on the server, so do not put passwords in them.
							</li>
						</ul>
						<div className="flex justify-end gap-3">
							<button type="button" onClick={onClose} className="btn-outline">
								Cancel
							</button>
							<button
								type="submit"
								className="btn-primary"
								disabled={!form.name.trim() || !hasScript || save.isPending}
							>
								{set ? "Save" : "Create"}
							</button>
						</div>
					</form>
				</div>
			</div>
		</ModalPortal>
	);
};

export default ScriptSetModal;
