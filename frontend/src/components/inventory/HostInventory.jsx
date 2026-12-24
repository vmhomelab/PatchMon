import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { AlertTriangle, RefreshCw, Server } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { formatError, formatRelativeTime, inventoryAPI } from "../../utils/api";
import { formatMemoryGib } from "../../utils/formatMemory";
import { hostOSLabel } from "../../utils/hostPlatform";
import { hasNeverReported } from "../../utils/hostStatus";
import { OSIcon } from "../../utils/osIcons.jsx";
import {
	Pager,
	PlatformSelect,
	SearchBox,
	SortableHead,
	useListControls,
} from "./ListControls";

// Keys match the backend's sort whitelist in store/inventory_hosts.go.
const COLUMNS = [
	{ key: "name", label: "Host" },
	{ key: "os", label: "Operating system" },
	{ key: "cpu", label: "CPU" },
	{ key: "ram", label: "RAM" },
	{ key: null, label: "IP and MAC" },
	{ key: "programs", label: "Programs" },
	{ key: "lastUpdate", label: "Last report" },
];

const cpuLabel = (host) =>
	[host.cpu_cores && `${host.cpu_cores} ×`, host.cpu_model]
		.filter(Boolean)
		.join(" ");

const HostLink = ({ host }) => (
	<Link
		to={`/inventory/hosts/${host.id}`}
		className="inline-flex items-center gap-2 font-medium hover:text-primary-600 dark:hover:text-primary-400"
	>
		<OSIcon osType={host.os_type} className="h-4 w-4 flex-shrink-0" />
		{host.friendly_name}
	</Link>
);

const programsLabel = (host) =>
	host.outdated > 0
		? `${host.programs} (${host.outdated} with updates)`
		: host.programs;

/** Every host with its hardware, system and network summary. */
const HostInventory = () => {
	const [platform, setPlatform] = useState("");
	const {
		searchTerm,
		setSearchTerm,
		search,
		sort,
		toggleSort,
		page,
		setPage,
		pageSize,
		setPageSize,
	} = useListControls();

	const filters = {
		...(search && { search }),
		...(platform && { platform }),
		sort: sort.key,
		dir: sort.dir,
	};
	const filterSignature = JSON.stringify([filters, pageSize]);

	// biome-ignore lint/correctness/useExhaustiveDependencies: a new filter starts at the first page
	useEffect(() => {
		setPage(1);
	}, [filterSignature]);

	const { data, isLoading, error } = useQuery({
		queryKey: ["inventory", "hosts", filters, page, pageSize],
		queryFn: () =>
			inventoryAPI
				.hosts({ ...filters, page, limit: pageSize })
				.then((r) => r.data),
		placeholderData: keepPreviousData,
	});
	const hosts = data?.items || [];
	const total = data?.total || 0;
	const totalPages = Math.max(1, Math.ceil(total / pageSize));

	useEffect(() => {
		if (data && page > totalPages) setPage(totalPages);
	}, [data, page, totalPages, setPage]);

	return (
		<div className="card flex-1 flex flex-col md:overflow-hidden min-h-0">
			<div className="p-4 flex flex-col sm:flex-row gap-4">
				<SearchBox
					value={searchTerm}
					onChange={setSearchTerm}
					label="Search the hosts"
					placeholder="Search name, operating system, CPU, IP or MAC..."
				/>
				<PlatformSelect value={platform} onChange={setPlatform} />
			</div>
			<div className="flex-1 px-4 pb-4 min-h-0 md:overflow-auto">
				{isLoading ? (
					<RefreshCw className="h-8 w-8 animate-spin text-primary-600 mx-auto my-12" />
				) : error ? (
					<div className="flex items-center gap-2 text-danger-700 dark:text-danger-300 py-8 justify-center">
						<AlertTriangle className="h-5 w-5" />
						{formatError(error)}
					</div>
				) : hosts.length === 0 ? (
					<div className="text-center py-8">
						<Server className="h-12 w-12 text-secondary-400 mx-auto mb-4" />
						<p className="text-secondary-500 dark:text-white">
							No host matches your filters
						</p>
					</div>
				) : (
					<>
						<div className="md:hidden space-y-3">
							{hosts.map((host) => (
								<div
									key={host.id}
									className="card p-4 space-y-2 text-sm text-secondary-900 dark:text-white"
								>
									<HostLink host={host} />
									<p>{hostOSLabel(host) || "Unknown"}</p>
									<p>{cpuLabel(host) || "CPU unknown"}</p>
									<p>{formatMemoryGib(host.ram_installed) || "Unknown"} RAM</p>
									<p className="font-mono break-all">
										{[host.ip, host.mac_address].filter(Boolean).join(" · ")}
									</p>
									<p>Programs: {programsLabel(host)}</p>
								</div>
							))}
						</div>
						<table className="hidden md:table min-w-full divide-y divide-secondary-200 dark:divide-secondary-600">
							<SortableHead columns={COLUMNS} sort={sort} onSort={toggleSort} />
							<tbody className="bg-white dark:bg-secondary-800 divide-y divide-secondary-200 dark:divide-secondary-600 text-sm text-secondary-900 dark:text-white">
								{hosts.map((host) => (
									<tr
										key={host.id}
										className="hover:bg-secondary-50 dark:hover:bg-secondary-700"
									>
										<td className="px-3 py-2 whitespace-nowrap">
											<HostLink host={host} />
										</td>
										<td className="px-3 py-2 whitespace-nowrap">
											{hostOSLabel(host) || "Unknown"}
										</td>
										<td
											className="px-3 py-2 max-w-[13rem] truncate"
											title={cpuLabel(host) || undefined}
										>
											{cpuLabel(host) || "-"}
										</td>
										<td className="px-3 py-2 whitespace-nowrap">
											{formatMemoryGib(host.ram_installed) || "-"}
										</td>
										<td className="px-3 py-2 whitespace-nowrap font-mono">
											{host.ip || "-"}
											{host.mac_address && (
												<div className="text-xs text-secondary-500 dark:text-secondary-300">
													{host.mac_address}
												</div>
											)}
										</td>
										<td className="px-3 py-2 whitespace-nowrap">
											{host.programs}
											{host.outdated > 0 && (
												<div className="text-xs text-secondary-500 dark:text-secondary-300">
													{host.outdated} with updates
												</div>
											)}
										</td>
										<td className="px-3 py-2 whitespace-nowrap">
											{hasNeverReported(host)
												? "Never"
												: formatRelativeTime(host.last_update)}
										</td>
									</tr>
								))}
							</tbody>
						</table>
					</>
				)}
			</div>
			<Pager
				page={page}
				pageSize={pageSize}
				total={total}
				onPageChange={setPage}
				onPageSizeChange={setPageSize}
			/>
		</div>
	);
};

export default HostInventory;
