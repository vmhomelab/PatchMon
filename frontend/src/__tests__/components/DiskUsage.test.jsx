import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { DiskUsageBadge, DiskUsageList } from "../../components/host/DiskUsage";
import {
	diskThresholdFromConfig,
	diskUsageLevel,
	formatDiskBytes,
	formatDiskPercent,
} from "../../utils/diskUsage";

const GB = 1024 ** 3;
const disk = (mountpoint, usedPercent, extra) => ({
	name: `/dev/${mountpoint}`,
	mountpoint,
	totalBytes: 100 * GB,
	freeBytes: (100 - usedPercent) * GB,
	usedPercent,
	...extra,
});

describe("disk usage helpers", () => {
	it("warns only above the threshold, like the server", () => {
		expect(diskUsageLevel(90, 90)).toBe("filling");
		expect(diskUsageLevel(90.1, 90)).toBe("full");
		expect(diskUsageLevel(80, 90)).toBe("ok");
	});

	it("falls back to 90 without a usable threshold", () => {
		expect(diskThresholdFromConfig(undefined)).toBe(90);
		expect(diskThresholdFromConfig({ metadata: { threshold: null } })).toBe(90);
		expect(diskThresholdFromConfig({ metadata: { threshold: 75 } })).toBe(75);
	});

	it("formats sizes and percentages", () => {
		expect(formatDiskPercent(95.02)).toBe("95%");
		expect(formatDiskPercent(90.14)).toBe("90.1%");
		expect(formatDiskBytes(undefined)).toBe("0 B");
		expect(formatDiskBytes(1.5 * GB)).toBe("1.5 GB");
		expect(formatDiskBytes(50 * GB)).toBe("50 GB");
	});
});

describe("DiskUsageList", () => {
	it("lists the fullest volume first and marks only full writable volumes", () => {
		render(
			<DiskUsageList
				disks={[
					disk("media", 100, { readOnly: true }),
					disk("root", 40),
					disk("var", 95),
				]}
				threshold={90}
			/>,
		);
		expect(
			screen.getAllByText(/^(media|root|var)$/).map((el) => el.textContent),
		).toEqual(["var", "root", "media"]);
		expect(screen.getAllByText("Low space")).toHaveLength(1);
		expect(screen.getByText("5.0 GB free of 100 GB")).toBeInTheDocument();
	});

	it("shows the raw size when the usage is unknown", () => {
		render(
			<DiskUsageList
				disks={[{ name: "/dev/sda1", size: "50G" }]}
				threshold={90}
			/>,
		);
		expect(screen.getByText("Size: 50G")).toBeInTheDocument();
	});
});

describe("DiskUsageBadge", () => {
	it("shows a dash without data and a percentage for an empty disk", () => {
		const { rerender } = render(
			<DiskUsageBadge percent={null} threshold={90} />,
		);
		expect(screen.getByText("-")).toBeInTheDocument();
		rerender(<DiskUsageBadge percent={0} threshold={90} />);
		expect(screen.getByText("0%")).toBeInTheDocument();
	});
});
