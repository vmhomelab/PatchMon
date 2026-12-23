const STATUS = {
	pending: ["badge-secondary", "Waiting for agent"],
	running: ["badge-primary", "Running"],
	completed: ["badge-success", "Completed"],
	failed: ["badge-danger", "Failed"],
	cancelled: ["badge-warning", "Cancelled"],
};

const CommandStatusBadge = ({ status }) => {
	const [className, label] = STATUS[status] || ["badge-secondary", status];
	return <span className={`${className} w-fit`}>{label}</span>;
};

export default CommandStatusBadge;
