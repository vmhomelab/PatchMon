import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import {
	AlertTriangle,
	Boxes,
	Clock,
	Download,
	Package,
	RefreshCw,
	Server,
	X,
} from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useAuth } from "../../contexts/AuthContext";
import { useToast } from "../../contexts/ToastContext";
import { formatError, formatInstallDate, inventoryAPI } from "../../utils/api";
import { OSIcon } from "../../utils/osIcons.jsx";
import {
	Pager,
	PlatformSelect,
	SearchBox,
	SortableHead,
	useListControls,
} from "./ListControls";

// Keys match the backend's sort whitelist in store/inventory.go.
const COLUMNS = [
	{ key: "name", label: "Name" },
	{ key: "version", label: "Version" },
	{ key: "publisher", label: "Publisher" },
	{ key: "installedAt", label: "Installed at" },
	{ key: "host", label: "Host" },
	{ key: "status", label: "Status" },
	{ key: null, label: "Source" },
];

const StatusBadge = ({ item }) => {
	if (!item.needs_update) {
		return <span className="badge-success w-fit">Up to date</span>;
	}
	return (
		<span
			className={`${item.is_security_update ? "badge-danger" : "badge-warning"} w-fit`}
			title={
				item.available_version
					? `Version ${item.available_version} is available`
					: undefined
			}
		>
			{item.is_security_update ? "Security update" : "Update available"}
		</span>
	);
};

const StatCard = ({ icon: Icon, label, value, active, ...props }) => (
	<button
		type="button"
		aria-pressed={active}
		className={`card p-4 flex items-center text-left w-full cursor-pointer hover:shadow-card-hover dark:hover:shadow-card-hover-dark transition-shadow duration-200 ${active ? "outline outline-2 outline-primary-500" : ""}`}
		{...props}
	>
		<Icon className="h-5 w-5 text-primary-600 mr-2 flex-shrink-0" />
		<div>
			<p className="text-sm text-secondary-500 dark:text-white">{label}</p>
			<p className="text-xl font-semibold text-secondary-900 dark:text-white">
				{value ?? "-"}
			</p>
		</div>
	</button>
);

/**
 * The installed software. With a hostId it lists that host only and drops
 * everything that compares hosts.
 */
