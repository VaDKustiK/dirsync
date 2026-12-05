import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

export function validateVersion(value) {
	if (
		typeof value !== "string" ||
		!/^(0|[1-9]\d{0,3})(\.(0|[1-9]\d{0,3})){2}$/.test(value)
	) {
		throw new Error(
			"Packaging requires a numeric major.minor.patch version in package.json.",
		);
	}
	return value;
}

export function packageVersion() {
	const read = (file) =>
		JSON.parse(readFileSync(new URL(`../${file}`, import.meta.url), "utf8"));
	const version = validateVersion(read("package.json").version);
	const lock = read("package-lock.json");
	if (lock.version !== version || lock.packages[""].version !== version) {
		throw new Error("Update package.json and package-lock.json together.");
	}
	return version;
}

export function compareVersions(a, b) {
	const left = validateVersion(a).split(".").map(Number);
	const right = validateVersion(b).split(".").map(Number);
	return left[0] - right[0] || left[1] - right[1] || left[2] - right[2];
}

if (
	process.argv[1] &&
	import.meta.url === pathToFileURL(process.argv[1]).href
) {
	console.log(packageVersion());
}
