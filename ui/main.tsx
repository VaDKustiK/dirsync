import { StrictMode, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import logo from "../src/icons/icon.png";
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

type Section = keyof typeof sections | "Local comparison";

function App() {
	const [selection, setSection] = useState<Section>("Overview");
	const [theme, setTheme] = useState(() => readTheme(window.localStorage));
	const [confirmSync, setConfirmSync] = useState(() =>
		readConfirmSync(window.localStorage),
	);
	const heading = useRef<HTMLHeadingElement>(null);
	const shell = useRef<HTMLDivElement>(null);
	const { status: deviceStatus, refreshStatus } = useDeviceStatus();
	const pairStatus = usePairStatus();
	const connected = deviceStatus?.phase === "connected";
	const peerName = deviceStatus?.peer?.name || "Other device";
	const connectionLabel = connected
		? "Connected"
		: deviceStatus?.online
			? "Online"
			: "Offline";
	const pairCount = pairStatus?.pairs.length ?? 0;
	const hasPairing =
		connected ||
		!!deviceStatus?.trusted.length ||
		pairCount > 0 ||
		!!pairStatus?.shares.length ||
		!!pairStatus?.pending.length;
	const section =
		selection === "Directory Pairs" && !hasPairing ? "Overview" : selection;
	const transferCount = pairStatus?.history?.length ?? 0;
	const transferPhase = pairStatus?.transfer?.phase;

	useEffect(() => {
		document.documentElement.dataset.theme = theme;
	}, [theme]);

	useEffect(() => {
		const app = shell.current;
		const glow = app?.querySelector<HTMLElement>(".pointer-glow");
		if (!app || !glow) return;
		const light = glow;
		const motion = matchMedia(
			"(hover: hover) and (prefers-reduced-motion: no-preference)",
		);
		let frame = 0;
		let x = 0;
		let y = 0;
		function followPointer(event: PointerEvent) {
			if (!motion.matches || event.pointerType !== "mouse") return;
			x = event.clientX;
			y = event.clientY;
			if (frame) return;
			frame = requestAnimationFrame(() => {
				light.style.transform = `translate3d(${x}px, ${y}px, 0) translate(-50%, -50%)`;
				light.style.opacity = "1";
				frame = 0;
			});
		}
		function hideGlow() {
			cancelAnimationFrame(frame);
			frame = 0;
			light.style.opacity = "0";
		}
		app.addEventListener("pointermove", followPointer, { passive: true });
		app.addEventListener("pointerleave", hideGlow);
		return () => {
			hideGlow();
			app.removeEventListener("pointermove", followPointer);
			app.removeEventListener("pointerleave", hideGlow);
		};
	}, []);

	function selectTheme(value: typeof theme) {
		saveTheme(window.localStorage, value);
		setTheme(value);
	}

	function navigate(next: Section) {
		setSection(next);
		window.scrollTo(0, 0);
		requestAnimationFrame(() =>
			heading.current?.focus({ preventScroll: true }),
		);
	}

	return (
		<div className="app" data-theme={theme} ref={shell}>
			<div className="pointer-glow" aria-hidden="true" />
			<a className="skip-link" href="#page-heading">
				Skip to content
			</a>
			<header className="topbar">
				<div className="brand">
					<img className="brand-mark" src={logo} alt="" />
					DirSync
				</div>
				<nav aria-label="Main navigation">
					{(Object.keys(sections) as (keyof typeof sections)[])
						.filter((item) => item !== "Directory Pairs" || hasPairing)
						.map((item) => (
							<button
								aria-current={
									section === item ||
									(section === "Local comparison" && item === "Overview")
										? "page"
										: undefined
								}
								key={item}
								onClick={() => navigate(item)}
								type="button"
							>
								{item}
							</button>
						))}
				</nav>
				<span className="connection-state" data-online={!!deviceStatus?.online}>
					<span className="connection-dot" aria-hidden="true" />
					{connectionLabel}
				</span>
			</header>
			<main aria-labelledby="page-heading">
				<header className="page-heading">
					<h1 id="page-heading" ref={heading} tabIndex={-1}>
						{section}
					</h1>
				</header>
				<div className="attention-actions">
					{section !== "Devices" && deviceStatus?.phase === "pairing" && (
						<button
							className="action primary-action"
							type="button"
							onClick={() => navigate("Devices")}
						>
							Review pairing request
						</button>
					)}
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
				</div>
				<div className="page-content" hidden={section !== "Directory Pairs"}>
					<DirectoryPairs
						status={pairStatus}
						device={deviceStatus}
						onTransfer={() => navigate("Transfers")}
						confirmSync={confirmSync}
					/>
				</div>
				<div className="page-content" hidden={section !== "Local comparison"}>
					<LocalFolders />
				</div>
				{section === "Overview" && (
					<div className="page-content overview">
						<section
							className="panel network-panel"
							aria-labelledby="network-heading"
						>
							<div className="network-copy">
								<h2 id="network-heading">
									{connected ? `Connected to ${peerName}` : "Connect a device"}
								</h2>
								<p>
									{connected
										? "Choose a directory pair to compare folders and start a sync."
										: "Pair two devices on the same network to copy missing files."}
								</p>
								<button
									className="action primary-action"
									type="button"
									onClick={() =>
										navigate(connected ? "Directory Pairs" : "Devices")
									}
								>
									{connected ? "Open directory pairs" : "Find devices"}
								</button>
							</div>
							<div
								className="network-diagram"
								data-connected={connected}
								aria-hidden="true"
							>
								<div>
									<span className="machine-icon" /> <span>This device</span>
								</div>
								<span className="network-line">
									<i />
								</span>
								<div>
									<span className="machine-icon" />{" "}
									<span>{connected ? peerName : "Other device"}</span>
								</div>
							</div>
						</section>
						<section className="shortcuts" aria-label="Sync workspace">
							<button
								className="shortcut"
								type="button"
								onClick={() =>
									navigate(hasPairing ? "Directory Pairs" : "Local comparison")
								}
							>
								<span
									className="shortcut-icon folder-icon"
									aria-hidden="true"
								/>
								<span>
									<strong>
										{hasPairing ? "Directory pairs" : "Local comparison"}
									</strong>
									<small>
										{hasPairing
											? pairCount
												? `${pairCount} saved ${pairCount === 1 ? "pair" : "pairs"}`
												: "Set up the folders you want to sync"
											: "Compare two folders on this computer"}
									</small>
								</span>
								<span className="shortcut-arrow" aria-hidden="true">
									→
								</span>
							</button>
							<button
								className="shortcut"
								type="button"
								onClick={() => navigate("Transfers")}
							>
								<span
									className="shortcut-icon transfer-icon"
									aria-hidden="true"
								>
									⇄
								</span>
								<span>
									<strong>Transfer activity</strong>
									<small>
										{transferPhase === "running"
											? "Sync in progress"
											: transferCount
												? `${transferCount} recent ${transferCount === 1 ? "transfer" : "transfers"}`
												: "View sync progress and history"}
									</small>
								</span>
								<span className="shortcut-arrow" aria-hidden="true">
									→
								</span>
							</button>
						</section>
						{hasPairing && (
							<button
								className="action local-comparison-link"
								type="button"
								onClick={() => navigate("Local comparison")}
							>
								Compare local folders
							</button>
						)}
					</div>
				)}
				{section === "Devices" && (
					<div className="page-content">
						<Devices status={deviceStatus} refreshStatus={refreshStatus} />
					</div>
				)}
				{section === "Transfers" && (
					<div className="page-content">
						<Transfers
							status={pairStatus?.transfer}
							history={pairStatus?.history}
						/>
					</div>
				)}
				{section === "Settings" && (
					<div className="page-content settings-content">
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
					</div>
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
