import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import {
	AlertTriangle,
	ArrowDown,
	ArrowUp,
	ArrowUpDown,
	Boxes,
	ChevronLeft,
	ChevronRight,
	Clock,
	Download,
	Package,
	RefreshCw,
	Search,
	Server,
	X,
} from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useAuth } from "../contexts/AuthContext";
import { useToast } from "../contexts/ToastContext";
import { usePageRefresh } from "../hooks/usePageRefresh";
import { formatError, formatInstallDate, inventoryAPI } from "../utils/api";
import { OSIcon } from "../utils/osIcons.jsx";

const REFRESH_KEYS = [["inventory"]];
const PAGE_SIZES = [25, 50, 100, 200];
const PAGE_SIZE_STORAGE_KEY = "inventory-page-size";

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

const selectClass =
	"w-full px-3 py-2 border border-secondary-300 dark:border-secondary-600 rounded-md focus:ring-2 focus:ring-primary-500 focus:border-transparent bg-white dark:bg-secondary-800 text-secondary-900 dark:text-white";
const pagerClass =
	"p-2 rounded border border-secondary-300 dark:border-secondary-600 hover:bg-secondary-100 dark:hover:bg-secondary-600 disabled:opacity-50 disabled:cursor-not-allowed";

const storedPageSize = () => {
	const stored = Number(localStorage.getItem(PAGE_SIZE_STORAGE_KEY));
	return PAGE_SIZES.includes(stored) ? stored : 50;
};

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

