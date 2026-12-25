import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ServerCrash, X } from "lucide-react";
import { Link } from "react-router-dom";
import { useToast } from "../../contexts/ToastContext";
import { adminHostsAPI, formatDate } from "../../utils/api";

const STATES = {
	failed: "Failed",
	restarting: "Keeps restarting",
	stopped: "Stopped",
	not_enabled: "Stopped, not set to start with the host",
	removed: "No longer installed",
};

/**
 * Lists the services of a host that ran before patching or a restart and do not
 * run now. With a patchRunId it lists only those found after that run.
 */
const ServicesDownBanner = ({ hostId, patchRunId, canManage = false }) => {
	const toast = useToast();
	const queryClient = useQueryClient();
	const queryKey = ["host-services-down", hostId];
	const { data } = useQuery({
		queryKey,
		queryFn: () =>
			adminHostsAPI.servicesDown(hostId).then((res) => res.data.services),
		enabled: Boolean(hostId),
		refetchInterval: 30000,
	});
	const dismiss = useMutation({
		mutationFn: (name) => adminHostsAPI.dismissServiceDown(hostId, name),
		onError: (error) => {
			toast.error(
				error.response?.data?.error || "The service could not be dismissed",
			);
		},
		onSettled: () => queryClient.invalidateQueries({ queryKey }),
	});

	const services = (data ?? []).filter(
		(s) => !patchRunId || s.patch_run_id === patchRunId,
	);
	if (services.length === 0) return null;

	return (
		<div
			role="alert"
			className="p-3 sm:p-4 mb-4 bg-danger-50 dark:bg-danger-900/20 border border-danger-200 dark:border-danger-700 rounded-lg"
		>
			<div className="flex items-start gap-2">
				<ServerCrash className="h-5 w-5 text-danger-600 dark:text-danger-400 flex-shrink-0 mt-0.5" />
				<div className="flex-1 min-w-0">
					<p className="text-sm font-medium text-danger-800 dark:text-danger-200">
						{services.length === 1
							? "A service that ran before does not run now"
							: `${services.length} services that ran before do not run now`}
					</p>
					<ul className="mt-2 divide-y divide-danger-200 dark:divide-danger-800">
						{services.map((s) => (
							<li key={s.name} className="flex items-center gap-3 py-2">
								<div className="flex-1 min-w-0 text-sm text-danger-700 dark:text-danger-300">
									<p className="break-words">
										<span className="font-medium">{s.name}</span>
										{s.display_name && s.display_name !== s.name && (
											<span> ({s.display_name})</span>
										)}
										: {STATES[s.state] ?? s.state}
									</p>
									<p className="text-xs">
										{s.trigger === "restart" ? (
											"After a restart"
										) : s.patch_run_id && !patchRunId ? (
											<Link
												to={`/patching/runs/${s.patch_run_id}`}
												className="underline"
											>
												After patching
											</Link>
										) : (
											"After patching"
										)}
										, {formatDate(s.detected_at)}
									</p>
								</div>
								{canManage && (
									<button
										type="button"
										onClick={() => dismiss.mutate(s.name)}
										disabled={dismiss.isPending}
										aria-label={`Dismiss ${s.name}`}
										title="Hide this until the service goes down again"
										className="btn-outline flex items-center gap-2 text-sm flex-shrink-0 disabled:opacity-50"
									>
										<X className="h-4 w-4" />
										Dismiss
									</button>
								)}
							</li>
						))}
					</ul>
					<p className="text-xs text-danger-700 dark:text-danger-300 mt-1">
						A service disappears from this list by itself about a minute after
						it runs again.
					</p>
				</div>
			</div>
		</div>
	);
};

export default ServicesDownBanner;
