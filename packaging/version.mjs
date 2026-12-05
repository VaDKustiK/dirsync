import { readFileSync } from "node:fs";

const { version } = JSON.parse(
	readFileSync(new URL("../package.json", import.meta.url), "utf8"),
);

if (typeof version !== "string" || !/^(0|[1-9]\d{0,3})(\.(0|[1-9]\d{0,3})){2}$/.test(version)) {
	throw new Error("Packaging requires a numeric major.minor.patch version in package.json.");
}
console.log(version);
