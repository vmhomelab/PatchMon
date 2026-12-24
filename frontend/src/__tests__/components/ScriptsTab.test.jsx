import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ScriptsTab from "../../components/patching/ScriptsTab";
import { patchingAPI } from "../../utils/patchingApi";

const auth = vi.hoisted(() => ({ scripts: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({ canRunScripts: () => auth.scripts }),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}));
vi.mock("../../contexts/ConfirmContext", () => ({
	useConfirm: () => async () => true,
}));

const SET = {
	id: "set1",
	name: "Backup",
	timeout_seconds: 900,
	has_unix: false,
	has_windows: true,
	unix_before: "",
	unix_after: "",
	windows_before: "backup.ps1",
	windows_after: "",
	updated_at: "2026-12-24T09:45:40Z",
};

const renderTab = () =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<ScriptsTab />
		</QueryClientProvider>,
	);

describe("ScriptsTab", () => {
	beforeEach(() => {
		auth.scripts = true;
		vi.spyOn(patchingAPI, "getScriptSets").mockResolvedValue([SET]);
	});

	it("creates scripts once there is a name and a script", async () => {
		const create = vi
			.spyOn(patchingAPI, "createScriptSet")
			.mockResolvedValue({});
		renderTab();
		fireEvent.click(screen.getByRole("button", { name: "Create scripts" }));
		fireEvent.change(screen.getByLabelText("Name"), {
			target: { value: "Check" },
		});
		const submit = screen.getByRole("button", { name: "Create" });
		expect(submit).toBeDisabled();
		fireEvent.change(screen.getByLabelText("After patching"), {
			target: { value: "true" },
		});
		fireEvent.click(submit);
		await waitFor(() =>
			expect(create).toHaveBeenCalledWith({
				name: "Check",
				unix_before: "",
				unix_after: "true",
				windows_before: "",
				windows_after: "",
				timeout_seconds: 1800,
			}),
		);
	});

	it("opens existing scripts with their operating system and time limit", async () => {
		const update = vi
			.spyOn(patchingAPI, "updateScriptSet")
			.mockResolvedValue({});
		renderTab();
		fireEvent.click(await screen.findByRole("button", { name: "Edit Backup" }));
		expect(screen.getByLabelText("Before patching")).toHaveValue("backup.ps1");
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		await waitFor(() =>
			expect(update).toHaveBeenCalledWith(
				"set1",
				expect.objectContaining({ timeout_seconds: 900 }),
			),
		);
	});

	it("shows only the names without the permission", async () => {
		auth.scripts = false;
		renderTab();
		expect(await screen.findByText("Backup")).toBeInTheDocument();
		expect(screen.queryByRole("button")).toBeNull();
	});
});
