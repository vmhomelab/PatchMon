import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
	ContainerUpdateScope,
	UpdateContainerButton,
} from "../../components/docker/UpdateContainer";
import { hostCommandsAPI } from "../../utils/hostCommandsApi";

const auth = vi.hoisted(() => ({ docker: true }));
vi.mock("../../contexts/AuthContext", () => ({
	useAuth: () => ({ canManageDocker: () => auth.docker }),
}));
vi.mock("../../contexts/ToastContext", () => ({
	useToast: () => ({ error: vi.fn(), success: vi.fn(), warning: vi.fn() }),
}));

const CONTAINER = {
	id: "row1",
	host_id: "h1",
	name: "web",
	image_name: "nginx",
	image_tag: "1.27",
	update_status: "update_available",
};

const renderButton = (container = CONTAINER, onClosed = vi.fn()) => {
	render(
		<QueryClientProvider
			client={
				new QueryClient({ defaultOptions: { queries: { retry: false } } })
			}
		>
			<ContainerUpdateScope onClosed={onClosed}>
				{(open) => (
					<UpdateContainerButton container={container} onClick={open} />
				)}
			</ContainerUpdateScope>
		</QueryClientProvider>,
	);
	return onClosed;
};

describe("UpdateContainer", () => {
	beforeEach(() => {
		auth.docker = true;
	});

	it("asks first, then shows the output and reports that the update ended", async () => {
		const update = vi
			.spyOn(hostCommandsAPI, "updateContainers")
			.mockResolvedValue({ commands: [{ id: "c1" }], rejected: [] });
		vi.spyOn(hostCommandsAPI, "get").mockResolvedValue({
			id: "c1",
			kind: "docker_update",
			status: "completed",
			output: "Update finished.\n",
		});
		const onClosed = renderButton();
		fireEvent.click(screen.getByRole("button", { name: "Update" }));
		expect(update).not.toHaveBeenCalled();
		expect(screen.getByText("nginx:1.27")).toBeInTheDocument();

		fireEvent.click(screen.getByRole("button", { name: "Update container" }));
		expect(await screen.findByTestId("command-output")).toHaveTextContent(
			"Update finished.",
		);
		expect(update).toHaveBeenCalledWith(["row1"], true);
		expect(screen.getByText("Completed")).toBeInTheDocument();
		fireEvent.click(screen.getByRole("button", { name: "Close" }));
		expect(onClosed).toHaveBeenCalledWith(CONTAINER, true);
	});

	it("is offered for a container that only needs recreating", () => {
		renderButton({ ...CONTAINER, update_status: "recreate_needed" });
		expect(screen.getByRole("button", { name: "Update" })).toBeEnabled();
	});

	it("is hidden without a known update or without the permission", () => {
		renderButton({ ...CONTAINER, update_status: "up_to_date" });
		auth.docker = false;
		renderButton();
		expect(screen.queryByRole("button")).toBeNull();
	});
});
