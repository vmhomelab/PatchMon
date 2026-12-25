import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { parsePatterns } from "../../utils/packagePattern";
import { patchingAPI } from "../../utils/patchingApi";
import { hostOsType, isWindowsOs } from "../../utils/windowsPatching";
import ModalPortal from "../ui/ModalPortal";
import { Check } from "./ScheduleTimeFields";
import TargetFields from "./TargetFields";

const ExclusionModal = ({ exclusion, hosts, hostGroups, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [form, setForm] = useState(() => ({
		name: exclusion?.name ?? "",
		packages: exclusion?.patterns.join("\n") ?? "",
		allHosts: exclusion?.all_hosts ?? false,
		hostIds: exclusion?.host_ids ?? [],
		groupIds: exclusion?.host_group_ids ?? [],
	}));
	const set = (change) => setForm((f) => ({ ...f, ...change }));

	// Windows updates are blocked on the page of the host instead.
	const selectable = hosts.filter((h) => !isWindowsOs(hostOsType(h)));
	// Hosts and groups that were deleted meanwhile drop out when the rule is saved.
	const hostIds = form.hostIds.filter((id) =>
		selectable.some((h) => h.id === id),
	);
	const groupIds = form.groupIds.filter((id) =>
		hostGroups.some((g) => g.id === id),
	);
	const patterns = parsePatterns(form.packages);
	const incomplete =
		!form.name.trim() ||
		patterns.length === 0 ||
		(!form.allHosts && hostIds.length + groupIds.length === 0);

	const save = useMutation({
		mutationFn: () => {
			const data = {
				name: form.name.trim(),
				patterns,
				all_hosts: form.allHosts,
				host_ids: form.allHosts ? [] : hostIds,
				host_group_ids: form.allHosts ? [] : groupIds,
			};
			return exclusion
				? patchingAPI.updateExclusion(exclusion.id, data)
				: patchingAPI.createExclusion(data);
		},
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["patching-exclusions"] });
			toast.success(exclusion ? "Exclusion updated" : "Exclusion created");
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
					aria-labelledby="exclusion-title"
					className="bg-white dark:bg-secondary-800 rounded-lg shadow-xl max-w-2xl w-full max-h-[90vh] overflow-y-auto"
				>
					<div className="flex items-center justify-between p-4 border-b border-secondary-200 dark:border-secondary-600">
						<h3
							id="exclusion-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							{exclusion ? "Edit exclusion" : "Create exclusion"}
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
						className="p-4 space-y-5"
					>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Name
							<input
								type="text"
								value={form.name}
								onChange={(e) => set({ name: e.target.value })}
								maxLength={100}
								required
								placeholder="Databases"
								className="input w-full mt-1"
							/>
						</label>
						<div>
							<label className="block text-sm font-medium text-secondary-700 dark:text-white">
								Packages
								<textarea
									value={form.packages}
									onChange={(e) => set({ packages: e.target.value })}
									rows={4}
									spellCheck={false}
									placeholder={"postgresql*\ndocker-ce"}
									className="mt-1 w-full font-mono text-sm px-3 py-2 border border-secondary-300 dark:border-secondary-600 rounded-md bg-white dark:bg-secondary-900 text-secondary-900 dark:text-white focus:ring-2 focus:ring-primary-500 focus:border-transparent"
								/>
							</label>
							<p className="mt-1 text-xs text-secondary-500 dark:text-secondary-400">
								One package per line. * stands for any characters, so
								postgresql* also covers postgresql-16.
							</p>
						</div>
						<Check
							label="Apply to all Linux hosts"
							hint="Also to hosts that are added later."
							checked={form.allHosts}
							onChange={(e) => set({ allHosts: e.target.checked })}
						/>
						{!form.allHosts && (
							<TargetFields
								hosts={selectable}
								hostGroups={hostGroups}
								hostIds={hostIds}
								groupIds={groupIds}
								onChange={set}
							/>
						)}
						<div className="flex justify-end gap-3">
							<button type="button" onClick={onClose} className="btn-outline">
								Cancel
							</button>
							<button
								type="submit"
								className="btn-primary"
								disabled={incomplete || save.isPending}
							>
								{exclusion ? "Save" : "Create"}
							</button>
						</div>
					</form>
				</div>
			</div>
		</ModalPortal>
	);
};

export default ExclusionModal;
