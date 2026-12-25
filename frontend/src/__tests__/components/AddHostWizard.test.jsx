import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AddHostWizard from "../../components/AddHostWizard";
import { settingsAPI } from "../../utils/api";

vi.mock("../../utils/api", () => ({
	adminHostsAPI: {
		create: vi.fn(() =>
			Promise.resolve({
				data: {
					hostId: "host-1",
					apiId: "api-1",
					friendlyName: "web-01",
					apiKey: "key-1",
				},
			}),
		),
	},
	dashboardAPI: { getHostDetail: vi.fn() },
	hostGroupsAPI: { list: vi.fn(() => Promise.resolve({ data: [] })) },
	settingsAPI: {
		get: vi.fn(() => Promise.resolve({ data: {} })),
		getServerUrl: vi.fn(() =>
			Promise.resolve({ data: { server_url: "https://patchmon.example.com" } }),
		),
		checkServerUrlCors: vi.fn(),
	},
}));

const renderWizardAtCommandStep = async () => {
	const queryClient = new QueryClient({
		defaultOptions: { queries: { retry: false } },
	});
	render(
		<QueryClientProvider client={queryClient}>
			<MemoryRouter>
				<AddHostWizard isOpen onClose={vi.fn()} />
			</MemoryRouter>
		</QueryClientProvider>,
	);
	fireEvent.click(screen.getByRole("button", { name: "Next" }));
	fireEvent.change(screen.getByPlaceholderText("server.example.com"), {
		target: { value: "web-01" },
	});
	fireEvent.click(screen.getByRole("button", { name: "Next" }));
	await screen.findByRole("button", { name: /Copy command/ });
};

describe("AddHostWizard CORS warning", () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it("shows the warning above the install command when not allowed", async () => {
		settingsAPI.checkServerUrlCors.mockResolvedValue({
			data: {
				server_url: "https://patchmon.example.com",
				allowed: false,
				reason: "host_not_in_cors_origin",
			},
		});

		await renderWizardAtCommandStep();

		expect(await screen.findByRole("alert")).toHaveTextContent(
			"not listed in CORS_ORIGIN",
		);
		expect(
			screen.getByRole("button", { name: /Copy command/ }),
		).not.toBeDisabled();
	});

	it("hides the warning when allowed", async () => {
		settingsAPI.checkServerUrlCors.mockResolvedValue({
			data: {
				server_url: "https://patchmon.example.com",
				allowed: true,
				reason: "",
			},
		});

		await renderWizardAtCommandStep();

		await waitFor(() =>
			expect(settingsAPI.checkServerUrlCors).toHaveBeenCalled(),
		);
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
	});

	it("hides the warning on a 403", async () => {
		settingsAPI.checkServerUrlCors.mockRejectedValue({
			response: { status: 403 },
		});

		await renderWizardAtCommandStep();

		await waitFor(() =>
			expect(settingsAPI.checkServerUrlCors).toHaveBeenCalled(),
		);
		expect(screen.queryByRole("alert")).not.toBeInTheDocument();
	});
});

describe("AddHostWizard self-signed certificate", () => {
	const linuxCommand = () => screen.getByDisplayValue(/^curl /).value;

	beforeEach(() => {
		vi.clearAllMocks();
		settingsAPI.checkServerUrlCors.mockResolvedValue({
			data: { allowed: true },
		});
	});

	it("skips certificate checks on Linux only when ticked", async () => {
		await renderWizardAtCommandStep();
		expect(linuxCommand()).toContain(
			'curl -sS "https://patchmon.example.com/api/v1/hosts/install"',
		);

		fireEvent.click(
			screen.getByRole("checkbox", { name: /Self-signed certificate/ }),
		);
		expect(linuxCommand()).toContain(
			'curl -sSk "https://patchmon.example.com/api/v1/hosts/install?insecure=true"',
		);
		expect(
			screen.queryByRole("checkbox", { name: /Use curl/ }),
		).not.toBeInTheDocument();
	});

	it("asks for the permission to change access switches only when ticked", async () => {
		await renderWizardAtCommandStep();
		expect(linuxCommand()).not.toContain("remote_config");
		fireEvent.click(
			screen.getByRole("checkbox", { name: /Allow switching remote access/ }),
		);
		expect(linuxCommand()).toContain("/hosts/install?remote_config=true");
	});

	it("is ticked when the server-wide setting is on", async () => {
		settingsAPI.get.mockResolvedValueOnce({
			data: { ignore_ssl_self_signed: true },
		});
		await renderWizardAtCommandStep();
		await waitFor(() => expect(linuxCommand()).toContain("curl -sSk "));
	});
});
