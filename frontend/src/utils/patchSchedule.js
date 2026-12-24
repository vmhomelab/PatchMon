export const WEEKDAYS = [
	[1, "Mon"],
	[2, "Tue"],
	[3, "Wed"],
	[4, "Thu"],
	[5, "Fri"],
	[6, "Sat"],
	[0, "Sun"],
];

const DAY_NAMES = Object.fromEntries(WEEKDAYS);

/** Builds the cron expression the server stores for a schedule. */
export const toCron = ({ frequency, time, weekdays, monthDay }) => {
	const [hour, minute] = time.split(":").map(Number);
	const at = `${minute} ${hour}`;
	if (frequency === "monthly") return `${at} ${monthDay} * *`;
	if (frequency === "weekly")
		return `${at} * * ${[...weekdays].sort((a, b) => a - b).join(",")}`;
	return `${at} * * *`;
};

/** Reads a stored cron expression back into the fields of the form. */
export const fromCron = (expr) => {
	const [minute, hour, day, , weekday] = expr.split(" ");
	const time = `${hour.padStart(2, "0")}:${minute.padStart(2, "0")}`;
	if (day !== "*")
		return { frequency: "monthly", time, weekdays: [0], monthDay: Number(day) };
	if (weekday !== "*")
		return {
			frequency: "weekly",
			time,
			weekdays: weekday.split(",").map(Number),
			monthDay: 1,
		};
	return { frequency: "daily", time, weekdays: [0], monthDay: 1 };
};

export const describeCron = (expr) => {
	const { frequency, time, weekdays, monthDay } = fromCron(expr);
	if (frequency === "monthly") return `Monthly on day ${monthDay} at ${time}`;
	if (frequency === "weekly") {
		const names = WEEKDAYS.filter(([day]) => weekdays.includes(day));
		return `${names.map(([day]) => DAY_NAMES[day]).join(", ")} at ${time}`;
	}
	return `Daily at ${time}`;
};

/** One line on what a schedule did when it was last due, or "" before that. */
export const describeResult = (result) => {
	if (!result) return "";
	if (result.missed) return "Missed: the server was not running";
	const parts = [`${result.started} started`];
	if (result.up_to_date) parts.push(`${result.up_to_date} up to date`);
	if (result.skipped?.length) parts.push(`${result.skipped.length} skipped`);
	return parts.join(", ");
};
