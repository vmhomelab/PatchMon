import { useQuery } from "@tanstack/react-query";
import {
	AlertTriangle,
	ArrowLeft,
	Cpu,
	ExternalLink,
	HardDrive,
	Monitor,
	Network,
	RefreshCw,
} from "lucide-react";
import { Link, useParams } from "react-router-dom";
import SoftwareInventory from "../components/inventory/SoftwareInventory";
import { usePageRefresh } from "../hooks/usePageRefresh";
import {
	dashboardAPI,
	formatDate,
	formatError,
	formatLiveUptime,
	formatRelativeTime,
} from "../utils/api";
import { formatMemoryGib } from "../utils/formatMemory";
import { hostOSLabel } from "../utils/hostPlatform";
import { hasNeverReported } from "../utils/hostStatus";
import { OSIcon } from "../utils/osIcons.jsx";

const REFRESH_KEYS = [["inventory"]];

const asList = (value) => (Array.isArray(value) ? value : []);

const Section = ({ icon: Icon, title, children }) => (
	<section className="card p-4">
		<h2 className="text-lg font-semibold text-secondary-900 dark:text-white mb-3 flex items-center gap-2">
			<Icon className="h-5 w-5 text-primary-600 dark:text-primary-400" />
			{title}
		</h2>
		{children}
	</section>
);

/** Label and value pairs. Values the host did not report show as "Unknown". */
const Facts = ({ rows }) => (
	<dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
		{rows.map(([label, value]) => (
			<div key={label} className="contents">
				<dt className="text-secondary-500 dark:text-secondary-300">{label}</dt>
				<dd className="text-secondary-900 dark:text-white break-words min-w-0">
					{value || "Unknown"}
				</dd>
			</div>
		))}
	</dl>
);

const Table = ({ head, children }) => (
	<div className="overflow-x-auto">
		<table className="min-w-full divide-y divide-secondary-200 dark:divide-secondary-600 text-sm text-secondary-900 dark:text-white">
			<thead>
				<tr>
					{head.map((label) => (
						<th
							key={label}
							className="pr-4 py-2 text-left text-xs font-medium text-secondary-500 dark:text-secondary-300 uppercase tracking-wider whitespace-nowrap"
						>
							{label}
						</th>
					))}
				</tr>
			</thead>
			<tbody className="divide-y divide-secondary-200 dark:divide-secondary-600">
				{children}
			</tbody>
		</table>
	</div>
);

const Empty = ({ children }) => (
	<p className="text-sm text-secondary-500 dark:text-secondary-300">
		{children}
	</p>
);

