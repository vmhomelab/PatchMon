import { AlertTriangle, HardDrive } from "lucide-react";
import {
	diskUsageLevel,
	formatDiskBytes,
	formatDiskPercent,
} from "../../utils/diskUsage";

const BAR_COLORS = {
	full: "bg-danger-500",
	filling: "bg-warning-500",
	ok: "bg-primary-600 dark:bg-primary-400",
};

const BADGE_COLORS = {
	full: "bg-danger-100 text-danger-800 dark:bg-danger-900 dark:text-danger-200",
	filling:
		"bg-warning-100 text-warning-800 dark:bg-warning-900 dark:text-warning-200",
	ok: "bg-success-100 text-success-800 dark:bg-success-900 dark:text-success-200",
};

/** Usage of a host's fullest volume, for the hosts table. */
export const DiskUsageBadge = ({ percent, threshold }) => {
	if (typeof percent !== "number")
		return <span className="text-sm text-secondary-400">-</span>;
	const level = diskUsageLevel(percent, threshold);
	return (
		<span
			className={`badge gap-1 ${BADGE_COLORS[level]}`}
			title={
				level === "full"
					? `Low disk space: the fullest volume is above ${threshold}%`
					: "Usage of the fullest volume"
			}
		>
			{level === "full" && <AlertTriangle className="h-3 w-3" />}
			{formatDiskPercent(percent)}
		</span>
	);
};

const Volume = ({ disk, index, threshold }) => {
	const known = typeof disk.usedPercent === "number";
	const level =
		known && !disk.readOnly
			? diskUsageLevel(disk.usedPercent, threshold)
			: "ok";
	return (
		<div className="bg-secondary-50 dark:bg-secondary-700 p-3 rounded-lg">
			<div className="flex items-center gap-2 mb-2">
				<HardDrive className="h-4 w-4 shrink-0 text-secondary-500" />
				<span
					className="font-medium text-secondary-900 dark:text-white text-sm truncate"
					title={disk.mountpoint}
				>
					{disk.mountpoint || disk.name || `Disk ${index + 1}`}
				</span>
				{level === "full" && (
					<span className={`badge gap-1 ml-auto shrink-0 ${BADGE_COLORS.full}`}>
						<AlertTriangle className="h-3 w-3" />
						Low space
					</span>
				)}
			</div>
			{known ? (
				<>
					<div className="flex justify-between gap-2 text-xs text-secondary-600 dark:text-white mb-1">
						<span>
							{formatDiskBytes(disk.freeBytes)} free of{" "}
							{formatDiskBytes(disk.totalBytes)}
						</span>
						<span>{formatDiskPercent(disk.usedPercent)}</span>
					</div>
					<div className="w-full bg-secondary-200 dark:bg-secondary-600 rounded-full h-2">
						<div
							className={`h-2 rounded-full ${BAR_COLORS[level]}`}
							style={{
								width: `${Math.min(Math.max(disk.usedPercent, 0), 100)}%`,
							}}
						/>
					</div>
				</>
			) : (
				disk.size && (
					<p className="text-xs text-secondary-600 dark:text-white">
						Size: {disk.size}
					</p>
				)
			)}
			{disk.mountpoint && disk.name && disk.name !== disk.mountpoint && (
				<p
					className="text-xs text-secondary-500 dark:text-secondary-300 mt-1 truncate"
					title={disk.name}
				>
					{disk.name}
					{disk.readOnly && " (read-only)"}
				</p>
			)}
		</div>
	);
};

/** Volume list for the host page, fullest first. */
export const DiskUsageList = ({ disks, threshold, className }) => {
	const rank = (d) => (d.readOnly ? -1 : (d.usedPercent ?? -1));
	const sorted = [...disks].sort((a, b) => rank(b) - rank(a));
	return (
		<div className={className}>
			{sorted.map((disk, index) => (
				<Volume
					key={`${disk.name ?? ""}-${disk.mountpoint ?? index}`}
					disk={disk}
					index={index}
					threshold={threshold}
				/>
			))}
		</div>
	);
};
