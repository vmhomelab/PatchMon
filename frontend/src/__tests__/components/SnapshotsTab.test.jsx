import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import SnapshotsTab from "../../components/patching/SnapshotsTab";
import { patchingAPI } from "../../utils/patchingApi";

const auth = vi.hoisted(() => ({ allowed: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({
		canManageSettings: () => auth.allowed,
		canManageHosts: () => auth.allowed,
		canManagePatching: () => auth.allowed,
	}),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));
vi.mock("../../contexts/ConfirmContext", () => ({
	useConfirm: () => async () => true,
}));

const PVE = {
	id: "p1",
	name: "Home",
	kind: "proxmox",
	url: "https://pve.lan:8006",
	username: "patchmon@pve!snapshots",
	cert_fingerprint: "ab".repeat(32),
	snapshot_count: 1,
};

const renderTab = () =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<MemoryRouter>
				<SnapshotsTab />
			</MemoryRouter>
		</QueryClientProvider>,
	);

const fill = (label, value) =>
	fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe("SnapshotsTab", () => {
	beforeEach(() => {
		auth.allowed = true;
		vi.spyOn(patchingAPI, "getHypervisors").mockResolvedValue([PVE]);
		vi.spyOn(patchingAPI, "getHostVms").mockResolvedValue([
			{
				host_id: "h1",
				host_name: "web-01",
				vm: { hypervisor_id: "p1", ref: "100", name: "web", manual: false },
			},
			{ host_id: "h2", host_name: "metal", vm: null },
		]);
		vi.spyOn(patchingAPI, "getSnapshots").mockResolvedValue([
			{
				id: "s1",
				patch_run_id: "r1",
				host_name: "web-01",
				vm_name: "web",
				name: "patchmon-1",
				status: "ready",
				hypervisor_name: "Home",
				delete_after: "2026-12-28T03:00:00Z",
			},
		]);
		vi.spyOn(patchingAPI, "matchHostVms").mockResolvedValue({ problems: [] });
	});
	afterEach(() => vi.restoreAllMocks());

	it("saves a connection only after its certificate is confirmed", async () => {
		const fingerprint = "0f".repeat(32);
		const create = vi
			.spyOn(patchingAPI, "createHypervisor")
			.mockRejectedValueOnce({
				response: {
					data: {
						certificate: {
							fingerprint,
							subject: "CN=pve.lan",
							not_after: "2027-12-28T03:00:00Z",
						},
					},
				},
			})
			.mockResolvedValueOnce({});
		renderTab();
		fireEvent.click(screen.getByRole("button", { name: "Add connection" }));
		fill("Name", "Office");
		fill("Address", "pve.lan");
		fill("API token ID", "patchmon@pve!snapshots");
		fill("Token secret", "secret");
		const submit = screen.getByRole("button", { name: "Connect and save" });
		fireEvent.click(submit);
		const trust = await screen.findByLabelText("I trust this certificate");
		expect(submit).toBeDisabled();
		fireEvent.click(trust);
		fireEvent.click(submit);
		await waitFor(() =>
			expect(create).toHaveBeenLastCalledWith({
				name: "Office",
				kind: "proxmox",
				url: "pve.lan",
				username: "patchmon@pve!snapshots",
				secret: "secret",
				cert_fingerprint: fingerprint,
			}),
		);
		await waitFor(() => expect(patchingAPI.matchHostVms).toHaveBeenCalled());
	});

	it("asks for the secret again when the address changes", async () => {
		renderTab();
		fireEvent.click(await screen.findByRole("button", { name: "Edit Home" }));
		expect(screen.getByLabelText("Token secret")).not.toBeRequired();
		fill("Address", "https://other.lan:8006");
		expect(screen.getByLabelText("Token secret")).toBeRequired();
	});

	it("lets a user choose the VM of a host", async () => {
		vi.spyOn(patchingAPI, "getVms").mockResolvedValue({
			vms: [
				{
					hypervisor_id: "p1",
					hypervisor_name: "Home",
					ref: "105",
					name: "metal",
				},
			],
			problems: [],
		});
		const assign = vi.spyOn(patchingAPI, "setHostVm").mockResolvedValue({});
		renderTab();
		fireEvent.click(
			await screen.findByRole("button", { name: "Choose the VM of metal" }),
		);
		await screen.findByRole("option", { name: "metal (105, Home)" });
		fill("VM", "p1/105");
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		await waitFor(() => expect(assign).toHaveBeenCalledWith("h2", "p1", "105"));
	});

	it("deletes a snapshot early", async () => {
		const remove = vi
			.spyOn(patchingAPI, "deleteSnapshot")
			.mockResolvedValue({});
		renderTab();
		fireEvent.click(
			await screen.findByRole("button", { name: "Delete patchmon-1" }),
		);
		await waitFor(() => expect(remove).toHaveBeenCalledWith("s1"));
	});

	it("only shows what is there without permissions", async () => {
		auth.allowed = false;
		renderTab();
		expect(await screen.findByText("patchmon-1")).toBeInTheDocument();
		expect(screen.queryByRole("button")).toBeNull();
	});
});
