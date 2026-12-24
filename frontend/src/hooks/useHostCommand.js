import { useQuery } from "@tanstack/react-query";
import { hostCommandsAPI, isCommandActive } from "../utils/hostCommandsApi";

const POLL_ACTIVE_MS = 2000;

/** One host command with its output, polled until it has ended. */
export const useHostCommand = (hostId, commandId) =>
	useQuery({
		queryKey: ["host-commands", hostId, "detail", commandId],
		queryFn: () => hostCommandsAPI.get(commandId),
		enabled: Boolean(commandId),
		refetchInterval: (query) =>
			!query.state.data || isCommandActive(query.state.data)
				? POLL_ACTIVE_MS
				: false,
	});
