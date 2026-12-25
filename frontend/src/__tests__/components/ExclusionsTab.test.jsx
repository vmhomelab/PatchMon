import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ExclusionsTab from "../../components/patching/ExclusionsTab";
import { adminHostsAPI, hostGroupsAPI } from "../../utils/api";
import { patchingAPI } from "../../utils/patchingApi";

const auth = vi.hoisted(() => ({ manage: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({ canManagePatching: () => auth.manage }),
}));
vi.mock("../../contexts/SettingsContext", () => ({
	useSettings: () => ({ settings: {} }),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));
vi.mock("../../contexts/ConfirmContext", () => ({
	useConfirm: () => async () => true,
}));

const RULE = {
	id: "rule1",
	name: "Databases",
	patterns: ["postgresql*"],
	all_hosts: false,
	host_ids: ["linux", "deleted"],
	host_group_ids: ["group1"],
};

const renderTab = () =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<ExclusionsTab />
		</QueryClientProvider>,
	);

describe("ExclusionsTab", () => {
	beforeEach(() => {
		auth.manage = true;
		vi.spyOn(patchingAPI, "getExclusions").mockResolvedValue([RULE]);
		vi.spyOn(hostGroupsAPI, "list").mockResolvedValue({
			data: [{ id: "group1", name: "Production" }],
		});
		vi.spyOn(adminHostsAPI, "list").mockResolvedValue({
			data: {
				data: [
					{ id: "linux", friendly_name: "db01", os_type: "Debian" },
					{ id: "win", friendly_name: "win01", os_type: "Windows Server 2022" },
				],
			},
		});
	});

	it("names the packages and where they are excluded", async () => {
		renderTab();
		expect(await screen.findByText("postgresql*")).toBeInTheDocument();
		expect(
			await screen.findByText("Applies to: Production, db01"),
		).toBeInTheDocument();
	});

	it("creates a rule for a group and does not offer Windows hosts", async () => {
		const create = vi
			.spyOn(patchingAPI, "createExclusion")
			.mockResolvedValue({});
		renderTab();
		await screen.findByText("Applies to: Production, db01");
		fireEvent.click(screen.getByRole("button", { name: "Create exclusion" }));
		expect(screen.queryByLabelText("win01")).not.toBeInTheDocument();
		fireEvent.change(screen.getByLabelText("Name"), {
			target: { value: "Docker" },
		});
		fireEvent.change(screen.getByLabelText("Packages"), {
			target: { value: "docker-ce\ncontainerd.io" },
		});
		const submit = screen.getByRole("button", { name: "Create" });
		expect(submit).toBeDisabled();
		fireEvent.click(screen.getByLabelText("Production"));
		fireEvent.click(submit);
		await waitFor(() =>
			expect(create).toHaveBeenCalledWith({
				name: "Docker",
				patterns: ["docker-ce", "containerd.io"],
				all_hosts: false,
				host_ids: [],
				host_group_ids: ["group1"],
			}),
		);
	});

	it("only shows the rules without the permission to patch", async () => {
		auth.manage = false;
		renderTab();
		await screen.findByText("Databases");
		expect(screen.queryByRole("button")).not.toBeInTheDocument();
	});
});
