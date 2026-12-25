import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AgentManagementTab from "../../components/settings/AgentManagementTab";
import { agentVersionAPI } from "../../utils/api";

vi.mock("../../utils/api", () => ({
	agentVersionAPI: { getInfo: vi.fn(), checkUpdates: vi.fn() },
	getGlobalTimezone: () => "UTC",
}));

const show = (info) => {
	agentVersionAPI.getInfo.mockResolvedValue({
		data: { currentVersion: "2.2.9-dev.10", upstreamVersion: "", ...info },
	});
	render(
		<QueryClientProvider client={new QueryClient()}>
			<AgentManagementTab />
		</QueryClientProvider>,
	);
};

describe("AgentManagementTab", () => {
	beforeEach(() => vi.clearAllMocks());

	it("does not report a failure when nothing has been released yet", async () => {
		show({ updateStatus: "no-release" });
		expect(
			await screen.findByText("Agent version: 2.2.9-dev.10"),
		).toBeInTheDocument();
		expect(
			screen.getByText(/No release has been published yet/),
		).toBeInTheDocument();
		expect(screen.getByText("No release yet")).toBeInTheDocument();
		expect(screen.queryByText("Unable to check")).not.toBeInTheDocument();
	});

	it("reports a failed lookup", async () => {
		show({ updateStatus: "github-unavailable" });
		expect(await screen.findByText(/version check failed/)).toBeInTheDocument();
		expect(screen.getByText(/could not reach Docker Hub/)).toBeInTheDocument();
	});

	it("names the latest release when this build is newer", async () => {
		show({ updateStatus: "newer-version", upstreamVersion: "2.2.8" });
		expect(
			await screen.findByText("The latest release is 2.2.8."),
		).toBeInTheDocument();
	});
});
