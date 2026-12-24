import { Boxes, RefreshCw, Server } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import HostInventory from "../components/inventory/HostInventory";
import SoftwareInventory from "../components/inventory/SoftwareInventory";
import { useAuth } from "../contexts/AuthContext";
import { usePageRefresh } from "../hooks/usePageRefresh";

const REFRESH_KEYS = [["inventory"]];
const TABS = [
	{ id: "software", label: "Software", icon: Boxes, to: "/inventory" },
	{ id: "hosts", label: "Hosts", icon: Server, to: "/inventory?tab=hosts" },
];

const Inventory = () => {
	const { canViewHosts } = useAuth();
	const [searchParams] = useSearchParams();
	const { refresh, isRefreshing } = usePageRefresh(REFRESH_KEYS);
	const activeTab =
		canViewHosts() && searchParams.get("tab") === "hosts"
			? "hosts"
			: "software";

	return (
		<div className="min-h-[calc(100vh-var(--app-main-inset))] flex flex-col">
			<div className="flex flex-wrap items-center justify-between gap-3 mb-4">
				<div>
					<h1 className="text-2xl font-semibold text-secondary-900 dark:text-white">
						Inventory
					</h1>
					<p className="text-sm text-secondary-600 dark:text-white mt-1">
						Software and hardware of your Linux, FreeBSD and Windows hosts
					</p>
				</div>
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

			{canViewHosts() && (
				<nav
					className="flex gap-6 mb-6 border-b border-secondary-200 dark:border-secondary-600"
					aria-label="Inventory views"
				>
					{TABS.map(({ id, label, icon: Icon, to }) => (
						<Link
							key={id}
							to={to}
							aria-current={activeTab === id ? "page" : undefined}
							className={`${
								activeTab === id
									? "border-primary-500 text-primary-600 dark:text-primary-400"
									: "border-transparent text-secondary-500 hover:text-secondary-700 hover:border-secondary-300 dark:text-white dark:hover:text-primary-400"
							} -mb-px py-3 px-1 border-b-2 font-medium text-sm flex items-center gap-2`}
						>
							<Icon className="h-4 w-4" />
							{label}
						</Link>
					))}
				</nav>
			)}

			{activeTab === "hosts" ? <HostInventory /> : <SoftwareInventory />}
		</div>
	);
};

export default Inventory;
