import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AiSettings from "../../pages/settings/AiSettings";
import { aiAPI } from "../../utils/api";

vi.mock("../../utils/api", () => ({
	aiAPI: {
		getSettings: vi.fn(),
		getProviders: vi.fn(),
		getModels: vi.fn(),
		updateSettings: vi.fn(),
		testConnection: vi.fn(),
	},
}));

const providers = [
	{
		id: "openai",
		name: "OpenAI",
		models: [{ id: "gpt-4o-mini", name: "GPT-4o Mini" }],
		defaultModel: "gpt-4o-mini",
		local: false,
	},
	{ id: "ollama", name: "Ollama", models: [], defaultModel: "", local: true },
];

const renderPage = (settings) => {
	aiAPI.getSettings.mockResolvedValue({ data: settings });
	const client = new QueryClient({
		defaultOptions: { queries: { retry: false } },
	});
	return render(
		<QueryClientProvider client={client}>
			<AiSettings />
		</QueryClientProvider>,
	);
};

describe("AiSettings", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		aiAPI.getProviders.mockResolvedValue({ data: { providers } });
		aiAPI.getModels.mockResolvedValue({
			data: { models: [{ id: "hermes3:8b", name: "hermes3:8b" }] },
		});
		aiAPI.updateSettings.mockResolvedValue({ data: {} });
	});

	it("shows no server URL for a cloud provider", async () => {
		renderPage({ ai_provider: "openai", ai_model: "gpt-4o-mini" });
		await screen.findByText("GPT-4o Mini");
		expect(screen.queryByLabelText("Server URL")).toBeNull();
		expect(aiAPI.getModels).not.toHaveBeenCalled();
	});

	it("saves the server URL and warns about localhost", async () => {
		renderPage({ ai_provider: "ollama", ai_base_url: null, ai_model: null });
		const input = await screen.findByLabelText("Server URL");
		expect(screen.getByLabelText("API Key (optional)")).toBeTruthy();
		expect(aiAPI.getModels).not.toHaveBeenCalled();

		fireEvent.change(input, { target: { value: "http://localhost:11434" } });
		expect(
			screen.getByText(/localhost is the Patchhaven container/),
		).toBeTruthy();
		fireEvent.submit(input);
		await waitFor(() =>
			expect(aiAPI.updateSettings).toHaveBeenCalledWith({
				ai_base_url: "http://localhost:11434",
			}),
		);
	});

	it("offers the models of the server", async () => {
		renderPage({
			ai_provider: "ollama",
			ai_base_url: "http://10.0.0.5:11434/v1",
			ai_model: null,
		});
		await screen.findByRole("option", { name: "hermes3:8b" });
		fireEvent.change(screen.getByLabelText("Model"), {
			target: { value: "hermes3:8b" },
		});
		await waitFor(() =>
			expect(aiAPI.updateSettings).toHaveBeenCalledWith({
				ai_model: "hermes3:8b",
			}),
		);
	});

	it("lets the model be typed when the list cannot be loaded", async () => {
		aiAPI.getModels.mockRejectedValue({
			response: { data: { error: "could not reach the AI server" } },
		});
		renderPage({
			ai_provider: "ollama",
			ai_base_url: "http://10.0.0.5:11434/v1",
			ai_model: null,
		});
		await screen.findByText(/could not reach the AI server/);
		const input = screen.getByLabelText("Model");
		fireEvent.change(input, { target: { value: "qwen3:8b" } });
		fireEvent.submit(input);
		await waitFor(() =>
			expect(aiAPI.updateSettings).toHaveBeenCalledWith({
				ai_model: "qwen3:8b",
			}),
		);
	});

	it("can test a local model without an API key", async () => {
		renderPage({
			ai_provider: "ollama",
			ai_base_url: "http://10.0.0.5:11434/v1",
			ai_model: "hermes3:8b",
			ai_api_key_set: false,
			ai_configured: true,
		});
		const button = await screen.findByRole("button", {
			name: "Test Connection",
		});
		expect(button.disabled).toBe(false);
	});
});
