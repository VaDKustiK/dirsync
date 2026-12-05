import assert from "node:assert/strict";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import {
	collectArtifacts,
	namesFor,
	platforms,
	recordPlatform,
	sha256,
	verifyBundle,
} from "./artifacts.mjs";
import { publishBundle, verifyPublishedBundle } from "./publish.mjs";
import { compareVersions, validateVersion } from "./version.mjs";

const version = "1.2.3";
const commit = "a".repeat(40);

function sampleFile(name) {
	if (name.endsWith(".exe")) return Buffer.from("4d5a001234", "hex");
	if (name.endsWith(".dmg")) {
		const bytes = Buffer.alloc(600);
		bytes.write("koly", 88);
		return bytes;
	}
	if (name.endsWith(".AppImage"))
		return Buffer.from("7f454c4600000000414902", "hex");
	if (name.endsWith(".deb")) return Buffer.from("!<arch>\n");
	if (name.endsWith(".rpm")) return Buffer.from("edabeedb", "hex");
	if (name.endsWith(".zst")) return Buffer.from("28b52ffd", "hex");
	return Buffer.from("1f8b08", "hex");
}

async function files(t) {
	const root = await mkdtemp(join(tmpdir(), "dirsync-publish-test-"));
	t.after(() => rm(root, { recursive: true, force: true }));
	const incoming = join(root, "incoming");
	await mkdir(incoming);
	for (const platform of platforms) {
		const dir = join(incoming, `dirsync-platform-${platform}`);
		await mkdir(dir);
		for (const name of namesFor(platform, version))
			await writeFile(join(dir, name), sampleFile(name));
		await recordPlatform(dir, platform, version, commit, true);
	}
	return { incoming, out: join(root, "verified") };
}

test("versions sort numerically and reject ambiguous or invalid versions", () => {
	assert.ok(compareVersions("1.10.0", "1.9.9") > 0);
	assert.equal(compareVersions("1.1.1", "1.1.1"), 0);
	assert.ok(compareVersions("0.9.0", "1.0.0") < 0);
	for (const value of [
		"v1.2.3",
		"1.2",
		"01.2.3",
		"1.2.3+build",
		"1.2.3-rc.1",
	]) {
		assert.throws(() => validateVersion(value));
	}
});

test("aggregate gate rejects a missing runner and packages from another commit", async (t) => {
	const { incoming, out } = await files(t);
	const dir = join(incoming, "dirsync-platform-macos-15");
	await recordPlatform(dir, "macos-15", version, "b".repeat(40), true);
	await assert.rejects(
		collectArtifacts(incoming, out, version, commit, true),
		/Build record mismatch/,
	);
	await rm(dir, { recursive: true });
	await assert.rejects(
		collectArtifacts(incoming, join(out, "retry"), version, commit, true),
		/Unexpected artifact set/,
	);
});

test("aggregate rejects a mislabeled package, wrong signing mode, and changed checksum", async (t) => {
	const { incoming, out } = await files(t);
	const win = join(incoming, "dirsync-platform-windows-2025");
	const installer = namesFor("windows-2025", version)[0];
	await writeFile(join(win, installer), "bogus");
	await assert.rejects(
		recordPlatform(win, "windows-2025", version, commit, true),
		/Unexpected package format/,
	);
	await writeFile(join(win, installer), sampleFile(installer));
	await recordPlatform(win, "windows-2025", version, commit, false);
	await assert.rejects(
		collectArtifacts(incoming, out, version, commit, true),
		/Build record mismatch/,
	);
	await recordPlatform(win, "windows-2025", version, commit, true);
	const complete = join(out, "complete");
	await collectArtifacts(incoming, complete, version, commit, true);
	const checksum = join(complete, "SHA256SUMS.txt");
	const original = await readFile(checksum, "utf8");
	await writeFile(
		checksum,
		`${original[0] === "0" ? "1" : "0"}${original.slice(1)}`,
	);
	await assert.rejects(
		verifyBundle(complete, version, commit, true),
		/checksum list mismatch/,
	);
});

