import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import Inventory from "../../pages/Inventory";
import { formatInstallDate, inventoryAPI } from "../../utils/api";

const auth = vi.hoisted(() => ({ canExport: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({
		canExportData: () => auth.canExport,
		canViewHosts: () => true,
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
				<Inventory />
			</MemoryRouter>
		</QueryClientProvider>,
	);

describe("Inventory", () => {
	let list;
	beforeEach(() => {
		auth.canExport = true;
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
