/** Splits what was typed into package names. */
export const parsePatterns = (text) => [
	...new Set(text.split(/[\s,;]+/).filter(Boolean)),
];

/** Whether a package name matches a pattern in which * stands for any characters. */
export const matchesPattern = (pattern, name) => {
	const parts = pattern.split("*");
	if (parts.length === 1) return pattern === name;
	const last = parts.pop();
	const first = parts.shift();
	if (!name.startsWith(first)) return false;
	let position = first.length;
	for (const part of parts) {
		const found = name.indexOf(part, position);
		if (found < 0) return false;
		position = found + part.length;
	}
	return name.length - last.length >= position && name.endsWith(last);
};
