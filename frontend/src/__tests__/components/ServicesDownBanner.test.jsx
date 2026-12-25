import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ServicesDownBanner from "../../components/host/ServicesDownBanner";
import { adminHostsAPI } from "../../utils/api";

vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ success: vi.fn(), error: vi.fn() }),
}));
vi.mock("../../utils/api", () => ({
	formatDate: (d) => d,
	adminHostsAPI: { servicesDown: vi.fn(), dismissServiceDown: vi.fn() },
}));

const nginx = {
	name: "nginx.service",
	display_name: "Web server",
	state: "failed",
	trigger: "patch",
	patch_run_id: "run-1",
	detected_at: "today",
};
const db = {
	name: "db.service",
	display_name: "",
	state: "not_enabled",
	trigger: "restart",
	patch_run_id: null,
	detected_at: "today",
};

const show = (props) =>
	render(
		<QueryClientProvider client={new QueryClient()}>
			<MemoryRouter>
				<ServicesDownBanner hostId="h1" {...props} />
			</MemoryRouter>
		</QueryClientProvider>,
	);

describe("ServicesDownBanner", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		adminHostsAPI.servicesDown.mockResolvedValue({
			data: { services: [nginx, db] },
		});
		adminHostsAPI.dismissServiceDown.mockResolvedValue({});
	});

	it("lists the services and dismisses one", async () => {
		show({ canManage: true });
		expect(
			await screen.findByText("2 services that ran before do not run now"),
		).toBeInTheDocument();
		expect(
			screen.getByText(/Stopped, not set to start with the host/),
		).toBeInTheDocument();
		expect(screen.getByRole("link")).toHaveAttribute(
			"href",
			"/patching/runs/run-1",
		);
		fireEvent.click(
			screen.getByRole("button", { name: "Dismiss nginx.service" }),
		);
		await waitFor(() =>
			expect(adminHostsAPI.dismissServiceDown).toHaveBeenCalledWith(
				"h1",
				"nginx.service",
			),
		);
	});

	it("shows only the services of one run, without buttons for viewers", async () => {
		show({ patchRunId: "run-1" });
		expect(await screen.findByText("nginx.service")).toBeInTheDocument();
		expect(screen.queryByText("db.service")).not.toBeInTheDocument();
		expect(screen.queryByRole("button")).not.toBeInTheDocument();
	});

	it("shows nothing while all services run", async () => {
		adminHostsAPI.servicesDown.mockResolvedValue({ data: { services: [] } });
		show();
		await waitFor(() => expect(adminHostsAPI.servicesDown).toHaveBeenCalled());
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
	});
});
