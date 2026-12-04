import { useState } from "react";

type Side = "source" | "destination";
const sides = ["source", "destination"] as const;
const labels = { source: "Source", destination: "Destination" };

type Summary = {
	files: number;
	folders: number;
	skipped: number;
	entries: { path: string; kind: "folder" | "file"; size: number }[];
	issues: { id: number; path: string; reason: string }[];
};

async function call<T>(method: string, ...args: string[]): Promise<T> {
	const { Call } = await import("@wailsio/runtime");
	return Call.ByName(`dirsync/src/localfs.Service.${method}`, ...args);
}

export function LocalFolders() {
	const [folders, setFolders] = useState<Record<Side, string>>({
		source: "",
		destination: "",
	});
	const [results, setResults] = useState<Record<Side, Summary>>();
	const [busy, setBusy] = useState<Side | "scan">();
	const [cancelling, setCancelling] = useState(false);
	const [error, setError] = useState("");
	const [message, setMessage] = useState("");

	async function chooseFolder(side: Side) {
		setBusy(side);
		setError("");
		setMessage("");
		try {
			const folder = await call<string>("SelectFolder", side);
			if (folder) {
				setFolders((previous) => ({ ...previous, [side]: folder }));
				setResults(undefined);
			}
		} catch (err) {
			setError(String(err));
		} finally {
			setBusy(undefined);
		}
	}

	async function scan() {
		setBusy("scan");
		setError("");
		setMessage("");
		setResults(undefined);
		try {
			setResults(await call<Record<Side, Summary>>("ScanFolders"));
		} catch (err) {
			if (String(err).includes("context canceled"))
				setMessage("Scan cancelled.");
			else setError(String(err));
		} finally {
			setBusy(undefined);
			setCancelling(false);
		}
	}

	async function cancel() {
		setCancelling(true);
		try {
			await call("CancelScan");
		} catch (err) {
			setError(String(err));
			setCancelling(false);
		}
	}

	return (
		<section
			className="panel local-folders"
			aria-labelledby="local-folders-heading"
		>
			<h2 id="local-folders-heading">Local folders</h2>
			<p>Scan two folders on this computer to preview their contents.</p>
			<div className="folder-grid">
				{sides.map((side) => (
					<section
						className="folder-card"
						key={side}
						aria-labelledby={`${side}-heading`}
					>
						<h3 id={`${side}-heading`}>{labels[side]}</h3>
						<p className="folder-path">
							{folders[side] || "No folder selected"}
						</p>
						<button
							className="action"
							type="button"
							disabled={!!busy}
							onClick={() => chooseFolder(side)}
						>
							Choose {side} folder
						</button>
						{results && <FolderResult summary={results[side]} />}
					</section>
				))}
			</div>
			<div className="folder-actions">
				<button
					className="action primary-action"
					type="button"
					disabled={!!busy || !folders.source || !folders.destination}
					onClick={scan}
				>
					Scan folders
				</button>
				{busy === "scan" && (
					<button
						className="action"
						type="button"
						disabled={cancelling}
						onClick={cancel}
					>
						Cancel scan
					</button>
				)}
			</div>
			<div role="status">
				{busy === "scan"
					? cancelling
						? "Cancelling…"
						: "Scanning folders…"
					: message}
			</div>
			{error && <p role="alert">{error}</p>}
		</section>
	);
}

function FolderResult({ summary }: { summary: Summary }) {
	const fileLabel = summary.files === 1 ? "file" : "files";
	const folderLabel = summary.folders === 1 ? "folder" : "folders";
	return (
		<div className="folder-result">
			<p>
				{summary.files} {fileLabel}, {summary.folders} {folderLabel},{" "}
				{summary.skipped} skipped
			</p>
			{summary.entries.length > 0 && (
				<details>
					<summary>Preview ({summary.entries.length})</summary>
					<ul>
						{summary.entries.map((entry) => (
							<li key={entry.path}>
								{entry.path}{" "}
								<span>
									({entry.kind === "file" ? `${entry.size} bytes` : "folder"})
								</span>
							</li>
						))}
					</ul>
				</details>
			)}
			{summary.issues.length > 0 && (
				<details>
					<summary>Skipped entries ({summary.issues.length} shown)</summary>
					<ul>
						{summary.issues.map((issue) => (
							<li key={issue.id}>
								{issue.path} <span>({issue.reason})</span>
							</li>
						))}
					</ul>
				</details>
			)}
		</div>
	);
}
