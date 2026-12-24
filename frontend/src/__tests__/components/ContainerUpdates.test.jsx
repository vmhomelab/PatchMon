import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AutoUpdatesModal from "../../components/docker/AutoUpdatesModal";
import AutoUpdateToggle from "../../components/docker/AutoUpdateToggle";
import UpdateContainersButton from "../../components/docker/UpdateContainersModal";
import { dockerAPI } from "../../utils/api";
import { hostCommandsAPI } from "../../utils/hostCommandsApi";

const auth = vi.hoisted(() => ({ docker: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({ canManageDocker: () => auth.docker }),
}));
vi.mock("../../contexts/SettingsContext", () => ({
	useSettings: () => ({ settings: { timezone: "Europe/Berlin" } }),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn(), warning: vi.fn() }),
}));

const container = (name, status) => ({
	id: name,
	host_id: "h1",
	name,
	image_name: name,
	image_tag: "1",
	update_status: status,
});

const show = (ui) =>
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			{ui}
		</QueryClientProvider>,
	);

beforeEach(() => {
	auth.docker = true;
	vi.restoreAllMocks();
});

describe("UpdateContainersButton", () => {
	const containers = [
		container("web", "update_available"),
		container("db", "recreate_needed"),
		container("cache", "up_to_date"),
	];

	it("updates the selected containers and shows how each one ended", async () => {
		const update = vi
			.spyOn(hostCommandsAPI, "updateContainers")
			.mockResolvedValue({
				commands: [{ id: "c1" }],
				rejected: [
					{ container_name: "db", host_name: "nas", reason: "Host is offline" },
				],
			});
		vi.spyOn(hostCommandsAPI, "list").mockResolvedValue({
			commands: [
				{
					id: "c1",
					kind: "docker_update",
					status: "completed",
					container_name: "web",
					host_name: "server",
				},
				{ id: "x", kind: "reboot", status: "running", host_name: "server" },
			],
		});
		show(<UpdateContainersButton containers={containers} />);
		fireEvent.click(screen.getByRole("button", { name: "Update several (2)" }));
		expect(screen.queryByText("cache")).toBeNull();
		expect(
			screen.getByRole("button", { name: "Update 0 containers" }),
		).toBeDisabled();
		fireEvent.click(screen.getByLabelText("Select all (2)"));
		fireEvent.click(
			screen.getByRole("button", { name: "Update 2 containers" }),
		);
		expect(await screen.findByText("1 of 1 finished")).toBeInTheDocument();
		expect(update).toHaveBeenCalledWith(["web", "db"], true);
		expect(screen.getByText("Update container web")).toBeInTheDocument();
		expect(screen.queryByText("Reboot")).toBeNull();
		expect(screen.getByText("db on nas: Host is offline")).toBeInTheDocument();
	});

	it("is hidden without updates or without the permission", () => {
		show(<UpdateContainersButton containers={[containers[2]]} />);
		auth.docker = false;
		show(<UpdateContainersButton containers={containers} />);
		expect(screen.queryByRole("button")).toBeNull();
	});
});

describe("AutoUpdateToggle", () => {
	it("is off by default and switches one container on", async () => {
		const set = vi.spyOn(dockerAPI, "setAutoUpdate").mockResolvedValue({});
		show(<AutoUpdateToggle container={container("web", "up_to_date")} />);
		const toggle = screen.getByRole("switch");
		expect(toggle).not.toBeChecked();
		fireEvent.click(toggle);
		await waitFor(() => expect(set).toHaveBeenCalledWith("web", true));
	});

	it("is not offered for containers that never get an update", () => {
		show(<AutoUpdateToggle container={container("web", "pinned")} />);
		expect(screen.queryByRole("switch")).toBeNull();
	});
});

describe("AutoUpdatesModal", () => {
	it("shows the containers and the last result, and saves the time", async () => {
		vi.spyOn(dockerAPI, "getAutoUpdates").mockResolvedValue({
			cron_expr: "0 4 * * *",
			remove_old_images: true,
			containers: [{ id: "1", name: "web", host_name: "nas", failed: true }],
			last_run_at: "2026-12-24T03:00:00Z",
			last_result: {
				started: 1,
				skipped: [
					{ container_name: "db", host_name: "nas", reason: "It was offline" },
				],
			},
		});
		const save = vi.spyOn(dockerAPI, "saveAutoUpdates").mockResolvedValue({});
		const onClose = vi.fn();
		show(<AutoUpdatesModal onClose={onClose} />);
		fireEvent.change(await screen.findByLabelText("Time (Europe/Berlin)"), {
			target: { value: "05:30" },
		});
		expect(screen.getByText(/waits for a newer image/)).toBeInTheDocument();
		expect(screen.getByText("db on nas: It was offline")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Save" }));
		await waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(save).toHaveBeenCalledWith({
			cron_expr: "30 5 * * *",
			remove_old_images: true,
		});
	});
});
