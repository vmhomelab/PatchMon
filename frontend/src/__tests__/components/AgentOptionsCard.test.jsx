import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AgentOptionsCard from "../../components/host/AgentOptionsCard";
import { adminHostsAPI } from "../../utils/api";

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("../../contexts/ToastContext", () => ({ useToast: () => toast }));
vi.mock("../../utils/api", () => ({
	formatError: (e) => e.message,
	adminHostsAPI: { agentOptions: vi.fn(), updateAgentOptions: vi.fn() },
}));

const options = {
	remote_config: true,
	available: [
		"ssh_proxy",
		"rdp_proxy",
		"powershell",
		"patch_scripts",
		"log_level",
		"docker_update_check",
	],
	ssh_proxy: false,
	rdp_proxy: false,
	powershell: false,
	patch_scripts: true,
	log_level: "info",
	docker_update_check: true,
	docker_update_check_hours: 6,
	apk_secdb: true,
	error: "",
};
const reports = (overrides, reported_at = "t1") =>
	adminHostsAPI.agentOptions.mockResolvedValue({
		data: { options: overrides && { ...options, ...overrides }, reported_at },
	});

const show = (props) =>
	render(
		<QueryClientProvider client={new QueryClient()}>
			<AgentOptionsCard hostId="h1" isConnected canManage {...props} />
		</QueryClientProvider>,
	);

describe("AgentOptionsCard", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		adminHostsAPI.updateAgentOptions.mockResolvedValue({});
	});

	it("sends only what changed and waits for the agent", async () => {
		reports({});
		show();
		const rdp = await screen.findByRole("switch", { name: "RDP proxy" });
		const ssh = screen.getByRole("switch", { name: "SSH proxy" });
		expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
		fireEvent.click(rdp);
		fireEvent.click(ssh);
		fireEvent.click(ssh);
		fireEvent.change(screen.getByLabelText("Log level"), {
			target: { value: "debug" },
		});
		reports({ rdp_proxy: true, log_level: "debug" }, "t2");
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		await waitFor(() =>
			expect(adminHostsAPI.updateAgentOptions).toHaveBeenCalledWith("h1", {
				rdp_proxy: true,
				log_level: "debug",
			}),
		);
		await waitFor(() => expect(toast.success).toHaveBeenCalled());
		expect(rdp).toBeChecked();
	});

	it("shows why the agent refused a change", async () => {
		reports({});
		show();
		fireEvent.click(await screen.findByRole("switch", { name: "PowerShell" }));
		reports({ error: "not allowed" }, "t2");
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		expect(await screen.findByRole("alert")).toHaveTextContent("not allowed");
		expect(toast.error).toHaveBeenCalled();
		expect(
			screen.getByRole("switch", { name: "PowerShell" }),
		).not.toBeChecked();
	});

	it("locks the access switches without the permission of the host", async () => {
		reports({ remote_config: false });
		show();
		expect(
			await screen.findByText(/patchmon-agent config remote-config on/),
		).toBeInTheDocument();
		expect(screen.getByRole("switch", { name: "RDP proxy" })).toBeDisabled();
		expect(screen.getByLabelText("Log level")).toBeEnabled();
	});

	it("shows only what the host supports, read-only for viewers", async () => {
		reports({ available: ["ssh_proxy", "log_level"] });
		show({ canManage: false });
		expect(
			await screen.findByRole("switch", { name: "SSH proxy" }),
		).toBeDisabled();
		expect(
			screen.queryByRole("switch", { name: "RDP proxy" }),
		).not.toBeInTheDocument();
		expect(
			screen.queryByRole("button", { name: "Save" }),
		).not.toBeInTheDocument();
	});

	it("explains an agent that has not reported", async () => {
		reports(null, null);
		show();
		expect(
			await screen.findByText(/has not reported its settings yet/),
		).toBeInTheDocument();
	});
});
