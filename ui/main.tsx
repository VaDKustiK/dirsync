import { StrictMode, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { Devices, useDeviceStatus } from "./devices.tsx";
import { DirectoryPairs, usePairStatus } from "./directory-pairs.tsx";
import { LocalFolders } from "./local-folders.tsx";
import { Settings } from "./settings.tsx";
import {
	readConfirmSync,
	readTheme,
	saveConfirmSync,
	saveTheme,
} from "./theme.ts";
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
	const [confirmSync, setConfirmSync] = useState(() =>
		readConfirmSync(window.localStorage),
	);
	const heading = useRef<HTMLHeadingElement>(null);
	const deviceStatus = useDeviceStatus(true);
	const pairStatus = usePairStatus();

	function selectTheme(value: typeof theme) {
		saveTheme(window.localStorage, value);
		setTheme(value);
	}

	function navigate(next: Section) {
		setSection(next);
		requestAnimationFrame(() => heading.current?.focus());
	}

	return (
		<div className="app" data-theme={theme}>
			<a className="skip-link" href="#page-heading">
				Skip to content
			</a>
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
							onClick={() => navigate(item)}
							type="button"
						>
							{item}
						</button>
					))}
				</nav>
			</aside>
			<main aria-labelledby="page-heading">
				<h1 id="page-heading" ref={heading} tabIndex={-1}>
					{section}
				</h1>
				{section !== "Transfers" &&
					pairStatus?.transfer?.phase === "approval" && (
						<button
							className="action primary-action"
							type="button"
							onClick={() => navigate("Transfers")}
						>
							Review sync request
						</button>
					)}
				{section !== "Directory Pairs" && !!pairStatus?.pending.length && (
					<button
						className="action primary-action"
						type="button"
						onClick={() => navigate("Directory Pairs")}
					>
						Review folder requests ({pairStatus.pending.length})
					</button>
				)}
				<div hidden={section !== "Directory Pairs"}>
					<DirectoryPairs
						status={pairStatus}
						device={deviceStatus}
						onTransfer={() => navigate("Transfers")}
						confirmSync={confirmSync}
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
				{section === "Transfers" && (
					<Transfers
						status={pairStatus?.transfer}
						history={pairStatus?.history}
					/>
				)}
				{section === "Settings" && (
					<Settings
						theme={theme}
						selectTheme={selectTheme}
						confirmSync={confirmSync}
						setConfirmSync={(value) => {
							saveConfirmSync(window.localStorage, value);
							setConfirmSync(value);
						}}
						historyCount={pairStatus?.history?.length ?? 0}
					/>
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
