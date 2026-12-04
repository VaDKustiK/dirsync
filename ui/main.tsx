import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import { LocalFolders } from "./local-folders.tsx";
import { readTheme, saveTheme, themes } from "./theme.ts";
import "./style.css";

const sections = {
	Overview: [
		"No device connected",
		"Device pairing will be available in a later milestone.",
	],
	Devices: [
		"No paired devices",
		"Devices will appear here once pairing is available.",
	],
	"Directory Pairs": null,
	Transfers: ["No transfers", "Sync activity and results will appear here."],
	Settings: null,
};

type Section = keyof typeof sections;

function App() {
	const [section, setSection] = useState<Section>("Overview");
	const [theme, setTheme] = useState(() => readTheme(window.localStorage));
	const emptyState = sections[section];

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
				<div hidden={section !== "Directory Pairs"}>
					<LocalFolders />
				</div>
				{emptyState && (
					<section className="panel empty-state">
						<h2>{emptyState[0]}</h2>
						<p>{emptyState[1]}</p>
					</section>
				)}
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
