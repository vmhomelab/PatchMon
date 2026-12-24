/**
 * Format a memory size (in GiB from the agent) for display.
 * Shows 2 decimal places with the GiB unit label.
 */
export const formatMemoryGib = (value) => {
	if (value == null) return null;
	const num = Number(value);
	if (Number.isNaN(num)) return null;
	return `${num.toFixed(2)} GiB`;
};
