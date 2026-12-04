import { useState } from "react";
import {
	type ComparisonPage,
	ComparisonPreview,
} from "./comparison-preview.tsx";
import { call } from "./local-bridge.ts";

type Side = "source" | "destination";
const sides = ["source", "destination"] as const;
const labels = { source: "Source", destination: "Destination" };

export function LocalFolders() {
	const [folders, setFolders] = useState<Record<Side, string>>({
		source: "",
		destination: "",
	});
	const [results, setResults] = useState<{
		mode: string;
		page: ComparisonPage;
	}>();
	const [mode, setMode] = useState("quick");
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
			const page = await call<ComparisonPage>("CompareFolders", mode);
			setResults({ mode, page });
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
			<p>Compare two folders on this computer to preview what is missing.</p>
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
					</section>
				))}
			</div>
			<div className="folder-actions comparison-controls">
				<label className="comparison-mode">
					Comparison mode
					<select
						className="action"
						value={mode}
						disabled={!!busy}
						onChange={(event) => setMode(event.target.value)}
					>
						<option value="quick">Quick</option>
						<option value="verified">Verified (SHA-256)</option>
					</select>
				</label>
				<button
					className="action primary-action"
					type="button"
					disabled={!!busy || !folders.source || !folders.destination}
					onClick={scan}
				>
					Compare folders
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
			{results && (
				<ComparisonPreview
					key={results.page.revision}
					initial={results.page}
					mode={results.mode}
				/>
			)}
		</section>
	);
}