const Inventory = () => {
	const toast = useToast();
	const { canExportData, canViewHosts } = useAuth();
	const [searchParams, setSearchParams] = useSearchParams();
	const hostFilter = searchParams.get("host") || "";
	const [searchTerm, setSearchTerm] = useState("");
	const [search, setSearch] = useState("");
	const [platform, setPlatform] = useState("");
	const [outdated, setOutdated] = useState(false);
	const [sort, setSort] = useState({ key: "name", dir: "asc" });
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(storedPageSize);

	useEffect(() => {
		const timer = setTimeout(() => setSearch(searchTerm.trim()), 400);
		return () => clearTimeout(timer);
	}, [searchTerm]);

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
		queryKey: ["inventory", filters, page, pageSize],
		queryFn: () =>
			inventoryAPI
				.list({ ...filters, page, limit: pageSize })
				.then((r) => r.data),
		placeholderData: keepPreviousData,
	});
	const { refresh, isRefreshing } = usePageRefresh(REFRESH_KEYS);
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
	}, [data, page, totalPages]);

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
		setSearchTerm("");
		setSearch("");
		setPlatform("");
		setOutdated(false);
		if (hostFilter) clearHostFilter();
	};

	const handleSort = (key) =>
		setSort((prev) => ({
			key,
			dir: prev.key === key && prev.dir === "asc" ? "desc" : "asc",
		}));

	const sortIcon = (column) => {
		if (sort.key !== column) return <ArrowUpDown className="h-4 w-4" />;
		return sort.dir === "asc" ? (
			<ArrowUp className="h-4 w-4" />
		) : (
			<ArrowDown className="h-4 w-4" />
		);
	};

	const hostCell = (item) => (
		<span className="inline-flex items-center gap-2">
			<OSIcon osType={item.os_type} className="h-4 w-4 flex-shrink-0" />
			{canViewHosts() ? (
				<Link
					to={`/hosts/${item.host_id}`}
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
		<div className="min-h-[calc(100vh-var(--app-main-inset))] flex flex-col">
			<div className="flex flex-wrap items-center justify-between gap-3 mb-6">
				<div>
					<h1 className="text-2xl font-semibold text-secondary-900 dark:text-white">
						Inventory
					</h1>
					<p className="text-sm text-secondary-600 dark:text-white mt-1">
						Software installed on your Linux, FreeBSD and Windows hosts
					</p>
				</div>
				<div className="flex items-center gap-3">
					{canExportData() && (
						<button
							type="button"
							onClick={() => exportCsv.mutate()}
							disabled={exportCsv.isPending || total === 0}
							className="btn-outline flex items-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
							title="Download everything that matches the filters"
						>
							<Download className="h-4 w-4" />
							{exportCsv.isPending ? "Exporting..." : "Export CSV"}
						</button>
					)}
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

			<div className="card flex-1 flex flex-col md:overflow-hidden min-h-0">
				<div className="p-4 flex flex-col sm:flex-row gap-4">
					<div className="flex-1 relative">
						<Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-secondary-400 dark:text-white" />
						<input
							type="text"
							placeholder="Search name, version, publisher or host..."
							aria-label="Search the inventory"
							value={searchTerm}
							onChange={(e) => setSearchTerm(e.target.value)}
							className={`${selectClass} pl-10 placeholder-secondary-500 dark:placeholder-secondary-400`}
						/>
					</div>
					{hostFilter && (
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
					<div className="sm:w-48">
						<select
							value={platform}
							onChange={(e) => setPlatform(e.target.value)}
							aria-label="Operating system"
							className={selectClass}
						>
							<option value="">All Systems</option>
							<option value="linux">Linux</option>
							<option value="windows">Windows</option>
							<option value="freebsd">FreeBSD</option>
						</select>
					</div>
					<label className="inline-flex items-center gap-2 text-sm text-secondary-700 dark:text-white whitespace-nowrap cursor-pointer">
						<input
							type="checkbox"
							checked={outdated}
							onChange={(e) => setOutdated(e.target.checked)}
							className="h-4 w-4 rounded border-secondary-300 dark:border-secondary-600 text-primary-600 focus:ring-primary-500"
						/>
						Only with updates
					</label>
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
								No software matches your filters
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
										{hostCell(item)}
									</div>
								))}
							</div>
							<table className="hidden md:table min-w-full divide-y divide-secondary-200 dark:divide-secondary-600">
								<thead className="bg-secondary-50 dark:bg-secondary-700 sticky top-0 z-10">
									<tr>
										{COLUMNS.map((c) => (
											<th
												key={c.label}
												aria-sort={
													c.key && sort.key === c.key
														? sort.dir === "asc"
															? "ascending"
															: "descending"
														: undefined
												}
												className="px-3 py-2 text-left text-xs font-medium text-secondary-500 dark:text-white uppercase tracking-wider whitespace-nowrap"
											>
												{c.key ? (
													<button
														type="button"
														onClick={() => handleSort(c.key)}
														className="flex items-center gap-1 uppercase hover:text-secondary-700 dark:hover:text-secondary-200"
													>
														{c.label}
														{sortIcon(c.key)}
													</button>
												) : (
													c.label
												)}
											</th>
										))}
									</tr>
								</thead>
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
											<td className="px-3 py-2 whitespace-nowrap">
												{hostCell(item)}
											</td>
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

				{total > 0 && (
					<div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 px-4 py-3 border-t border-secondary-200 dark:border-secondary-600 text-sm text-secondary-700 dark:text-white">
						<div className="flex items-center gap-4">
							<label className="flex items-center gap-2">
								Rows per page:
								<select
									value={pageSize}
									onChange={(e) => {
										setPageSize(Number(e.target.value));
										localStorage.setItem(PAGE_SIZE_STORAGE_KEY, e.target.value);
									}}
									className="border border-secondary-300 dark:border-secondary-600 rounded px-2 py-1 bg-white dark:bg-secondary-700 text-secondary-900 dark:text-white min-h-[36px]"
								>
									{PAGE_SIZES.map((size) => (
										<option key={size} value={size}>
											{size}
										</option>
									))}
								</select>
							</label>
							<span>
								{(page - 1) * pageSize + 1}-{Math.min(page * pageSize, total)}{" "}
								of {total}
							</span>
						</div>
						<div className="flex items-center gap-2">
							<button
								type="button"
								onClick={() => setPage((p) => p - 1)}
								disabled={page <= 1}
								className={pagerClass}
								aria-label="Previous page"
							>
								<ChevronLeft className="h-4 w-4" />
							</button>
							<span>
								Page {page} of {totalPages}
							</span>
							<button
								type="button"
								onClick={() => setPage((p) => p + 1)}
								disabled={page >= totalPages}
								className={pagerClass}
								aria-label="Next page"
							>
								<ChevronRight className="h-4 w-4" />
							</button>
						</div>
					</div>
				)}
			</div>
		</div>
	);
};

export default Inventory;
