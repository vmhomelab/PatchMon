import { useQuery } from "@tanstack/react-query";
import { alertsAPI } from "../utils/api";
import { diskThresholdFromConfig } from "../utils/diskUsage";

/** Percentage above which Patchhaven warns about low disk space. */
export const useDiskThreshold = () => {
	const { data } = useQuery({
		queryKey: ["alert-config", "host_disk_usage_exceeded"],
		queryFn: () =>
			alertsAPI
				.getAlertConfigByType("host_disk_usage_exceeded")
				.then((res) => res.data.data),
		staleTime: 5 * 60 * 1000,
		refetchOnWindowFocus: false,
	});
	return diskThresholdFromConfig(data);
};