const SoftwareInventory = ({ hostId }) => {
	const toast = useToast();
	const { canExportData, canViewHosts } = useAuth();
	const [searchParams, setSearchParams] = useSearchParams();
	const hostFilter = hostId || searchParams.get("host") || "";
	const [platform, setPlatform] = useState("");
	const [outdated, setOutdated] = useState(false);
	const {
		searchTerm,
		setSearchTerm,
		search,
		clearSearch,
		sort,
		setSort,
		toggleSort,
		page,
		setPage,
		pageSize,
		setPageSize,
	} = useListControls();
	const columns = hostId ? COLUMNS.filter((c) => c.key !== "host") : COLUMNS;

	const filters = {
		...(search && { search }),
		...(hostFilter && { host: hostFilter }),
		...(platform && { platform }),
		...(outdated && { outdated: true }),
		sort: sort.key,
		dir: sort.dir,
	};
	const filterSignature = JSON.stringify([filters, pageSize]);

	// biome-ignore lint/correctness/useExhaustiveDependencies: a new filter starts at the first page
	useEffect(() => {
		setPage(1);
	}, [filterSignature]);

	const { data, isLoading, error } = useQuery({
		queryKey: ["inventory", "software", filters, page, pageSize],
		queryFn: () =>
			inventoryAPI
				.list({ ...filters, page, limit: pageSize })
				.then((r) => r.data),
		placeholderData: keepPreviousData,
	});
	const exportCsv = useMutation({
		mutationFn: () => inventoryAPI.exportCsv(filters),
		onError: (err) => toast.error(formatError(err)),
	});

	const items = data?.items || [];
	const total = data?.total || 0;
	const totals = data?.totals;
	const totalPages = Math.max(1, Math.ceil(total / pageSize));

	useEffect(() => {
		if (data && page > totalPages) setPage(totalPages);
	}, [data, page, totalPages, setPage]);

	const clearHostFilter = () =>
		setSearchParams(
			(prev) => {
				const next = new URLSearchParams(prev);
				next.delete("host");
				return next;
			},
			{ replace: true },
		);

	const showAll = () => {
		clearSearch();
		setPlatform("");
		setOutdated(false);
		if (hostFilter) clearHostFilter();
	};

	const hostCell = (item) => (
		<span className="inline-flex items-center gap-2">
			<OSIcon osType={item.os_type} className="h-4 w-4 flex-shrink-0" />
			{canViewHosts() ? (
				<Link
					to={`/inventory/hosts/${item.host_id}`}
					className="hover:text-primary-600 dark:hover:text-primary-400"
				>
					{item.host_name}
				</Link>
			) : (
				item.host_name
			)}
		</span>
	);
	const rowKey = (item) => `${item.host_id}:${item.package_id}`;

	return (
		<>
			{!hostId && (
				<div className="grid grid-cols-2 lg:grid-cols-4 gap-4 mb-6 flex-shrink-0">
					<StatCard
						icon={Boxes}
						label="Programs"
						value={totals?.programs}
						onClick={() => setSort({ key: "name", dir: "asc" })}
						title="Sort by program"
					/>
					<StatCard
						icon={Package}
						label="Installations"
						value={totals?.installations}
						onClick={showAll}
						title="Clear all filters"
					/>
					<StatCard
						icon={Server}
						label="Hosts"
						value={totals?.hosts}
						onClick={() => setSort({ key: "host", dir: "asc" })}
						title="Sort by host"
					/>
					<StatCard
						icon={Clock}
						label="Updates available"
						value={totals?.outdated}
						active={outdated}
						onClick={() => setOutdated((prev) => !prev)}
						title={
							outdated
								? "Show software without updates too"
								: "Show only software with updates"
						}
					/>
				</div>
			)}

			<div className="card flex-1 flex flex-col md:overflow-hidden min-h-0">
				<div className="p-4 flex flex-col sm:flex-row gap-4">
					<SearchBox
						value={searchTerm}
						onChange={setSearchTerm}
						label="Search the inventory"
						placeholder={
							hostId
								? "Search name, version or publisher..."
								: "Search name, version, publisher or host..."
						}
					/>
					{hostFilter && !hostId && (
						<button
							type="button"
							onClick={clearHostFilter}
							className="flex items-center gap-2 px-3 py-2 text-sm bg-primary-50 dark:bg-primary-900 border border-primary-200 dark:border-primary-700 rounded-md text-primary-700 dark:text-primary-300"
							title="Show all hosts"
						>
							<Server className="h-4 w-4" />
							{items[0]?.host_name || "One host"}
							<X className="h-4 w-4" />
						</button>
					)}
					{!hostId && (
						<PlatformSelect value={platform} onChange={setPlatform} />
					)}
					<label className="inline-flex items-center gap-2 text-sm text-secondary-700 dark:text-white whitespace-nowrap cursor-pointer">
						<input
							type="checkbox"
							checked={outdated}
							onChange={(e) => setOutdated(e.target.checked)}
							className="h-4 w-4 rounded border-secondary-300 dark:border-secondary-600 text-primary-600 focus:ring-primary-500"
						/>
						Only with updates
					</label>
					{canExportData() && (
						<button
							type="button"
							onClick={() => exportCsv.mutate()}
							disabled={exportCsv.isPending || total === 0}
							className="btn-outline flex items-center justify-center gap-2 whitespace-nowrap disabled:opacity-50 disabled:cursor-not-allowed"
							title="Download everything that matches the filters"
						>
							<Download className="h-4 w-4" />
							{exportCsv.isPending ? "Exporting..." : "Export CSV"}
						</button>
					)}
				</div>

				<div className="flex-1 px-4 pb-4 min-h-0 md:overflow-auto">
					{isLoading ? (
						<RefreshCw className="h-8 w-8 animate-spin text-primary-600 mx-auto my-12" />
					) : error ? (
						<div className="flex items-center gap-2 text-danger-700 dark:text-danger-300 py-8 justify-center">
							<AlertTriangle className="h-5 w-5" />
							{formatError(error)}
						</div>
					) : items.length === 0 ? (
						<div className="text-center py-8">
							<Boxes className="h-12 w-12 text-secondary-400 mx-auto mb-4" />
							<p className="text-secondary-500 dark:text-white">
								{hostId && !search && !outdated
									? "This host has not reported any software"
									: "No software matches your filters"}
							</p>
						</div>
					) : (
						<>
							<div className="md:hidden space-y-3">
								{items.map((item) => (
									<div
										key={rowKey(item)}
										className="card p-4 space-y-2 text-sm text-secondary-900 dark:text-white"
									>
										<div className="flex items-start justify-between gap-3">
											<Link
												to={`/packages/${encodeURIComponent(item.package_id)}`}
												className="font-semibold break-words min-w-0"
											>
												{item.name}
											</Link>
											<StatusBadge item={item} />
										</div>
										<p className="break-all">{item.version}</p>
										{item.publisher && <p>{item.publisher}</p>}
										<p>
											Installed at{" "}
											{formatInstallDate(item.installed_at) || "Unknown"}
										</p>
										{!hostId && hostCell(item)}
									</div>
								))}
							</div>
							<table className="hidden md:table min-w-full divide-y divide-secondary-200 dark:divide-secondary-600">
								<SortableHead
									columns={columns}
									sort={sort}
									onSort={toggleSort}
								/>
								<tbody className="bg-white dark:bg-secondary-800 divide-y divide-secondary-200 dark:divide-secondary-600 text-sm text-secondary-900 dark:text-white">
									{items.map((item) => (
										<tr
											key={rowKey(item)}
											className="hover:bg-secondary-50 dark:hover:bg-secondary-700"
										>
											<td className="px-3 py-2 font-medium max-w-[17rem]">
												<Link
													to={`/packages/${encodeURIComponent(item.package_id)}`}
													title={item.description || item.name}
													className="block truncate hover:text-primary-600 dark:hover:text-primary-400"
												>
													{item.name}
												</Link>
											</td>
											<td
												className="px-3 py-2 max-w-[11rem] truncate"
												title={item.version}
											>
												{item.version}
											</td>
											<td
												className="px-3 py-2 max-w-[11rem] truncate"
												title={item.publisher || undefined}
											>
												{item.publisher || "-"}
											</td>
											<td className="px-3 py-2 whitespace-nowrap">
												{formatInstallDate(item.installed_at) || "-"}
											</td>
											{!hostId && (
												<td className="px-3 py-2 whitespace-nowrap">
													{hostCell(item)}
												</td>
											)}
											<td className="px-3 py-2 whitespace-nowrap">
												<StatusBadge item={item} />
											</td>
											<td className="px-3 py-2 whitespace-nowrap">
												{item.repository || "-"}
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
		</>
	);
};

export default SoftwareInventory;
