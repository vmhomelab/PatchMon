import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import RemoteActionsTab from "../../pages/hostdetail/RemoteActionsTab";
import { hostCommandsAPI } from "../../utils/hostCommandsApi";

const auth = vi.hoisted(() => ({ scripts: true, hosts: true, patching: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({
		canRunScripts: () => auth.scripts,
		canManageHosts: () => auth.hosts,
		canManagePatching: () => auth.patching,
		hasModule: () => true,
	}),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn(), warning: vi.fn() }),
}));

const HOST = { id: "h1", friendly_name: "srv-win-01" };
const COMMAND = {
	id: "c1",
	kind: "powershell",
	status: "running",
	created_at: "2026-01-01T00:00:00Z",
};

const renderTab = (props = {}) =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<RemoteActionsTab host={HOST} isConnected isWindows {...props} />
		</QueryClientProvider>,
	);

describe("RemoteActionsTab", () => {
	beforeEach(() => {
		Object.assign(auth, { scripts: true, hosts: true, patching: true });
		vi.spyOn(hostCommandsAPI, "list").mockResolvedValue({
			commands: [COMMAND],
		});
		vi.spyOn(hostCommandsAPI, "get").mockResolvedValue({
			...COMMAND,
			output: "hello from the host\n",
			script: "hostname",
		});
		vi.spyOn(hostCommandsAPI, "installedUpdates").mockResolvedValue({
			updates: [
				{
					package_id: "p1",
					kb: "KB5005565",
					is_security_update: true,
					installed_at: "2021-09-14",
				},
			],
			blocked: [{ kb: "KB5000001", blocked_at: "2026-01-01T00:00:00Z" }],
		});
	});

	it("runs a script and shows its live output with a stop button", async () => {
		const run = vi
			.spyOn(hostCommandsAPI, "runPowerShell")
			.mockResolvedValue({ commands: [{ id: "c1" }] });
		renderTab();
		fireEvent.change(screen.getByLabelText("PowerShell script"), {
			target: { value: "hostname" },
		});
		fireEvent.click(screen.getByRole("button", { name: "Run" }));
		expect(await screen.findByTestId("command-output")).toHaveTextContent(
			"hello from the host",
		);
		expect(run).toHaveBeenCalledWith(["h1"], "hostname", 600);
		expect(screen.getByRole("button", { name: "Stop" })).toBeEnabled();
	});

	it("uninstalls an update and blocks it by default", async () => {
		const uninstall = vi
			.spyOn(hostCommandsAPI, "uninstallUpdate")
			.mockResolvedValue({ commands: [{ id: "c2" }], rejected: [] });
		renderTab();
		fireEvent.click(await screen.findByRole("button", { name: "Uninstall" }));
		fireEvent.click(screen.getByRole("button", { name: "Uninstall update" }));
		await waitFor(() =>
			expect(uninstall).toHaveBeenCalledWith(["h1"], "KB5005565", true),
		);
	});

	it("asks before it reboots", async () => {
		const reboot = vi
			.spyOn(hostCommandsAPI, "reboot")
			.mockResolvedValue({ commands: [{ id: "c3" }] });
		renderTab();
		fireEvent.click(screen.getByRole("button", { name: "Reboot host" }));
		expect(reboot).not.toHaveBeenCalled();
		fireEvent.click(screen.getByRole("button", { name: "Reboot" }));
		await waitFor(() => expect(reboot).toHaveBeenCalledWith(["h1"], 30));
	});

	it("shows only what the role may do", async () => {
		Object.assign(auth, { scripts: false, hosts: false });
		renderTab();
		expect(await screen.findByText("KB5005565")).toBeInTheDocument();
		expect(screen.queryByLabelText("PowerShell script")).toBeNull();
		expect(screen.queryByRole("button", { name: "Reboot host" })).toBeNull();
	});

	it("offers only the reboot on other systems", async () => {
		renderTab({ isWindows: false });
		expect(screen.getByRole("button", { name: "Reboot host" })).toBeEnabled();
		expect(screen.queryByLabelText("PowerShell script")).toBeNull();
		expect(screen.queryByText("Installed Windows updates")).toBeNull();
	});

	it("disables actions while the agent is offline", async () => {
		renderTab({ isConnected: false });
		expect(
			await screen.findByRole("button", { name: "Uninstall" }),
		).toBeDisabled();
		expect(screen.getByRole("button", { name: "Reboot host" })).toBeDisabled();
	});
});
