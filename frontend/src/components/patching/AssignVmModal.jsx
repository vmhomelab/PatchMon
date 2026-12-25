import { useMutation, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import ModalPortal from "../ui/ModalPortal";

const AUTOMATIC = "";
const keyOf = (vm) => `${vm.hypervisor_id}/${vm.ref}`;

// Chooses by hand which VM a host runs in.
const AssignVmModal = ({ host, onClose }) => {
	const toast = useToast();
	const [selected, setSelected] = useState(
		host.vm?.manual ? keyOf(host.vm) : AUTOMATIC,
	);
	const { data, isLoading, error } = useQuery({
		queryKey: ["patching-vms"],
		queryFn: patchingAPI.getVms,
		staleTime: 60 * 1000,
	});
	const vms = data?.vms || [];
	const current = host.vm?.manual ? { ...host.vm } : null;
	// A chosen VM that no longer exists must not look like another choice.
	const options =
		current && !vms.some((vm) => keyOf(vm) === keyOf(current))
			? [current, ...vms]
			: vms;

	const save = useMutation({
		mutationFn: async () => {
			if (selected === AUTOMATIC) {
				await patchingAPI.resetHostVm(host.host_id);
				await patchingAPI.matchHostVms();
				return;
			}
			const vm = options.find((o) => keyOf(o) === selected);
			await patchingAPI.setHostVm(host.host_id, vm.hypervisor_id, vm.ref);
		},
		onSuccess: () => onClose(true),
		onError: (err) => toast.error(formatError(err)),
	});

	return (
		<ModalPortal>
			<div className="fixed inset-0 z-[120] flex items-center justify-center p-4 bg-black/50">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="assign-vm-title"
					className="bg-white dark:bg-secondary-800 rounded-lg shadow-xl max-w-lg w-full"
				>
					<div className="flex items-center justify-between p-4 border-b border-secondary-200 dark:border-secondary-600">
						<h3
							id="assign-vm-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white break-words min-w-0"
						>
							VM of {host.host_name}
						</h3>
						<button
							type="button"
							onClick={() => onClose(false)}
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
							VM
							<select
								value={selected}
								onChange={(e) => setSelected(e.target.value)}
								disabled={isLoading}
								className="input w-full mt-1"
							>
								<option value={AUTOMATIC}>
									{isLoading ? "Loading..." : "Find by MAC address"}
								</option>
								{options.map((vm) => (
									<option key={keyOf(vm)} value={keyOf(vm)}>
										{vm.name} ({vm.ref}
										{vm.hypervisor_name && `, ${vm.hypervisor_name}`})
									</option>
								))}
							</select>
						</label>
						{[error && formatError(error), ...(data?.problems || [])]
							.filter(Boolean)
							.map((problem) => (
								<p
									key={problem}
									className="text-sm text-danger-600 dark:text-danger-400 break-words"
								>
									{problem}
								</p>
							))}
						<div className="flex justify-end gap-3">
							<button
								type="button"
								onClick={() => onClose(false)}
								className="btn-outline"
							>
								Cancel
							</button>
							<button
								type="submit"
								className="btn-primary"
								disabled={isLoading || save.isPending}
							>
								Save
							</button>
						</div>
					</form>
				</div>
			</div>
		</ModalPortal>
	);
};

export default AssignVmModal;