const InventoryHost = () => {
	const { hostId } = useParams();
	const {
		data: host,
		isLoading,
		error,
	} = useQuery({
		queryKey: ["inventory", "host", hostId],
		queryFn: () =>
			dashboardAPI.getHostDetail(hostId, { limit: 1 }).then((r) => r.data),
	});
	const { refresh, isRefreshing } = usePageRefresh(REFRESH_KEYS);

	const back = (
		<Link
			to="/inventory?tab=hosts"
			className="inline-flex items-center gap-1 text-sm text-secondary-600 dark:text-secondary-300 hover:text-primary-600 dark:hover:text-primary-400 mb-2"
		>
			<ArrowLeft className="h-4 w-4" />
			All hosts
		</Link>
	);

	if (isLoading) {
		return (
			<RefreshCw className="h-8 w-8 animate-spin text-primary-600 mx-auto my-12" />
		);
	}
	if (error) {
		return (
			<div>
				{back}
				<div className="card p-8 flex items-center gap-2 text-danger-700 dark:text-danger-300 justify-center">
					<AlertTriangle className="h-5 w-5" />
					{formatError(error)}
				</div>
			</div>
		);
	}

	const interfaces = asList(host.network_interfaces);
	const disks = asList(host.disk_details);
	const dnsServers = asList(host.dns_servers);

	return (
		<div className="space-y-6">
			<div className="flex flex-wrap items-end justify-between gap-3">
				<div className="min-w-0">
					{back}
					<h1 className="text-2xl font-semibold text-secondary-900 dark:text-white flex items-center gap-3 break-words">
						<OSIcon osType={host.os_type} className="h-6 w-6 flex-shrink-0" />
						{host.friendly_name}
					</h1>
					<p className="text-sm text-secondary-600 dark:text-white mt-1">
						{hasNeverReported(host)
							? "No report yet"
							: `Last report ${formatRelativeTime(host.last_update)}`}
					</p>
				</div>
				<div className="flex items-center gap-3">
					<Link
						to={`/hosts/${hostId}`}
						className="btn-outline flex items-center gap-2"
					>
						<ExternalLink className="h-4 w-4" />
						Manage host
					</Link>
					<button
						type="button"
						onClick={() => refresh()}
						disabled={isRefreshing}
						className="btn-outline flex items-center gap-2"
					>
						<RefreshCw
							className={`h-4 w-4 ${isRefreshing ? "animate-spin" : ""}`}
						/>
						Refresh
					</button>
				</div>
			</div>

			<div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
				<Section icon={Monitor} title="Operating system">
					<Facts
						rows={[
							["System", hostOSLabel(host)],
							["Architecture", host.architecture],
							["Kernel", host.kernel_version],
							["Hostname", host.hostname],
							[
								"Running since",
								host.boot_time
									? `${formatDate(host.boot_time)} (${formatLiveUptime(host.boot_time)})`
									: host.system_uptime,
							],
						]}
					/>
				</Section>
				<Section icon={Cpu} title="Hardware">
					<Facts
						rows={[
							["CPU", host.cpu_model],
							["CPU cores", host.cpu_cores],
							["RAM", formatMemoryGib(host.ram_installed)],
							["Swap", formatMemoryGib(host.swap_size)],
						]}
					/>
				</Section>
			</div>

			<Section icon={HardDrive} title="Disks">
				{disks.length === 0 ? (
					<Empty>This host has not reported any disks.</Empty>
				) : (
					<Table head={["Device", "Mounted at", "Size"]}>
						{disks.map((disk) => (
							<tr key={`${disk.name}:${disk.mountpoint}`}>
								<td className="pr-4 py-2 font-medium">{disk.name || "-"}</td>
								<td className="pr-4 py-2">{disk.mountpoint || "-"}</td>
								<td className="pr-4 py-2">{disk.size || "-"}</td>
							</tr>
						))}
					</Table>
				)}
			</Section>

			<Section icon={Network} title="Network">
				<Facts
					rows={[
						["IP", host.ip],
						["Gateway", host.gateway_ip],
						["DNS servers", dnsServers.join(", ")],
					]}
				/>
				{interfaces.length > 0 && (
					<div className="mt-4">
						<Table head={["Interface", "MAC", "IP addresses", "Status"]}>
							{interfaces.map((iface) => (
								<tr key={iface.name} className="align-top">
									<td className="pr-4 py-2 font-medium whitespace-nowrap">
										{iface.name}
									</td>
									<td className="pr-4 py-2 font-mono whitespace-nowrap">
										{iface.macAddress || "-"}
									</td>
									<td className="pr-4 py-2 font-mono">
										{asList(iface.addresses).length === 0
											? "-"
											: iface.addresses.map((a) => (
													<div key={a.address}>
														{a.address}
														{a.netmask}
													</div>
												))}
									</td>
									<td className="pr-4 py-2 whitespace-nowrap">
										{iface.status === "up"
											? "Up"
											: iface.status === "down"
												? "Down"
												: "-"}
									</td>
								</tr>
							))}
						</Table>
					</div>
				)}
			</Section>

			<div>
				<h2 className="text-lg font-semibold text-secondary-900 dark:text-white mb-3">
					Installed software
				</h2>
				<SoftwareInventory key={hostId} hostId={hostId} />
			</div>
		</div>
	);
};

export default InventoryHost;
