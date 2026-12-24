import api from "./api";

export const hostCommandsAPI = {
	// Without a host ID, the commands of all hosts.
	list: (hostId, limit = 25) =>
		api
			.get("/host-commands", { params: { host_id: hostId, limit } })
			.then((r) => r.data),
	get: (id) =>
		api.get(`/host-commands/${encodeURIComponent(id)}`).then((r) => r.data),
	cancel: (id) =>
		api
			.post(`/host-commands/${encodeURIComponent(id)}/cancel`)
			.then((r) => r.data),
	runPowerShell: (hostIds, script, timeoutSeconds) =>
		api
			.post("/host-commands/powershell", {
				host_ids: hostIds,
				script,
				timeout_seconds: timeoutSeconds,
			})
			.then((r) => r.data),
	reboot: (hostIds, delaySeconds) =>
		api
			.post("/host-commands/reboot", {
				host_ids: hostIds,
				delay_seconds: delaySeconds,
			})
			.then((r) => r.data),
	uninstallUpdate: (hostIds, kb, blockReinstall) =>
		api
			.post("/host-commands/uninstall-update", {
				host_ids: hostIds,
				kb,
				block_reinstall: blockReinstall,
			})
			.then((r) => r.data),
	unblockUpdate: (hostIds, kb) =>
		api
			.post("/host-commands/unblock-update", { host_ids: hostIds, kb })
			.then((r) => r.data),
	updateContainers: (containerIds, removeOldImage) =>
		api
			.post("/docker/containers/update", {
				container_ids: containerIds,
				remove_old_image: removeOldImage,
			})
			.then((r) => r.data),
	installedUpdates: (hostId) =>
		api
			.get(`/hosts/${encodeURIComponent(hostId)}/installed-updates`)
			.then((r) => r.data),
};

const ACTIVE_STATUSES = ["pending", "running"];

export const isCommandActive = (command) =>
	ACTIVE_STATUSES.includes(command?.status);

export const commandLabel = (command) => {
	switch (command.kind) {
		case "powershell":
			return "PowerShell";
		case "reboot":
			return "Reboot";
		case "uninstall_update":
			return `Uninstall ${command.kb}${command.block_reinstall ? " and block it" : ""}`;
		case "unblock_update":
			return `Allow ${command.kb} again`;
		case "docker_update":
			return `Update container ${command.container_name}`;
		case "docker_auto_update":
			return `Automatic update of container ${command.container_name}`;
		default:
			return command.kind;
	}
};

// A running removal or restart is in Windows' hands and cannot be stopped safely.
export const canCancelCommand = (command) =>
	command?.status === "pending" ||
	(command?.status === "running" && command.kind === "powershell");

export const isContainerUpdate = (command) =>
	command.kind === "docker_update" || command.kind === "docker_auto_update";

export const INSTALLED_KB_PATTERN = /^KB\d{6,8}$/;

/** One sentence per host that did not get the command, or "" when all did. */
export const rejectedSummary = (result) =>
	(result?.rejected || [])
		.map((r) =>
			[r.container_name, r.host_name || r.host_id, r.reason]
				.filter(Boolean)
				.join(": "),
		)
		.join("; ");
