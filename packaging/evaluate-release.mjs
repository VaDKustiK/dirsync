import { execFileSync } from "node:child_process";
import { appendFileSync, readFileSync } from "node:fs";
import { github } from "./publish.mjs";
import { compareVersions, packageVersion } from "./version.mjs";

const { before, after, forced, deleted } = JSON.parse(
	readFileSync(process.env.GITHUB_EVENT_PATH, "utf8"),
);
const version = packageVersion();
const head = execFileSync("git", ["rev-parse", "HEAD"], {
	encoding: "utf8",
}).trim();
if (
	process.env.GITHUB_REF !== "refs/heads/main" ||
	head !== after ||
	head !== process.env.GITHUB_SHA
) {
	throw new Error("Release evaluation requires the exact main push checkout.");
}

let eligible = false;
if (
	forced ||
	deleted ||
	!/^[0-9a-f]{40}$/.test(before ?? "") ||
	/^0+$/.test(before)
) {
	console.log("This push does not qualify for a production release.");
} else {
	execFileSync("git", ["merge-base", "--is-ancestor", before, head]);
	const previous = JSON.parse(
		execFileSync("git", ["show", `${before}:package.json`], {
			encoding: "utf8",
		}),
	).version;
	const order = compareVersions(version, previous);
	if (order < 0)
		throw new Error(`Version moved backwards from ${previous} to ${version}.`);
	eligible = order > 0 && process.env.DIRSYNC_PRODUCTION_RELEASES === "true";
	if (eligible) {
		const { api } = github(process.env.GITHUB_REPOSITORY, process.env.GH_TOKEN);
		const existing = await api(`/releases/tags/v${version}`, { missing: true });
		if (existing && !existing.draft) {
			throw new Error(`Version v${version} is already published.`);
		}
		const tag = await api(`/git/ref/tags/v${version}`, { missing: true });
		if (tag && (tag.object?.type !== "commit" || tag.object.sha !== head)) {
			throw new Error(`Version tag v${version} already points elsewhere.`);
		}
	}
	console.log(
		eligible
			? `Production release candidate v${version} at ${head}.`
			: order === 0
				? "Version unchanged."
				: "Version increased. Production publishing is disabled.",
	);
}

appendFileSync(
	process.env.GITHUB_OUTPUT,
	`eligible=${eligible}\nversion=${version}\n`,
);
