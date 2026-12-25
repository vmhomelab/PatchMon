import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatError, packagesAPI } from "../../utils/api";
import { hostCommandsAPI, rejectedSummary } from "../../utils/hostCommandsApi";
import ModalPortal from "../ui/ModalPortal";

const MAX_HOSTS = 100;

/**
 * Removes one installed Windows update. Pass `host` for a single host, or
 * `packageId` to choose among the hosts that have the update installed.
 */
const UninstallUpdateModal = ({ kb, host, packageId, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [block, setBlock] = useState(true);
	const [selected, setSelected] = useState(new Set());

	const { data, isLoading, error } = useQuery({
		queryKey: ["package-hosts", packageId, "installed-on"],
		queryFn: () =>
			packagesAPI
				.getHosts(packageId, { page: 1, limit: MAX_HOSTS })
				.then((r) => r.data),
		enabled: !host,
	});
	const hosts = (data?.hosts || []).filter((h) => !h.needsUpdate);
	const hostIds = host ? [host.id] : [...selected];

	const uninstall = useMutation({
		mutationFn: () => hostCommandsAPI.uninstallUpdate(hostIds, kb, block),
		onSuccess: (result) => {
			queryClient.invalidateQueries({ queryKey: ["host-commands"] });
			const count = result.commands.length;
			toast.success(
				`Removal of ${kb} started on ${count} host${count === 1 ? "" : "s"}. Progress is on the host's Remote Actions tab.`,
			);
			const rejected = rejectedSummary(result);
			if (rejected) toast.warning(`Not started: ${rejected}`, 15000);
			onClose();
		},
		onError: (err) => toast.error(formatError(err)),
	});

	const toggle = (id) =>
		setSelected((prev) => {
			const next = new Set(prev);
			if (!next.delete(id)) next.add(id);
			return next;
		});

	return (
		<ModalPortal>
			<div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-[120] p-4">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="uninstall-title"
					className="bg-white dark:bg-secondary-800 rounded-lg p-6 w-full max-w-lg max-h-full overflow-y-auto"
				>
					<div className="flex items-center gap-3 mb-4">
						<div className="w-10 h-10 bg-danger-100 dark:bg-danger-900 rounded-full flex items-center justify-center flex-shrink-0">
							<AlertTriangle className="h-5 w-5 text-danger-600 dark:text-danger-400" />
						</div>
						<h3
							id="uninstall-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							Uninstall {kb}
							{host ? ` from ${host.friendly_name}` : ""}?
						</h3>
					</div>
					<p className="text-sm text-secondary-700 dark:text-white mb-4">
						The host loses the fixes this update contains, including security
						fixes. This can take up to an hour and usually needs a restart to
						finish. Patchhaven does not restart the host by itself.
					</p>

					{!host && (
						<fieldset className="mb-4">
							<legend className="text-sm font-medium text-secondary-700 dark:text-white mb-2">
								Hosts with this update
							</legend>
							<div className="max-h-56 overflow-y-auto border border-secondary-200 dark:border-secondary-600 rounded-md divide-y divide-secondary-200 dark:divide-secondary-600">
								{isLoading && (
									<RefreshCw className="h-5 w-5 animate-spin text-primary-600 m-4" />
								)}
								{error && (
									<p className="p-3 text-sm text-danger-600 dark:text-danger-400">
										{formatError(error)}
									</p>
								)}
								{!isLoading && !error && hosts.length === 0 && (
									<p className="p-3 text-sm text-secondary-500 dark:text-white">
										No host has this update installed.
									</p>
								)}
								{hosts.map((h) => (
									<label
										key={h.hostId}
										className="flex items-center gap-3 px-3 py-2 text-sm text-secondary-900 dark:text-white cursor-pointer"
									>
										<input
											type="checkbox"
											checked={selected.has(h.hostId)}
											onChange={() => toggle(h.hostId)}
											className="h-4 w-4 rounded border-secondary-300 dark:border-secondary-600 text-primary-600 focus:ring-primary-500"
										/>
										{h.friendlyName || h.hostname}
									</label>
								))}
							</div>
							{(data?.pagination?.total ?? 0) > MAX_HOSTS && (
								<p className="mt-1 text-xs text-secondary-500 dark:text-white">
									Only the first {MAX_HOSTS} hosts are listed.
								</p>
							)}
						</fieldset>
					)}

					<label className="flex items-start gap-3 mb-6 text-sm text-secondary-900 dark:text-white cursor-pointer">
						<input
							type="checkbox"
							checked={block}
							onChange={(e) => setBlock(e.target.checked)}
							className="mt-0.5 h-4 w-4 rounded border-secondary-300 dark:border-secondary-600 text-primary-600 focus:ring-primary-500"
						/>
						<span>
							Do not install this update again
							<span className="block text-xs text-secondary-500 dark:text-secondary-300 mt-0.5">
								Without this, Windows Update may install it again. A later
								cumulative update has its own KB number and is still offered.
							</span>
						</span>
					</label>

					<div className="flex justify-end gap-3">
						<button
							type="button"
							onClick={onClose}
							className="btn-outline"
							disabled={uninstall.isPending}
						>
							Cancel
						</button>
						<button
							type="button"
							onClick={() => uninstall.mutate()}
							className="btn-danger disabled:opacity-50 disabled:cursor-not-allowed"
							disabled={uninstall.isPending || hostIds.length === 0}
						>
							{uninstall.isPending ? "Starting..." : "Uninstall update"}
						</button>
					</div>
				</div>
			</div>
		</ModalPortal>
	);
};

export default UninstallUpdateModal;
