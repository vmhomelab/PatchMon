import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Edit, Plus, RefreshCw, Server, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { useAuth } from "../../contexts/AuthContext";
import { useConfirm } from "../../contexts/ConfirmContext";
import { useToast } from "../../contexts/ToastContext";
import { formatDate, formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import AssignVmModal from "./AssignVmModal";
import HypervisorModal, { KINDS } from "./HypervisorModal";
import { useHypervisors } from "./SnapshotFields";

const STATUS = {
	creating: "Being created",
	ready: "Kept",
	failed: "Failed",
	deleting: "Being deleted",
};

const Section = ({ title, action, children }) => (
	<section aria-label={title} className="card p-4 space-y-3">
		<div className="flex flex-wrap items-center justify-between gap-3">
			<h3 className="font-medium text-secondary-900 dark:text-white">
				{title}
			</h3>
			{action}
		</div>
		{children}
	</section>
);

const Muted = ({ children }) => (
	<p className="text-sm text-secondary-500 dark:text-secondary-400">
		{children}
	</p>
);

const Problem = ({ children }) => (
	<p className="text-sm text-danger-600 dark:text-danger-400 break-words">
		{children}
	</p>
);

const Table = ({ head, children }) => (
	<div className="overflow-x-auto">
		<table className="min-w-full text-sm text-secondary-900 dark:text-white">
			<thead>
				<tr className="text-left text-xs text-secondary-500 dark:text-secondary-400">
					{head.map((label) => (
						<th key={label} className="py-2 pr-4 font-medium">
							{label || <span className="sr-only">Actions</span>}
						</th>
					))}
				</tr>
			</thead>
			<tbody className="divide-y divide-secondary-200 dark:divide-secondary-600">
				{children}
			</tbody>
		</table>
	</div>
);

const SnapshotsTab = () => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const confirm = useConfirm();
	const { canManageSettings, canManageHosts, canManagePatching } = useAuth();
	const [editing, setEditing] = useState(null); // a connection, or {} for a new one
	const [assigning, setAssigning] = useState(null); // a host

	const { data: hypervisors = [], isLoading, error } = useHypervisors();
	const connected = hypervisors.length > 0;
	const { data: hosts = [] } = useQuery({
		queryKey: ["patching-host-vms"],
		queryFn: patchingAPI.getHostVms,
		enabled: connected,
	});
	const { data: snapshots = [] } = useQuery({
		queryKey: ["patching-snapshots"],
		queryFn: patchingAPI.getSnapshots,
		enabled: connected,
		refetchInterval: 15 * 1000,
	});

	const refresh = () => {
		for (const key of ["hypervisors", "host-vms", "vms", "snapshots"]) {
			queryClient.invalidateQueries({ queryKey: [`patching-${key}`] });
		}
	};
	const onError = (err) => toast.error(formatError(err));
	const match = useMutation({
		mutationFn: patchingAPI.matchHostVms,
		onSuccess: ({ problems }) => {
			if (problems.length > 0) toast.error(problems.join("\n"));
		},
		onError,
		onSettled: refresh,
	});
	const removeHypervisor = useMutation({
		mutationFn: (h) => patchingAPI.deleteHypervisor(h.id),
		onSuccess: () => toast.success("Connection deleted"),
		onError,
		onSettled: refresh,
	});
	const removeSnapshot = useMutation({
		mutationFn: (s) => patchingAPI.deleteSnapshot(s.id),
		onSuccess: () => toast.success("The snapshot is deleted within a minute"),
		onError,
		onSettled: refresh,
	});

	const askDeleteHypervisor = async (h) => {
		const left = h.snapshot_count;
		const ok = await confirm({
			title: "Delete connection",
			message: `Delete the connection "${h.name}"? ${
				left > 0
					? `${left} snapshot${left === 1 ? "" : "s"} of Patchhaven will stay on the server, and you will have to delete ${left === 1 ? "it" : "them"} there. `
					: ""
			}Runs that ask for a snapshot on it will fail.`,
			confirmLabel: "Delete connection",
		});
		if (ok) removeHypervisor.mutate(h);
	};
	const askDeleteSnapshot = async (s) => {
		const ok = await confirm({
			title: "Delete snapshot",
			message: `Delete the snapshot ${s.name} of "${s.vm_name}" now? The VM can then no longer be rolled back to it.`,
			confirmLabel: "Delete snapshot",
		});
		if (ok) removeSnapshot.mutate(s);
	};

	const hypervisorName = (id) => hypervisors.find((h) => h.id === id)?.name;

	return (
		<div className="mt-4 space-y-4">
			<p className="text-sm text-secondary-600 dark:text-secondary-400 max-w-3xl">
				Patchhaven can take a snapshot of a VM on Proxmox VE or VMware vSphere
				before it patches the host, and delete it some days later. Choose this
				when you patch a host or in a schedule. To roll back, use the interface
				of the server.
			</p>
			{error && <Problem>{formatError(error)}</Problem>}

			<Section
				title="Connections"
				action={
					canManageSettings() && (
						<button
							type="button"
							onClick={() => setEditing({})}
							className="btn-primary flex items-center gap-2"
						>
							<Plus className="h-4 w-4" />
							Add connection
						</button>
					)
				}
			>
				{!isLoading && !error && !connected && (
					<Muted>
						No connections yet.
						{!canManageSettings() &&
							" Adding one needs the permission to manage settings."}
					</Muted>
				)}
				{hypervisors.map((h) => (
					<div
						key={h.id}
						className="flex flex-wrap items-center justify-between gap-3"
					>
						<div className="flex items-start gap-3 min-w-0">
							<Server className="h-5 w-5 mt-0.5 shrink-0 text-secondary-500 dark:text-secondary-400" />
							<div className="min-w-0">
								<p className="text-sm font-medium text-secondary-900 dark:text-white break-words">
									{h.name}
								</p>
								<Muted>
									{[KINDS[h.kind].label, h.url].filter(Boolean).join(", ")}
								</Muted>
								{h.last_error && <Problem>{h.last_error}</Problem>}
							</div>
						</div>
						{canManageSettings() && (
							<div className="flex items-center gap-2">
								<button
									type="button"
									onClick={() => setEditing(h)}
									aria-label={`Edit ${h.name}`}
									title="Edit"
									className="btn-outline p-2"
								>
									<Edit className="h-4 w-4" />
								</button>
								<button
									type="button"
									onClick={() => askDeleteHypervisor(h)}
									aria-label={`Delete ${h.name}`}
									title="Delete"
									className="btn-outline p-2 text-danger-600 dark:text-danger-400"
								>
									<Trash2 className="h-4 w-4" />
								</button>
							</div>
						)}
					</div>
				))}
			</Section>

			{connected && (
				<Section title="Snapshots">
					{snapshots.length === 0 ? (
						<Muted>Patchhaven keeps no snapshots at the moment.</Muted>
					) : (
						<Table head={["Host", "Snapshot", "Status", "Delete after", ""]}>
							{snapshots.map((s) => (
								<tr key={s.id}>
									<td className="py-2 pr-4">
										{s.patch_run_id ? (
											<Link
												to={`/patching/runs/${s.patch_run_id}`}
												className="text-primary-600 dark:text-primary-400 hover:underline"
											>
												{s.host_name}
											</Link>
										) : (
											s.host_name
										)}
									</td>
									<td className="py-2 pr-4">
										<code>{s.name}</code>
										<span className="block text-xs text-secondary-500 dark:text-secondary-400">
											{s.vm_name}, {s.hypervisor_name}
										</span>
									</td>
									<td className="py-2 pr-4">
										{STATUS[s.status]}
										{s.error_message && <Problem>{s.error_message}</Problem>}
									</td>
									<td className="py-2 pr-4 whitespace-nowrap">
										{formatDate(s.delete_after)}
									</td>
									<td className="py-2 text-right">
										{canManagePatching() && s.status === "ready" && (
											<button
												type="button"
												onClick={() => askDeleteSnapshot(s)}
												aria-label={`Delete ${s.name}`}
												title="Delete now"
												className="btn-outline p-2 text-danger-600 dark:text-danger-400"
											>
												<Trash2 className="h-4 w-4" />
											</button>
										)}
									</td>
								</tr>
							))}
						</Table>
					)}
				</Section>
			)}

			{connected && (
				<Section
					title="Which VM a host runs in"
					action={
						canManageHosts() && (
							<button
								type="button"
								onClick={() => match.mutate()}
								disabled={match.isPending}
								className="btn-outline flex items-center gap-2 text-sm"
							>
								<RefreshCw
									className={`h-4 w-4 ${match.isPending ? "animate-spin" : ""}`}
								/>
								Search again
							</button>
						)
					}
				>
					<Muted>
						Patchhaven finds the VM by its MAC address. Choose it yourself where
						that does not work.
					</Muted>
					<Table head={["Host", "VM", ""]}>
						{hosts.map((host) => (
							<tr key={host.host_id}>
								<td className="py-2 pr-4">{host.host_name}</td>
								<td className="py-2 pr-4">
									{host.vm ? (
										<>
											{host.vm.name} ({host.vm.ref})
											<span className="block text-xs text-secondary-500 dark:text-secondary-400">
												{hypervisorName(host.vm.hypervisor_id)}
												{host.vm.manual && ", chosen by hand"}
											</span>
										</>
									) : (
										<span className="text-secondary-500 dark:text-secondary-400">
											Not found
										</span>
									)}
								</td>
								<td className="py-2 text-right">
									{canManageHosts() && (
										<button
											type="button"
											onClick={() => setAssigning(host)}
											aria-label={`Choose the VM of ${host.host_name}`}
											title="Choose VM"
											className="btn-outline p-2"
										>
											<Edit className="h-4 w-4" />
										</button>
									)}
								</td>
							</tr>
						))}
					</Table>
				</Section>
			)}

			{editing && (
				<HypervisorModal
					hypervisor={editing.id ? editing : null}
					onClose={(saved) => {
						setEditing(null);
						if (saved && canManageHosts()) match.mutate();
					}}
				/>
			)}
			{assigning && (
				<AssignVmModal
					host={assigning}
					onClose={(saved) => {
						setAssigning(null);
						if (saved) refresh();
					}}
				/>
			)}
		</div>
	);
};

export default SnapshotsTab;