function fakeGitHub({
	published = false,
	damaged = false,
	wrongTag = false,
} = {}) {
	const marker = `<!-- dirsync-release-commit: ${commit} -->`;
	const changes = [];
	const assets = [];
	let tag = wrongTag
		? { object: { type: "commit", sha: "b".repeat(40) } }
		: null;
	let release = published
		? { tag_name: `v${version}`, draft: false, body: marker }
		: null;
	return {
		changes,
		async api(path, { method = "GET", data } = {}) {
			if (method !== "GET") changes.push(`${method} ${path}`);
			if (path === "/releases?per_page=100&page=1")
				return release ? [release] : [];
			if (path === `/releases/tags/v${version}`)
				return { prerelease: false, ...release };
			if (path === `/git/ref/tags/v${version}`) return tag;
			if (path === "/git/refs" && method === "POST") {
				tag = { object: { type: "commit", sha: data.sha } };
				return tag;
			}
			if (path === "/releases" && method === "POST") {
				release = { id: 7, ...data };
				return release;
			}
			if (path === "/releases/7/assets?per_page=100") return assets;
			if (path === "/releases/7" && method === "PATCH") {
				assert.equal(data.draft, false);
				assert.equal(assets.length, 10);
				release.draft = false;
				return { ...release, html_url: "https://example.test/release" };
			}
			assert.fail(`Unexpected API call ${method} ${path}`);
		},
		async upload(draft, name, file) {
			assert.equal(draft.draft, true);
			const digest =
				damaged && assets.length === 0 ? "bad" : await sha256(file);
			assets.push({
				name,
				state: "uploaded",
				digest: `sha256:${digest}`,
				size: (await readFile(file)).length,
			});
		},
	};
}

test("publish writes a draft, verifies every remote digest and rejects duplicate versions", async (t) => {
	const { incoming, out } = await files(t);
	await collectArtifacts(incoming, out, version, commit, true);
	const input = { dir: out, version, commit };
	const github = fakeGitHub();
	assert.equal(
		await publishBundle({ ...input, ...github }),
		"https://example.test/release",
	);
	assert.deepEqual(github.changes, [
		"POST /git/refs",
		"POST /releases",
		"PATCH /releases/7",
	]);
	await assert.rejects(
		publishBundle({ ...input, ...github }),
		/already exists/,
	);
	assert.equal(github.changes.length, 3);

	const wrongTag = fakeGitHub({ wrongTag: true });
	await assert.rejects(
		publishBundle({ ...input, ...wrongTag }),
		/tag does not point/,
	);
	assert.deepEqual(wrongTag.changes, []);
	const damaged = fakeGitHub({ damaged: true });
	await assert.rejects(
		publishBundle({ ...input, ...damaged }),
		/incomplete release asset/,
	);
	assert.deepEqual(damaged.changes, ["POST /git/refs", "POST /releases"]);
});

test("read-only verification checks the published tag, asset set and digests", async (t) => {
	const { incoming, out } = await files(t);
	await collectArtifacts(incoming, out, version, commit, true);
	const github = fakeGitHub();
	const input = { dir: out, version, commit };
	await publishBundle({ ...input, ...github });
	const verify = (override) =>
		verifyPublishedBundle({
			...input,
			async api(path, options) {
				assert.equal(options?.method, undefined);
				const response = await github.api(path);
				return override ? override(path, response) : response;
			},
		});
	await verify();
	await assert.rejects(
		verify((path, response) =>
			path.startsWith("/releases/tags/")
				? { ...response, draft: true }
				: response,
		),
		/published production release/,
	);
	await assert.rejects(
		verify((path, response) =>
			path.startsWith("/git/ref/")
				? { object: { type: "commit", sha: "b".repeat(40) } }
				: response,
		),
		/tag does not point/,
	);
	await assert.rejects(
		verify((path, response) =>
			path.includes("/assets?") ? response.slice(1) : response,
		),
		/complete verified asset set/,
	);
	await assert.rejects(
		verify((path, response) =>
			path.includes("/assets?")
				? [{ ...response[0], digest: "sha256:changed" }, ...response.slice(1)]
				: response,
		),
		/incomplete release asset/,
	);
});

test("retry resumes the same draft without reuploading matching assets", async (t) => {
	const { incoming, out } = await files(t);
	await collectArtifacts(incoming, out, version, commit, true);
	const github = fakeGitHub();
	const attempts = [];
	const upload = async (draft, name, file) => {
		attempts.push(name);
		if (attempts.length === 2)
			throw new Error("Network interrupted the upload.");
		return github.upload(draft, name, file);
	};
	const input = { dir: out, version, commit, api: github.api, upload };
	await assert.rejects(publishBundle(input), /Network interrupted/);
	assert.deepEqual(github.changes, ["POST /git/refs", "POST /releases"]);
	assert.equal(await publishBundle(input), "https://example.test/release");
	assert.equal(attempts.filter((name) => name === attempts[0]).length, 1);
	assert.deepEqual(github.changes, [
		"POST /git/refs",
		"POST /releases",
		"PATCH /releases/7",
	]);
});
