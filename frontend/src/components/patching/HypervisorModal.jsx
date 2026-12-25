import { useMutation, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useState } from "react";
import { useToast } from "../../contexts/ToastContext";
import { formatDate, formatError } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";
import ModalPortal from "../ui/ModalPortal";
import { Check } from "./ScheduleTimeFields";

export const KINDS = {
	proxmox: {
		label: "Proxmox VE",
		url: "https://pve.example.com:8006",
		username: "API token ID",
		usernameExample: "patchmon@pve!snapshots",
		secret: "Token secret",
		hint: "The token needs the privileges VM.Audit and VM.Snapshot on the VMs. If privilege separation is on, give them to the user and to the token. Add a cluster only once, through any of its nodes.",
	},
	vsphere: {
		label: "VMware vSphere",
		url: "https://vcenter.example.com",
		username: "User name",
		usernameExample: "patchmon@vsphere.local",
		secret: "Password",
		hint: "The account needs to see the VMs and the privileges to create and remove snapshots. Enter the vCenter, or a single ESXi host. The free ESXi license does not allow snapshots through the API.",
	},
};

const groupHex = (hex) => hex.toUpperCase().match(/../g).join(":");

const HypervisorModal = ({ hypervisor, onClose }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const [form, setForm] = useState(() => ({
		name: hypervisor?.name ?? "",
		kind: hypervisor?.kind ?? "proxmox",
		url: hypervisor?.url ?? "",
		username: hypervisor?.username ?? "",
		secret: "",
		cert_fingerprint: hypervisor?.cert_fingerprint ?? "",
	}));
	const [certificate, setCertificate] = useState(null);
	const [trusted, setTrusted] = useState(false);
	const change = (values) => setForm((f) => ({ ...f, ...values }));
	const kind = KINDS[form.kind];
	const secretNeeded =
		!hypervisor ||
		form.url !== hypervisor.url ||
		form.username !== hypervisor.username;

	const changeUrl = (url) => {
		// Another server has another certificate.
		setCertificate(null);
		setTrusted(false);
		change({
			url,
			cert_fingerprint:
				url === hypervisor?.url ? hypervisor.cert_fingerprint : "",
		});
	};

	const save = useMutation({
		mutationFn: async () => {
			const data = {
				...form,
				cert_fingerprint:
					certificate && trusted
						? certificate.fingerprint
						: form.cert_fingerprint,
			};
			if (hypervisor) {
				await patchingAPI.updateHypervisor(hypervisor.id, data);
			} else {
				await patchingAPI.createHypervisor(data);
			}
		},
		onSuccess: () => {
			toast.success("The connection works and was saved");
			onClose(true);
		},
		onError: (err) => {
			const found = err.response?.data?.certificate;
			if (found) {
				setCertificate(found);
				setTrusted(false);
			} else {
				toast.error(formatError(err));
			}
		},
		onSettled: () =>
			queryClient.invalidateQueries({ queryKey: ["patching-hypervisors"] }),
	});

	return (
		<ModalPortal>
			<div className="fixed inset-0 z-[120] flex items-center justify-center p-4 bg-black/50">
				<div
					role="dialog"
					aria-modal="true"
					aria-labelledby="hypervisor-title"
					className="bg-white dark:bg-secondary-800 rounded-lg shadow-xl max-w-xl w-full max-h-[90vh] overflow-y-auto"
				>
					<div className="flex items-center justify-between p-4 border-b border-secondary-200 dark:border-secondary-600">
						<h3
							id="hypervisor-title"
							className="text-lg font-semibold text-secondary-900 dark:text-white"
						>
							{hypervisor ? "Edit connection" : "Add connection"}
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
						{!hypervisor && (
							<fieldset className="flex flex-wrap gap-2">
								<legend className="sr-only">Type</legend>
								{Object.entries(KINDS).map(([id, { label }]) => (
									<button
										key={id}
										type="button"
										aria-pressed={form.kind === id}
										onClick={() => change({ kind: id })}
										className={`text-sm ${form.kind === id ? "btn-primary" : "btn-outline"}`}
									>
										{label}
									</button>
								))}
							</fieldset>
						)}
						<p className="text-sm text-secondary-600 dark:text-secondary-300">
							{kind.hint}
						</p>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Name
							<input
								type="text"
								value={form.name}
								onChange={(e) => change({ name: e.target.value })}
								maxLength={100}
								required
								placeholder={kind.label}
								className="input w-full mt-1"
							/>
						</label>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							Address
							<input
								type="text"
								value={form.url}
								onChange={(e) => changeUrl(e.target.value)}
								required
								placeholder={kind.url}
								className="input w-full mt-1"
							/>
						</label>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							{kind.username}
							<input
								type="text"
								value={form.username}
								onChange={(e) => change({ username: e.target.value })}
								required
								autoComplete="off"
								placeholder={kind.usernameExample}
								className="input w-full mt-1"
							/>
						</label>
						<label className="block text-sm font-medium text-secondary-700 dark:text-white">
							{kind.secret}
							<input
								type="password"
								value={form.secret}
								onChange={(e) => change({ secret: e.target.value })}
								required={secretNeeded}
								autoComplete="new-password"
								placeholder={secretNeeded ? "" : "Unchanged"}
								className="input w-full mt-1"
							/>
						</label>
						{certificate && (
							<div
								role="alert"
								className="rounded-lg bg-warning-50 dark:bg-warning-900/30 border border-warning-200 dark:border-warning-600 p-3 space-y-2 text-sm text-warning-800 dark:text-warning-200"
							>
								<p>
									{form.cert_fingerprint
										? "The certificate of the server has changed."
										: "The certificate of the server is self-signed or not valid for this address."}{" "}
									Compare the SHA-256 fingerprint with the one the server shows,
									then confirm it.
								</p>
								<p className="font-mono text-xs break-all">
									{groupHex(certificate.fingerprint)}
								</p>
								<p className="text-xs break-words">
									{certificate.subject}, valid until{" "}
									{formatDate(certificate.not_after)}
								</p>
								<Check
									label="I trust this certificate"
									checked={trusted}
									onChange={(e) => setTrusted(e.target.checked)}
								/>
							</div>
						)}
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
								disabled={save.isPending || (certificate && !trusted)}
							>
								{save.isPending ? "Connecting..." : "Connect and save"}
							</button>
						</div>
					</form>
				</div>
			</div>
		</ModalPortal>
	);
};

export default HypervisorModal;
