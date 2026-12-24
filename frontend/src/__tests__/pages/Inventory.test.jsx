import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Inventory from "../../pages/Inventory";
import InventoryHost from "../../pages/InventoryHost";
import {
	alertsAPI,
	dashboardAPI,
	formatInstallDate,
	inventoryAPI,
} from "../../utils/api";

const auth = vi.hoisted(() => ({ canExport: true, canViewHosts: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({
		canExportData: () => auth.canExport,
		canViewHosts: () => auth.canViewHosts,
	}),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));

const ITEM = {
	package_id: "p1",
	name: "7-Zip",
	version: "24.08",
	available_version: "26.00",
	needs_update: true,
	is_security_update: false,
	installed_at: "2025-03-04",
	publisher: "Igor Pavlov",
	host_id: "h1",
	host_name: "srv-win-01",
	os_type: "Windows Server 2022",
	repository: null,
};

const renderPage = (url = "/inventory") =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<MemoryRouter initialEntries={[url]}>
				<Routes>
					<Route path="/inventory" element={<Inventory />} />
					<Route path="/inventory/hosts/:hostId" element={<InventoryHost />} />
				</Routes>
			</MemoryRouter>
		</QueryClientProvider>,
	);

describe("Inventory", () => {
	let list;
	beforeEach(() => {
		auth.canExport = true;
		auth.canViewHosts = true;
		localStorage.clear();
		list = vi.spyOn(inventoryAPI, "list").mockResolvedValue({
			data: {
				items: [ITEM],
				total: 120,
				totals: { programs: 90, installations: 120, hosts: 3, outdated: 7 },
			},
		});
	});

	it("shows software with version, publisher, date and host", async () => {
		renderPage();
		const row = (await screen.findAllByText("7-Zip"))[1].closest("tr");
		expect(row).toHaveTextContent("24.08");
		expect(row).toHaveTextContent("Igor Pavlov");
		expect(row).toHaveTextContent(formatInstallDate("2025-03-04"));
		expect(row).toHaveTextContent("srv-win-01");
		expect(row).toHaveTextContent("Update available");
	});

	it("sorts, filters and returns to the first page", async () => {
		renderPage("/inventory?host=h1");
		await screen.findAllByText("7-Zip");
		expect(list).toHaveBeenLastCalledWith(
			expect.objectContaining({ host: "h1", sort: "name", dir: "asc" }),
		);
		fireEvent.click(screen.getByLabelText("Next page"));
		await waitFor(() =>
			expect(list).toHaveBeenLastCalledWith(
				expect.objectContaining({ page: 2 }),
			),
		);
		fireEvent.click(screen.getByRole("button", { name: "Installed at" }));
		fireEvent.change(screen.getByLabelText("Operating system"), {
			target: { value: "windows" },
		});
		await waitFor(() =>
			expect(list).toHaveBeenLastCalledWith(
				expect.objectContaining({
					page: 1,
					sort: "installedAt",
					platform: "windows",
				}),
			),
		);
	});

	it("filters and sorts from the stat cards", async () => {
		renderPage("/inventory?host=h1");
		await screen.findAllByText("7-Zip");
		const card = (name) => screen.getByRole("button", { name });
		const lastCall = () => list.mock.lastCall[0];

		fireEvent.click(card(/^Updates available/));
		await waitFor(() => expect(lastCall()).toMatchObject({ outdated: true }));
		expect(card(/^Updates available/)).toHaveAttribute("aria-pressed", "true");
		expect(screen.getByLabelText("Only with updates")).toBeChecked();

		fireEvent.click(card(/^Hosts/));
		await waitFor(() =>
			expect(lastCall()).toMatchObject({ sort: "host", outdated: true }),
		);
		fireEvent.click(card(/^Programs/));
		await waitFor(() => expect(lastCall()).toMatchObject({ sort: "name" }));

		fireEvent.change(screen.getByLabelText("Search the inventory"), {
			target: { value: "zip" },
		});
		await waitFor(() => expect(lastCall()).toMatchObject({ search: "zip" }));
		fireEvent.click(card(/^Installations/));
		await waitFor(() =>
			expect(lastCall()).toEqual({
				sort: "name",
				dir: "asc",
				page: 1,
				limit: 50,
			}),
		);
		expect(screen.getByLabelText("Search the inventory")).toHaveValue("");

		fireEvent.click(card(/^Updates available/));
		fireEvent.click(card(/^Updates available/));
		expect(screen.getByLabelText("Only with updates")).not.toBeChecked();
	});

	it("hides the export without can_export_data", async () => {
		auth.canExport = false;
		renderPage();
		await screen.findAllByText("7-Zip");
		expect(screen.queryByText("Export CSV")).not.toBeInTheDocument();
	});
});

