import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import SchedulesTab from "../../components/patching/SchedulesTab";
import { adminHostsAPI, hostGroupsAPI } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";

const auth = vi.hoisted(() => ({
	hosts: true,
	patching: true,
	scripts: true,
}));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({
		canManageHosts: () => auth.hosts,
		canManagePatching: () => auth.patching,
		canRunScripts: () => auth.scripts,
	}),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));
vi.mock("../../contexts/ConfirmContext", () => ({
	useConfirm: () => async () => true,
}));
vi.mock("../../contexts/SettingsContext", () => ({
	useSettings: () => ({ settings: { timezone: "Europe/Berlin" } }),
}));

const SCHEDULE = {
	id: "s1",
	name: "Sunday",
	enabled: true,
	cron_expr: "0 3 * * 0",
	host_ids: ["h1", "deleted"],
	host_group_ids: [],
	security_only: false,
	include_apps: true,
	reboot_if_needed: true,
	start_window_minutes: 240,
	snapshot_keep_days: 4,
	snapshot_optional: true,
	next_run_at: "2027-01-17T02:00:00Z",
	last_run_at: "2027-01-10T02:00:00Z",
	last_result: {
		started: 1,
		up_to_date: 0,
		skipped: [{ host_id: "h2", host_name: "nas", reason: "Busy" }],
	},
};

const renderTab = () =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<SchedulesTab />
		</QueryClientProvider>,
	);

describe("SchedulesTab", () => {
	beforeEach(() => {
		Object.assign(auth, { hosts: true, patching: true, scripts: true });
		vi.spyOn(patchingAPI, "getSchedules").mockResolvedValue([SCHEDULE]);
		vi.spyOn(patchingAPI, "getScriptSets").mockResolvedValue([
			{ id: "set1", name: "Backup", has_unix: true, has_windows: false },
		]);
		vi.spyOn(patchingAPI, "getHypervisors").mockResolvedValue([
			{ id: "p1", name: "Home", kind: "proxmox" },
		]);
		vi.spyOn(hostGroupsAPI, "list").mockResolvedValue({
			data: [{ id: "g1", name: "Docker hosts" }],
		});
		vi.spyOn(adminHostsAPI, "list").mockResolvedValue({
			data: {
				data: [{ id: "h1", friendly_name: "web-01", os_type: "Ubuntu" }],
			},
		});
	});

	it("creates a weekly schedule for a group", async () => {
		const create = vi
			.spyOn(patchingAPI, "createSchedule")
			.mockResolvedValue({});
		renderTab();
		const open = screen.getByRole("button", { name: "Create schedule" });
		await waitFor(() => expect(open).toBeEnabled());
		fireEvent.click(open);
		const submit = screen.getByRole("button", { name: "Create" });
		fireEvent.change(screen.getByLabelText("Name"), {
			target: { value: "Nightly" },
		});
		expect(submit).toBeDisabled();
		fireEvent.click(screen.getByLabelText("Docker hosts"));
		fireEvent.click(screen.getByLabelText("Wed"));
		fireEvent.change(
			await screen.findByLabelText("Scripts before and after patching"),
			{ target: { value: "set1" } },
		);
		expect(
			screen.getByText(/Windows hosts are patched without a script/),
		).toBeInTheDocument();
		fireEvent.click(await screen.findByLabelText(/Take a snapshot of the VM/));
		fireEvent.change(screen.getByLabelText("Delete the snapshot after"), {
			target: { value: "7" },
		});
		fireEvent.click(submit);
		await waitFor(() =>
			expect(create).toHaveBeenCalledWith({
				name: "Nightly",
				enabled: true,
				cron_expr: "0 3 * * 0,3",
				host_ids: [],
				host_group_ids: ["g1"],
				security_only: true,
				include_apps: false,
				reboot_if_needed: false,
				start_window_minutes: 120,
				script_set_id: "set1",
				snapshot_keep_days: 7,
				snapshot_optional: false,
			}),
		);
	});

	it("keeps the settings when editing and drops deleted hosts", async () => {
		const update = vi
			.spyOn(patchingAPI, "updateSchedule")
			.mockResolvedValue({});
		renderTab();
		const edit = await screen.findByRole("button", { name: "Edit Sunday" });
		await waitFor(() => expect(edit).toBeEnabled());
		fireEvent.click(edit);
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		await waitFor(() =>
			expect(update).toHaveBeenCalledWith(
				"s1",
				expect.objectContaining({
					cron_expr: "0 3 * * 0",
					host_ids: ["h1"],
					include_apps: true,
					reboot_if_needed: true,
					start_window_minutes: 240,
					snapshot_keep_days: 4,
					snapshot_optional: true,
				}),
			),
		);
	});

	it("shows why hosts were skipped and starts a schedule on demand", async () => {
		const run = vi.spyOn(patchingAPI, "runSchedule").mockResolvedValue({});
		renderTab();
		expect(await screen.findByText("nas: Busy")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Run now" }));
		await waitFor(() => expect(run).toHaveBeenCalledWith("s1"));
	});

	it("offers only what the role may do", async () => {
		auth.hosts = false;
		const { unmount } = renderTab();
		expect(
			await screen.findByRole("button", { name: "Run now" }),
		).toBeDisabled();
		unmount();
		auth.patching = false;
		renderTab();
		expect(await screen.findByText("nas: Busy")).toBeInTheDocument();
		expect(screen.queryByRole("button")).toBeNull();
	});

	it("starts a schedule with scripts only for roles that may run them", async () => {
		auth.scripts = false;
		patchingAPI.getSchedules.mockResolvedValue([
			{ ...SCHEDULE, script_set_id: "set1" },
		]);
		renderTab();
		expect(await screen.findByText("Scripts: Backup")).toBeInTheDocument();
		expect(screen.getByRole("button", { name: "Run now" })).toBeDisabled();
	});
});
