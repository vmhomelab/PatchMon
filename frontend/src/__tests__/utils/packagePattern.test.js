import { describe, expect, it } from "vitest";
import { matchesPattern, parsePatterns } from "../../utils/packagePattern";

describe("packagePattern", () => {
	it("splits typed package names", () => {
		expect(
			parsePatterns(" docker-ce,\npostgresql*  docker-ce;nginx\n"),
		).toEqual(["docker-ce", "postgresql*", "nginx"]);
	});

	it.each([
		["docker-ce", "docker-ce", true],
		["docker-ce", "docker-ce-cli", false],
		["postgresql*", "postgresql-16", true],
		["postgresql*", "libpostgresql", false],
		["*-dbg", "nginx-dbg", true],
		["lib*-dev", "libssl-dev", true],
		["lib*-dev", "lib-de", false],
		["a*a", "a", false],
		["a.b", "axb", false],
	])("%s against %s", (pattern, name, expected) => {
		expect(matchesPattern(pattern, name)).toBe(expected);
	});
});
