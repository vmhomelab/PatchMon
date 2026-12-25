import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import RunDetail from "../../pages/patching/RunDetail";
import { patchingAPI } from "../../utils/patchingApi";

vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));

const RUN = {
	id: "r1",
	host_id: "h1",
	hosts: { friendly_name: "web-01", os_type: "ubuntu" },
	patch_type: "patch_all",
	status: "completed",
	dry_run: false,
	shell_output: "0 upgraded, 0 newly installed",
	started_at: "2026-12-24T09:45:40Z",
	completed_at: "2026-12-24T09:46:42Z",
};

const renderRun = (run) => {
	vi.spyOn(patchingAPI, "getRunById").mockResolvedValue({ ...RUN, ...run });
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<MemoryRouter initialEntries={["/patching/runs/r1"]}>
				<Routes>
					<Route path="/patching/runs/:id" element={<RunDetail />} />
				</Routes>
			</MemoryRouter>
		</QueryClientProvider>,
	);
};

describe("RunDetail", () => {
	afterEach(() => vi.restoreAllMocks());

	it("shows a patch-all run and the user who started it", async () => {
		renderRun({ triggered_by_username: "admin" });
		expect(await screen.findByText("Run on web-01")).toBeInTheDocument();
		expect(screen.getByText("admin")).toBeInTheDocument();
		expect(
			screen.getByText("0 upgraded, 0 newly installed"),
		).toBeInTheDocument();
	});

	it("names the schedule that started a run", async () => {
		renderRun({ schedule_name: "Sunday" });
		expect(await screen.findByText("Schedule: Sunday")).toBeInTheDocument();
	});

	it("shows what the scripts of a run printed", async () => {
		renderRun({
			status: "failed",
			scripts: [
				{
					phase: "before",
					set_name: "Backup",
					status: "failed",
					exit_code: 3,
					script: "backup.sh",
					output: "disk full",
				},
				{
					phase: "after",
					set_name: "Backup",
					status: "pending",
					output_hidden: true,
				},
			],
		});
		expect(await screen.findByText("Scripts: Backup")).toBeInTheDocument();
		expect(screen.getByText("Exit code 3")).toBeInTheDocument();
		expect(screen.getByText("disk full")).toBeInTheDocument();
		expect(screen.getByText("Not run")).toBeInTheDocument();
		expect(screen.getByText(/Your role may not see/)).toBeInTheDocument();
	});

	it("waits for the script after patching when a run was stopped", async () => {
		const scripts = [{ phase: "after", set_name: "Check", status: "pending" }];
		renderRun({
			status: "cancelled",
			completed_at: new Date().toISOString(),
			scripts,
		});
		expect(await screen.findByText("Waiting")).toBeInTheDocument();
	});

	it("shows why there is no snapshot", async () => {
		renderRun({
			status: "failed",
			snapshot: {
				status: "failed",
				keep_days: 3,
				required: true,
				error_message: "Proxmox: storage is full",
			},
		});
		expect(
			await screen.findByText("No snapshot could be taken."),
		).toBeInTheDocument();
		expect(screen.getByText("Proxmox: storage is full")).toBeInTheDocument();
	});
});
