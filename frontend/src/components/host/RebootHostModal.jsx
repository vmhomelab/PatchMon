import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Power } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { hostCommandsAPI } from "../../utils/hostCommandsApi";
import ModalPortal from "../ui/ModalPortal";

const DELAY_OPTIONS = [
	[5, "Immediately"],
	[30, "In 30 seconds"],
	[300, "In 5 minutes"],
	[900, "In 15 minutes"],
	[3600, "In 1 hour"],
];

const RebootHostModal = ({ host, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [delay, setDelay] = useState(30);

	const reboot = useMutation({
		mutationFn: () => hostCommandsAPI.reboot([host.id], delay),
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["host-commands", host.id] });
			toast.success(`Restart of ${host.friendly_name} requested`);
			onClose();
		},
		onError: (err) => toast.error(formatError(err)),
	});

	return (
		<ModalPortal>
			<div className="fixed inset-0 bg-black bg-opacity-50 flex items-center justify-center z-[120] p-4">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="reboot-title"
					className="bg-white dark:bg-secondary-800 rounded-lg p-6 w-full max-w-md"
				>
					<div className="flex items-center gap-3 mb-4">
						<div className="w-10 h-10 bg-warning-100 dark:bg-warning-900 rounded-full flex items-center justify-center flex-shrink-0">
							<Power className="h-5 w-5 text-warning-600 dark:text-warning-400" />
						</div>
						<h3
							id="reboot-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							Reboot {host.friendly_name}?
						</h3>
					</div>
					<p className="text-sm text-secondary-700 dark:text-white mb-4">
						All programs and containers on the host are stopped, and unsaved
						work of signed-in users is lost. The agent refuses while a patch run
						or another command is running.
					</p>
					<label
						htmlFor="reboot-delay"
						className="block text-sm font-medium text-secondary-700 dark:text-white mb-1"
					>
						When
					</label>
					<select
						id="reboot-delay"
						value={delay}
						onChange={(e) => setDelay(Number(e.target.value))}
						className="input w-full mb-6"
					>
						{DELAY_OPTIONS.map(([seconds, label]) => (
							<option key={seconds} value={seconds}>
								{label}
							</option>
						))}
					</select>
					<div className="flex justify-end gap-3">
						<button
							type="button"
							onClick={onClose}
							className="btn-outline"
							disabled={reboot.isPending}
						>
							Cancel
						</button>
						<button
							type="button"
							onClick={() => reboot.mutate()}
							className="btn-danger"
							disabled={reboot.isPending}
						>
							{reboot.isPending ? "Requesting..." : "Reboot"}
						</button>
					</div>
				</div>
			</div>
		</ModalPortal>
	);
};

export default RebootHostModal;
