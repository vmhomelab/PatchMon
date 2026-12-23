import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
	WINDOWS_SSL_BYPASS,
	WINDOWS_TRUST_ALL_CLASS,
} from "../../utils/windowsInstall";

describe("WINDOWS_SSL_BYPASS", () => {
	it("compiles the same policy as the install script", () => {
		const script = readFileSync(
			resolve(
				process.cwd(),
				"../server-source-code/internal/agents/patchmon_install_windows.ps1",
			),
			"utf8",
		);
		expect(script).toContain(`Add-Type '${WINDOWS_TRUST_ALL_CLASS}'`);
	});

	it("is a one-line prefix without a script block callback", () => {
		expect(WINDOWS_SSL_BYPASS).not.toContain("\n");
		expect(WINDOWS_SSL_BYPASS).not.toContain("Callback = {");
		expect(WINDOWS_SSL_BYPASS.endsWith("; ")).toBe(true);
	});
});
