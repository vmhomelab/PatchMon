export const DEFAULT_DISK_THRESHOLD = 90;

/** Reads the low disk space threshold (percent) from its alert config. */
export const diskThresholdFromConfig = (config) => {
	const parsed = Number.parseInt(config?.metadata?.threshold, 10);
	return Number.isFinite(parsed) && parsed > 0
		? parsed
		: DEFAULT_DISK_THRESHOLD;
};

/** "full" matches the server's alert rule; "filling" is the 10 points below it. */
export const diskUsageLevel = (percent, threshold) => {
	if (percent > threshold) return "full";
	if (percent > threshold - 10) return "filling";
	return "ok";
};

export const formatDiskPercent = (percent) => `${Number(percent.toFixed(1))}%`;

export const formatDiskBytes = (bytes) => {
	const units = ["B", "KB", "MB", "GB", "TB", "PB"];
	let value = bytes || 0;
	let unit = 0;
	while (value >= 1024 && unit < units.length - 1) {
		value /= 1024;
		unit++;
	}
	return `${value.toFixed(value < 10 && unit > 0 ? 1 : 0)} ${units[unit]}`;
};
