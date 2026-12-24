const platformOf = (host) =>
	(host?.os_type || host?.expected_platform || "").toLowerCase();

export const hostIsWindows = (host) => platformOf(host).includes("windows");

export const hostIsFreeBSD = (host) =>
	(host?.package_manager || "").toLowerCase() === "pkg" ||
	platformOf(host).includes("freebsd");

export const showsSELinuxStatus = (host) =>
	Boolean(host?.selinux_status) && !hostIsWindows(host) && !hostIsFreeBSD(host);

/** Name and version of the operating system, or null before the first report. */
export const hostOSLabel = (host) => {
	const known = [host?.os_type, host?.os_version].filter(
		(part) => part && part.toLowerCase() !== "unknown",
	);
	return known.length > 0 ? known.join(" ") : null;
};
