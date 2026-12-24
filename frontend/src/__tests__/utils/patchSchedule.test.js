import { describe, expect, it } from "vitest";
import {
	describeCron,
	describeResult,
	fromCron,
	toCron,
} from "../../utils/patchSchedule";

describe("patch schedule times", () => {
	it.each([
		["0 3 * * *", "Daily at 03:00"],
		["30 23 * * 0,6", "Sat, Sun at 23:30"],
		["5 4 15 * *", "Monthly on day 15 at 04:05"],
	])("keeps %s through the form", (cron, text) => {
		expect(toCron(fromCron(cron))).toBe(cron);
		expect(describeCron(cron)).toBe(text);
	});

	it("sums up the last run", () => {
		expect(describeResult(null)).toBe("");
		expect(describeResult({ missed: true })).toMatch(/^Missed/);
		expect(
			describeResult({ started: 2, up_to_date: 1, skipped: [{}, {}] }),
		).toBe("2 started, 1 up to date, 2 skipped");
	});
});
