import { openAsBlob } from "node:fs";
import { lstat } from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { sha256, verifyBundle } from "./artifacts.mjs";
import { packageVersion } from "./version.mjs";

function assertTag(ref, commit) {
	if (ref?.object?.type !== "commit" || ref.object.sha !== commit) {
		throw new Error("The version tag does not point to the validated commit.");
	}
}

function verifyUploaded(uploaded, expected, complete) {
	const seen = new Set();
	for (const entry of uploaded) {
		const asset = expected.find(({ name }) => name === entry.name);
		if (
			!asset ||
			seen.has(entry.name) ||
			entry.state !== "uploaded" ||
			entry.size !== asset.size ||
			entry.digest !== `sha256:${asset.sha256}`
		) {
			throw new Error(`Unexpected or incomplete release asset ${entry.name}.`);
		}
		seen.add(entry.name);
	}
	if (complete && seen.size !== expected.length)
		throw new Error("The complete verified asset set is required.");
	return seen;
}

async function matchingRelease(api, tag) {
	let match;
	for (let page = 1; ; page++) {
		const releases = await api(`/releases?per_page=100&page=${page}`);
		for (const release of releases) {
			if (release.tag_name !== tag) continue;
			if (match) throw new Error(`More than one release uses ${tag}.`);
			match = release;
		}
		if (releases.length < 100) return match;
	}
}

async function releaseAssets(dir, version, commit) {
	const { packages } = await verifyBundle(dir, version, commit, true);
	const assets = [...packages];
	for (const name of ["release-manifest.json", "SHA256SUMS.txt"]) {
		const file = join(dir, name);
		assets.push({
			name,
			size: (await lstat(file)).size,
			sha256: await sha256(file),
		});
	}
	return assets;
}

export async function verifyPublishedBundle({ dir, version, commit, api }) {
	const assets = await releaseAssets(dir, version, commit);
	const tag = `v${version}`;
	const release = await api(`/releases/tags/${tag}`);
	if (
		release.tag_name !== tag ||
		release.draft !== false ||
		release.prerelease !== false
	) {
		throw new Error(`Expected a published production release for ${tag}.`);
	}
	assertTag(await api(`/git/ref/tags/${tag}`), commit);
	verifyUploaded(
		await api(`/releases/${release.id}/assets?per_page=100`),
		assets,
		true,
	);
	return release.html_url;
}

export async function publishBundle({ dir, version, commit, api, upload }) {
	const assets = await releaseAssets(dir, version, commit);
	const tag = `v${version}`;
	const marker = `<!-- dirsync-release-commit: ${commit} -->`;
	let draft = await matchingRelease(api, tag);
	if (draft && (!draft.draft || !draft.body?.includes(marker))) {
		throw new Error(
			`Release ${tag} already exists or is not this commit's draft.`,
		);
	}

	const ref = await api(`/git/ref/tags/${tag}`, { missing: true });
	if (ref || draft) {
		assertTag(ref, commit);
	} else {
		const created = await api("/git/refs", {
			method: "POST",
			data: { ref: `refs/tags/${tag}`, sha: commit },
		});
		assertTag(created, commit);
	}
	draft ??= await api("/releases", {
		method: "POST",
		data: {
			tag_name: tag,
			target_commitish: commit,
			name: `DirSync ${tag}`,
			draft: true,
			generate_release_notes: true,
			body: `Built from commit \`${commit}\`.\n\n${marker}`,
		},
	});
	if (!draft.draft || draft.tag_name !== tag || !draft.body?.includes(marker)) {
		throw new Error("GitHub did not return the expected draft.");
	}
	const endpoint = `/releases/${draft.id}`;
	const existing = verifyUploaded(
		await api(`${endpoint}/assets?per_page=100`),
		assets,
		false,
	);
	for (const asset of assets) {
		if (!existing.has(asset.name))
			await upload(draft, asset.name, join(dir, asset.name));
	}

	verifyUploaded(await api(`${endpoint}/assets?per_page=100`), assets, true);
	assertTag(await api(`/git/ref/tags/${tag}`), commit);
	const result = await api(endpoint, {
		method: "PATCH",
		data: { draft: false },
	});
	if (result.draft || result.tag_name !== tag)
		throw new Error("GitHub did not publish the expected release.");
	return result.html_url;
}

export function github(repo, token) {
	if (!/^[a-zA-Z0-9_.-]+\/[a-zA-Z0-9_.-]+$/.test(repo ?? "") || !token) {
		throw new Error("GitHub repository and release token are required.");
	}
	const root = `https://api.github.com/repos/${repo}`;
	async function request(url, { method = "GET", body, missing = false } = {}) {
		const res = await fetch(url, {
			method,
			body,
			redirect: "error",
			signal: AbortSignal.timeout(180_000),
			headers: {
				Accept: "application/vnd.github+json",
				Authorization: `Bearer ${token}`,
				"X-GitHub-Api-Version": "2026-03-10",
				...(body
					? {
							"Content-Type":
								body instanceof Blob
									? "application/octet-stream"
									: "application/json",
						}
					: {}),
			},
		});
		if (missing && res.status === 404) return null;
		if (!res.ok)
			throw new Error(
				`GitHub ${method} ${new URL(url).pathname} returned HTTP ${res.status}.`,
			);
		return res.json();
	}
	return {
		api(path, { method, data, missing } = {}) {
			return request(root + path, {
				method,
				body: data === undefined ? undefined : JSON.stringify(data),
				missing,
			});
		},
		async upload(draft, name, file) {
			const base = draft.upload_url?.split("{")[0];
			const expected = `https://uploads.github.com/repos/${repo}/releases/${draft.id}/assets`;
			if (base !== expected) throw new Error("Unexpected GitHub upload URL.");
			console.log(`Uploading ${name}`);
			return request(`${base}?name=${encodeURIComponent(name)}`, {
				method: "POST",
				body: await openAsBlob(file),
			});
		},
	};
}

if (
	process.argv[1] &&
	import.meta.url === pathToFileURL(process.argv[1]).href
) {
	if (
		process.env.GITHUB_EVENT_NAME !== "push" ||
		process.env.GITHUB_REF !== "refs/heads/main"
	) {
		throw new Error("Publication requires the approved main push workflow.");
	}
	const [command, dir] = process.argv.slice(2);
	const version = packageVersion();
	if (
		(command !== "publish" && command !== "verify") ||
		!dir ||
		process.env.RELEASE_VERSION !== version
	)
		throw new Error("Unexpected approved release version.");
	const client = github(process.env.GITHUB_REPOSITORY, process.env.GH_TOKEN);
	const input = { dir, version, commit: process.env.GITHUB_SHA, ...client };
	if (command === "verify") {
		console.log(
			`Verified published release ${await verifyPublishedBundle(input)}`,
		);
	} else {
		console.log(`Published ${await publishApprovedBundle(input)}`);
	}
}

async function publishApprovedBundle(input) {
	const runID = process.env.GITHUB_RUN_ID;
	if (!/^\d+$/.test(runID ?? ""))
		throw new Error("The GitHub run ID is required.");
	const reviews = await input.api(`/actions/runs/${runID}/approvals`);
	if (
		!reviews.some(
			(review) =>
				review.state === "approved" &&
				review.environments.some(
					(environment) => environment.name === "production",
				),
		)
	) {
		throw new Error(
			"An explicit approval for the production environment is required.",
		);
	}
	return publishBundle(input);
}
