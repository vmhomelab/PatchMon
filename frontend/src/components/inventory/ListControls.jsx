import {
	ArrowDown,
	ArrowUp,
	ArrowUpDown,
	ChevronLeft,
	ChevronRight,
	Search,
} from "lucide-react";
import { useEffect, useState } from "react";

const PAGE_SIZES = [25, 50, 100, 200];
const PAGE_SIZE_STORAGE_KEY = "inventory-page-size";

export const selectClass =
	"w-full px-3 py-2 border border-secondary-300 dark:border-secondary-600 rounded-md focus:ring-2 focus:ring-primary-500 focus:border-transparent bg-white dark:bg-secondary-800 text-secondary-900 dark:text-white";
const pagerClass =
	"p-2 rounded border border-secondary-300 dark:border-secondary-600 hover:bg-secondary-100 dark:hover:bg-secondary-600 disabled:opacity-50 disabled:cursor-not-allowed";

const storedPageSize = () => {
	const stored = Number(localStorage.getItem(PAGE_SIZE_STORAGE_KEY));
	return PAGE_SIZES.includes(stored) ? stored : 50;
};

/** Search, sort and paging state of one inventory list. */
export const useListControls = () => {
	const [searchTerm, setSearchTerm] = useState("");
	const [search, setSearch] = useState("");
	const [sort, setSort] = useState({ key: "name", dir: "asc" });
	const [page, setPage] = useState(1);
	const [pageSize, setPageSizeState] = useState(storedPageSize);

	useEffect(() => {
		const timer = setTimeout(() => setSearch(searchTerm.trim()), 400);
		return () => clearTimeout(timer);
	}, [searchTerm]);

	const clearSearch = () => {
		setSearchTerm("");
		setSearch("");
	};
	const setPageSize = (size) => {
		setPageSizeState(size);
		localStorage.setItem(PAGE_SIZE_STORAGE_KEY, String(size));
	};
	const toggleSort = (key) =>
		setSort((prev) => ({
			key,
			dir: prev.key === key && prev.dir === "asc" ? "desc" : "asc",
		}));

	return {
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
	};
};

export const SearchBox = ({ value, onChange, label, placeholder }) => (
	<div className="flex-1 relative">
		<Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-secondary-400 dark:text-white" />
		<input
			type="text"
			placeholder={placeholder}
			aria-label={label}
			value={value}
			onChange={(e) => onChange(e.target.value)}
			className={`${selectClass} pl-10 placeholder-secondary-500 dark:placeholder-secondary-400`}
		/>
	</div>
);

export const PlatformSelect = ({ value, onChange }) => (
	<div className="sm:w-48">
		<select
			value={value}
			onChange={(e) => onChange(e.target.value)}
			aria-label="Operating system"
			className={selectClass}
		>
			<option value="">All Systems</option>
			<option value="linux">Linux</option>
			<option value="windows">Windows</option>
			<option value="freebsd">FreeBSD</option>
		</select>
	</div>
);

/** Table head whose columns sort by `key`; a column without a key is plain text. */
export const SortableHead = ({ columns, sort, onSort }) => {
	const sortIcon = (column) => {
		if (sort.key !== column) return <ArrowUpDown className="h-4 w-4" />;
		return sort.dir === "asc" ? (
			<ArrowUp className="h-4 w-4" />
		) : (
			<ArrowDown className="h-4 w-4" />
		);
	};
	return (
		<thead className="bg-secondary-50 dark:bg-secondary-700 sticky top-0 z-10">
			<tr>
				{columns.map((c) => (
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
								onClick={() => onSort(c.key)}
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
	);
};

export const Pager = ({
	page,
	pageSize,
	total,
	onPageChange,
	onPageSizeChange,
}) => {
	const totalPages = Math.max(1, Math.ceil(total / pageSize));
	if (total === 0) return null;
	return (
		<div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 px-4 py-3 border-t border-secondary-200 dark:border-secondary-600 text-sm text-secondary-700 dark:text-white">
			<div className="flex items-center gap-4">
				<label className="flex items-center gap-2">
					Rows per page:
					<select
						value={pageSize}
						onChange={(e) => onPageSizeChange(Number(e.target.value))}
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
					{(page - 1) * pageSize + 1}-{Math.min(page * pageSize, total)} of{" "}
					{total}
				</span>
			</div>
			<div className="flex items-center gap-2">
				<button
					type="button"
					onClick={() => onPageChange(page - 1)}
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
					onClick={() => onPageChange(page + 1)}
					disabled={page >= totalPages}
					className={pagerClass}
					aria-label="Next page"
				>
					<ChevronRight className="h-4 w-4" />
				</button>
			</div>
		</div>
	);
};
