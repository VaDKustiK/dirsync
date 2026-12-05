import { createHash } from "node:crypto";
import { createReadStream } from "node:fs";
import {
	copyFile,
	lstat,
	mkdir,
	open,
	readdir,
	readFile,
	writeFile,
} from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { packageVersion, validateVersion } from "./version.mjs";

export const platforms = [
	"windows-2025",
	"macos-15",
	"macos-15-intel",
	"ubuntu-24.04",
];
const manifestName = "release-manifest.json";
const checksumName = "SHA256SUMS.txt";

function requireCommit(commit) {
	if (!/^[0-9a-f]{40}$/.test(commit ?? ""))
		throw new Error("Expected a full Git commit SHA.");
	return commit;
}

export function namesFor(platform, version) {
	validateVersion(version);
	switch (platform) {
		case "windows-2025":
			return [`DirSync_${version}_windows_x64_setup.exe`];
		case "macos-15":
			return [`DirSync_${version}_macos_arm64.dmg`];
		case "macos-15-intel":
			return [`DirSync_${version}_macos_x64.dmg`];
		case "ubuntu-24.04":
			return [
				`DirSync_${version}_linux_x64.AppImage`,
				`dirsync_${version}_amd64.deb`,
				`dirsync-${version}-1.x86_64.rpm`,
				`dirsync-${version}-1-x86_64.pkg.tar.zst`,
				`dirsync-${version}-arch-source.tar.gz`,
			];
		default:
			throw new Error(`Unexpected platform ${platform}.`);
	}
}

export async function sha256(path) {
	const hash = createHash("sha256");
	for await (const chunk of createReadStream(path)) hash.update(chunk);
	return hash.digest("hex");
}

async function checkHeader(path, name, size) {
	const headers = [
		[".exe", 0, "4d5a"],
		[".AppImage", 0, "7f454c46"],
		[".AppImage", 8, "414902"],
		[".dmg", size - 512, "6b6f6c79"],
		[".deb", 0, "213c617263683e0a"],
		[".rpm", 0, "edabeedb"],
		[".pkg.tar.zst", 0, "28b52ffd"],
		[".tar.gz", 0, "1f8b08"],
	];
	const file = await open(path, "r");
	try {
		for (const [extension, offset, hex] of headers) {
			if (!name.endsWith(extension)) continue;
			const expected = Buffer.from(hex, "hex");
			const actual = Buffer.alloc(expected.length);
			if (
				offset < 0 ||
				(await file.read(actual, 0, actual.length, offset)).bytesRead !==
					actual.length ||
				!actual.equals(expected)
			) {
				throw new Error(`Unexpected package format for ${name}.`);
			}
		}
	} finally {
		await file.close();
	}
}

async function asset(dir, name) {
	const path = join(dir, name);
	const info = await lstat(path);
	if (!info.isFile() || info.size === 0)
		throw new Error(`Expected a nonempty regular file at ${name}.`);
	await checkHeader(path, name, info.size);
	return { name, size: info.size, sha256: await sha256(path) };
}

async function exactFiles(dir, expected) {
	const actual = (await readdir(dir)).sort();
	if (JSON.stringify(actual) !== JSON.stringify([...expected].sort())) {
		throw new Error(
			`Unexpected artifact set in ${dir}. Expected ${expected.join(", ")}.`,
		);
	}
}

function json(value) {
	return `${JSON.stringify(value, null, 2)}\n`;
}

function identical(actual, expected, message) {
	if (JSON.stringify(actual) !== JSON.stringify(expected))
		throw new Error(message);
}

export async function recordPlatform(
	dir,
	platform,
	version,
	commit,
	production,
) {
	const packages = await Promise.all(
		namesFor(platform, version).map((name) => asset(dir, name)),
	);
	const build = {
		version,
		commit: requireCommit(commit),
		platform,
		production,
		packages,
	};
	await writeFile(join(dir, "build.json"), json(build));
	return build;
}

export async function collectArtifacts(
	indir,
	outdir,
	version,
	commit,
	production,
) {
	requireCommit(commit);
	await exactFiles(
		indir,
		platforms.map((platform) => `dirsync-platform-${platform}`),
	);
	await mkdir(outdir);
	for (const platform of platforms) {
		const from = join(indir, `dirsync-platform-${platform}`);
		const names = namesFor(platform, version);
		await exactFiles(from, [...names, "build.json"]);
		const packages = await Promise.all(names.map((name) => asset(from, name)));
		const record = JSON.parse(await readFile(join(from, "build.json"), "utf8"));
		identical(
			record,
			{ version, commit, platform, production, packages },
			`Build record mismatch for ${platform}.`,
		);
		for (const name of names)
			await copyFile(join(from, name), join(outdir, name));
	}
	const packages = await allAssets(outdir, version);
	await writeFile(
		join(outdir, manifestName),
		json({ version, commit, production, packages }),
	);
	await writeFile(
		join(outdir, checksumName),
		await checksums(outdir, packages),
	);
	return verifyBundle(outdir, version, commit, production);
}

function allNames(version) {
	return platforms.flatMap((platform) => namesFor(platform, version)).sort();
}

function allAssets(dir, version) {
	return Promise.all(allNames(version).map((name) => asset(dir, name)));
}

async function checksums(dir, packages) {
	return [
		...packages.map(({ name, sha256 }) => `${sha256}  ${name}`),
		`${await sha256(join(dir, manifestName))}  ${manifestName}`,
		"",
	].join("\n");
}

export async function verifyBundle(dir, version, commit, production) {
	requireCommit(commit);
	await exactFiles(dir, [...allNames(version), manifestName, checksumName]);
	const packages = await allAssets(dir, version);
	const build = { version, commit, production, packages };
	identical(
		JSON.parse(await readFile(join(dir, manifestName), "utf8")),
		build,
		"Release manifest mismatch.",
	);
	if (
		(await readFile(join(dir, checksumName), "utf8")) !==
		(await checksums(dir, packages))
	) {
		throw new Error("Release checksum list mismatch.");
	}
	return build;
}

if (
	process.argv[1] &&
	import.meta.url === pathToFileURL(process.argv[1]).href
) {
	const [command, ...args] = process.argv.slice(2);
	const version = packageVersion();
	const commit = requireCommit(process.env.GITHUB_SHA);
	const production = process.env.DIRSYNC_PRODUCTION === "true";
	if (command === "record" && args.length === 2) {
		await recordPlatform(args[0], args[1], version, commit, production);
	} else if (command === "collect" && args.length === 2) {
		await collectArtifacts(args[0], args[1], version, commit, production);
	} else if (command === "verify" && args.length === 1) {
		await verifyBundle(args[0], version, commit, production);
	} else {
		throw new Error(
			"Expected record <dir> <platform>, collect <input> <output>, or verify <dir>.",
		);
	}
}
