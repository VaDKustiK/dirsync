import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import { Devices, useDeviceStatus } from "./devices.tsx";
import { DirectoryPairs, usePairStatus } from "./directory-pairs.tsx";
import { LocalFolders } from "./local-folders.tsx";
import { readTheme, saveTheme, themes } from "./theme.ts";
import { Transfers } from "./transfers.tsx";
import "./style.css";

const sections = {
	Overview: null,
	Devices: null,
	"Directory Pairs": null,
	Transfers: null,
	Settings: null,
};

type Section = keyof typeof sections;

function App() {
	const [section, setSection] = useState<Section>("Overview");
	const [theme, setTheme] = useState(() => readTheme(window.localStorage));
	const deviceStatus = useDeviceStatus(true);
	const pairStatus = usePairStatus();

	function selectTheme(value: typeof theme) {
		saveTheme(window.localStorage, value);
		setTheme(value);
	}

	return (
		<div className="app" data-theme={theme}>
			<aside className="sidebar">
				<div className="brand">
					<span className="brand-mark" aria-hidden="true">
						⇄
					</span>
					DirSync
				</div>
				<nav aria-label="Main navigation">
					{(Object.keys(sections) as Section[]).map((item) => (
						<button
							aria-current={section === item ? "page" : undefined}
							key={item}
							onClick={() => setSection(item)}
							type="button"
						>
							{item}
						</button>
					))}
				</nav>
			</aside>
			<main aria-labelledby="page-heading">
				<h1 id="page-heading">{section}</h1>
				{section !== "Transfers" &&
					pairStatus?.transfer?.phase === "approval" && (
						<button
							className="action primary-action"
							type="button"
							onClick={() => setSection("Transfers")}
						>
							Review sync request
						</button>
					)}
				{section !== "Directory Pairs" && !!pairStatus?.pending.length && (
					<button
						className="action primary-action"
						type="button"
						onClick={() => setSection("Directory Pairs")}
					>
						Review folder requests ({pairStatus.pending.length})
					</button>
				)}
				<div hidden={section !== "Directory Pairs"}>
					<DirectoryPairs
						status={pairStatus}
						device={deviceStatus}
						onTransfer={() => setSection("Transfers")}
					/>
					<LocalFolders />
				</div>
				{section === "Overview" && (
					<section className="panel empty-state">
						<h2>
							{deviceStatus?.phase === "connected"
								? `Connected to ${deviceStatus.peer?.name}`
								: "No device connected"}
						</h2>
						<p>Open Devices to discover, pair, or manage a connection.</p>
					</section>
				)}
				{section === "Devices" && <Devices status={deviceStatus} />}
				{section === "Transfers" && <Transfers status={pairStatus?.transfer} />}
				{section === "Settings" && (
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
										value={value}
									/>
									{label}
								</label>
							))}
						</div>
					</fieldset>
				)}
			</main>
		</div>
	);
}

const root = document.getElementById("root");
if (!root) throw new Error("Missing application root");

createRoot(root).render(
	<StrictMode>
		<App />
	</StrictMode>,
);