describe("Inventory hosts", () => {
	const HOST = {
		id: "h1",
		friendly_name: "srv-win-01",
		os_type: "Windows Server 2022",
		os_version: "21H2",
		cpu_model: "Intel Xeon Gold",
		cpu_cores: 8,
		ram_installed: 32,
		ip: "10.0.0.6",
	};
	let list;
	beforeEach(() => {
		vi.clearAllMocks();
		auth.canViewHosts = true;
		localStorage.clear();
		list = vi
			.spyOn(inventoryAPI, "list")
			.mockResolvedValue({ data: { items: [ITEM], total: 1 } });
		vi.spyOn(inventoryAPI, "hosts").mockResolvedValue({
			data: {
				items: [
					{
						...HOST,
						mac_address: "aa:bb:cc:00:00:06",
						programs: 12,
						outdated: 2,
					},
				],
				total: 1,
			},
		});
		vi.spyOn(alertsAPI, "getAlertConfigByType").mockResolvedValue({
			data: { data: {} },
		});
		vi.spyOn(dashboardAPI, "getHostDetail").mockResolvedValue({
			data: {
				...HOST,
				disk_details: [
					{
						name: "C:",
						mountpoint: "C:",
						size: "99.00GB",
						usedPercent: 48.5,
						totalBytes: 106300440576,
						freeBytes: 54975581388,
					},
				],
				network_interfaces: [
					{
						name: "Ethernet",
						macAddress: "aa:bb:cc:00:00:06",
						status: "up",
						addresses: [{ address: "10.0.0.6", netmask: "/24" }],
					},
					{ name: "Ethernet 2", addresses: null },
				],
			},
		});
	});

	it("leads from the host list to the host with its hardware and software", async () => {
		renderPage();
		fireEvent.click(await screen.findByRole("link", { name: "Hosts" }));
		const link = (
			await screen.findAllByRole("link", { name: /srv-win-01/ })
		)[1];
		const row = link.closest("tr");
		expect(row).toHaveTextContent("Windows Server 2022 21H2");
		expect(row).toHaveTextContent("8 × Intel Xeon Gold");
		expect(row).toHaveTextContent("32.00 GiB");
		expect(row).toHaveTextContent("aa:bb:cc:00:00:06");
		expect(row).toHaveTextContent("2 with updates");

		fireEvent.click(link);
		expect(await screen.findByText(/free of/)).toBeInTheDocument();
		expect(screen.getByText("aa:bb:cc:00:00:06")).toBeInTheDocument();
		expect(screen.getByText("10.0.0.6/24")).toBeInTheDocument();
		expect((await screen.findAllByText("7-Zip")).length).toBeGreaterThan(0);
		expect(list).toHaveBeenLastCalledWith(
			expect.objectContaining({ host: "h1" }),
		);
		expect(
			screen.queryByRole("button", { name: "Host" }),
		).not.toBeInTheDocument();
	});

	it("shows a host that has not reported yet", async () => {
		dashboardAPI.getHostDetail.mockResolvedValue({
			data: {
				id: "h2",
				friendly_name: "new",
				os_type: "unknown",
				status: "pending",
				last_update: "2025-03-04T00:00:00Z",
			},
		});
		renderPage("/inventory/hosts/h2");
		expect(await screen.findByText("No report yet")).toBeInTheDocument();
		expect(
			screen.getByText("This host has not reported any disks."),
		).toBeInTheDocument();
	});

	it("hides the hosts without can_view_hosts", async () => {
		auth.canViewHosts = false;
		renderPage("/inventory?tab=hosts");
		await screen.findAllByText("7-Zip");
		expect(screen.queryByRole("link", { name: "Hosts" })).toBeNull();
		expect(inventoryAPI.hosts).not.toHaveBeenCalled();
	});
});

describe("formatInstallDate", () => {
	it("keeps a bare day on that day in every timezone", () => {
		const expected = new Intl.DateTimeFormat(undefined, {
			timeZone: "UTC",
			dateStyle: "short",
		}).format(new Date(Date.UTC(2025, 2, 4)));
		expect(formatInstallDate("2025-03-04")).toBe(expected);
		expect(formatInstallDate(null)).toBe("");
	});
});
