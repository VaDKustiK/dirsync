import { useState } from "react";
import { pairCall } from "./directory-pairs.tsx";
import { type readTheme, themes } from "./theme.ts";

export function Settings({
	theme,
	selectTheme,
	confirmSync,
	setConfirmSync,
	historyCount,
}: {
	theme: ReturnType<typeof readTheme>;
	selectTheme: (value: ReturnType<typeof readTheme>) => void;
	confirmSync: boolean;
	setConfirmSync: (value: boolean) => void;
	historyCount: number;
}) {
	const [report, setReport] = useState("");
	const [confirmClear, setConfirmClear] = useState(false);
	const [notice, setNotice] = useState("");
	const [error, setError] = useState("");
	const [busy, setBusy] = useState(false);

	async function perform(action: () => Promise<void>) {
		setBusy(true);
		setError("");
		setNotice("");
		try {
			await action();
		} catch (err) {
			setError(String(err));
		} finally {
			setBusy(false);
		}
	}

	return (
		<>
			<fieldset className="panel">
				<legend>Appearance</legend>
				<div className="theme-options">
					{themes.map(({ value, label }) => (
						<label className="theme-option" key={value}>
							<input
								checked={theme === value}
								name="theme"
								onChange={() => selectTheme(value)}
								type="radio"
							/>
							{label}
						</label>
					))}
				</div>
			</fieldset>
			<fieldset className="panel">
				<legend>Transfers</legend>
				<label className="theme-option">
					<input
						checked={confirmSync}
						onChange={(event) => setConfirmSync(event.target.checked)}
						type="checkbox"
					/>
					Ask for confirmation before Manual Sync
				</label>
			</fieldset>
			<section className="panel device-panel" aria-labelledby="settings-local">
				<h2 id="settings-local">Local data</h2>
				{!confirmClear ? (
					<button
						className="action"
						type="button"
						disabled={historyCount === 0 || busy}
						onClick={() => setConfirmClear(true)}
					>
						Clear transfer history
					</button>
				) : (
					<div className="folder-actions">
						<span>Remove all local transfer summaries?</span>
						<button
							className="action"
							type="button"
							disabled={busy}
							onClick={() =>
								void perform(async () => {
									await pairCall("ClearHistory");
									setConfirmClear(false);
									setNotice("Transfer history cleared.");
								})
							}
						>
							Clear history
						</button>
						<button
							className="action"
							type="button"
							disabled={busy}
							onClick={() => setConfirmClear(false)}
						>
							Keep history
						</button>
					</div>
				)}
			</section>
			<section
				className="panel device-panel"
				aria-labelledby="settings-diagnostics"
			>
				<h2 id="settings-diagnostics">Diagnostics</h2>
				<button
					className="action"
					type="button"
					disabled={busy}
					onClick={() =>
						void perform(async () => {
							setReport(await pairCall<string>("DiagnosticSummary"));
						})
					}
				>
					Generate diagnostic summary
				</button>
				{report && (
					<>
						<label className="pair-field">
							Diagnostic summary
							<textarea
								className="action diagnostic-report"
								rows={8}
								value={report}
								readOnly
								onFocus={(event) => event.currentTarget.select()}
							/>
						</label>
						<button
							className="action"
							type="button"
							disabled={busy}
							onClick={() =>
								void perform(async () => {
									const { Clipboard } = await import("@wailsio/runtime");
									await Clipboard.SetText(report);
									setNotice("Diagnostic summary copied.");
								})
							}
						>
							Copy summary
						</button>
					</>
				)}
			</section>
			{notice && <p role="status">{notice}</p>}
			{error && <p role="alert">{error}</p>}
		</>
	);
}
