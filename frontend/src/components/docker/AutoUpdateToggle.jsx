import { useMutation, useQueryClient } from "@tanstack/react-query";
import { CalendarClock } from "lucide-react";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { dockerAPI, formatError } from "../../utils/api";

// These never get an update, so there is nothing to automate.
const NEVER_UPDATED = ["pinned", "local_build"];

export const AUTO_UPDATE_FAILED =
	"The last automatic update failed, so it waits for a newer image. To retry this one, update the container by hand.";

const colour = (container) => {
	if (!container.auto_update)
		return "border-secondary-300 dark:border-secondary-600 text-secondary-600 dark:text-secondary-300";
	return container.auto_update_failed
		? "border-warning-500 bg-warning-100 dark:bg-warning-900 text-warning-800 dark:text-warning-200"
		: "border-primary-600 bg-primary-600 text-white";
};

/** Switches automatic updates of one container on and off. */
const AutoUpdateToggle = ({ container }) => {
	const queryClient = useQueryClient();
	const toast = useToast();
	const { canManageDocker } = useAuth();
	const on = Boolean(container.auto_update);

	const change = useMutation({
		mutationFn: () => dockerAPI.setAutoUpdate(container.id, !on),
		onSuccess: () => {
			toast.success(
				on
					? `${container.name} is no longer updated automatically`
					: `${container.name} is now updated automatically`,
			);
			queryClient.invalidateQueries({ queryKey: ["docker"] });
		},
		onError: (err) => toast.error(formatError(err)),
	});

	if (
		!on &&
		(!canManageDocker() || NEVER_UPDATED.includes(container.update_status))
	) {
		return null;
	}
	return (
		<button
			type="button"
			role="switch"
			aria-checked={on}
			aria-label={`Update ${container.name} automatically`}
			title={
				on && container.auto_update_failed
					? AUTO_UPDATE_FAILED
					: `Automatic updates are ${on ? "on" : "off"}`
			}
			disabled={change.isPending || !canManageDocker()}
			onClick={() => change.mutate()}
			className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium disabled:cursor-not-allowed ${colour(container)}`}
		>
			<CalendarClock className="h-3.5 w-3.5" />
			Auto {on ? "on" : "off"}
		</button>
	);
};

export default AutoUpdateToggle;
