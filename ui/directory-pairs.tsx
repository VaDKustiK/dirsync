import { useEffect, useState } from "react";
import {
	type ComparisonPage,
	ComparisonPreview,
} from "./comparison-preview.tsx";
import type { DeviceStatus } from "./devices.tsx";
import type { TransferRecord, TransferStatus } from "./transfers.tsx";

type Pair = {
	id: string;
	name: string;
	peerId: string;
	peerName: string;
	local: string;
	remote: string;
	localSource: boolean;
	automatic: { state: keyof typeof automaticLabels; last?: string };
};

type Share = {
	id: string;
	peerId: string;
	peerName: string;
	name: string;
	folder: string;
	automatic?: "source" | "destination";
};

const automaticLabels = {
	manual: "Manual Sync",
	"approval-pending": "Automatic Sync · Awaiting approval",
	"approval-needed": "Automatic Sync · New approval required",
	paused: "Automatic Sync · Paused",
	waiting: "Automatic Sync · Waiting for the other device",
	checking: "Automatic Sync · Checking folders",
	syncing: "Automatic Sync · Copying",
	active: "Automatic Sync · Active",
};

type PairStatus = {
	pairs: Pair[];
	shares: Share[];
	pending: Share[];
	transfer: TransferStatus;
	history?: TransferRecord[];
};

export async function pairCall<T>(
	method: string,
	...args: (string | number | boolean)[]
): Promise<T> {
	const { Call } = await import("@wailsio/runtime");
	return Call.ByName(`dirsync/src/pairs.Service.${method}`, ...args);
}

export function usePairStatus() {
	const [status, setStatus] = useState<PairStatus>();
	useEffect(() => {
		if (window.location.hostname === "127.0.0.1") return;
		let stopped = false;
		let timer: ReturnType<typeof setTimeout>;
		async function poll() {
			try {
				const next = await pairCall<PairStatus>("Status");
				if (!stopped) setStatus(next);
			} catch {
				// The standalone frontend has no desktop bridge.
			}
			if (!stopped) timer = setTimeout(poll, 750);
		}
		void poll();
		return () => {
			stopped = true;
			clearTimeout(timer);
		};
	}, []);
	return status;
}

const approvalMessage: Record<string, string> = {
	approved: "The other device approved its folder.",
	pending: "Waiting for the other device to approve a folder.",
	declined: "The other device declined the folder request.",
	unapproved: "The other device has no approved folder for this pair.",
};

type Run = (action: () => Promise<void>) => Promise<void>;

export function DirectoryPairs({
	status,
	device,
	onTransfer,
	confirmSync,
}: {
	status?: PairStatus;
	device?: DeviceStatus;
	onTransfer: () => void;
	confirmSync: boolean;
}) {
	const [selected, setSelected] = useState("");
	const [name, setName] = useState("");
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const pair = status?.pairs.find((item) => item.id === selected);
	const active = device?.phase === "connected" ? device.peer : undefined;
	const pending = status?.pending ?? [];
	const shares = status?.shares ?? [];

	const run: Run = async (action) => {
		setBusy(true);
		setError("");
		try {
			await action();
		} catch (err) {
			setError(String(err));
		} finally {
			setBusy(false);
		}
	};

	return (
		<>
			{pending.length > 0 && (
				<section className="panel device-panel" aria-labelledby="pair-requests">
					<h2 id="pair-requests">Folder requests</h2>
					<ul className="device-list">
						{pending.map((request) => (
							<li key={request.peerId + request.id}>
								<div className="device-copy">
									<strong>{request.name}</strong>
									<small>
										{request.peerName} requests file names, metadata and
										checksums from a folder you choose.
									</small>
								</div>
								<div className="folder-actions">
									<button
										className="action primary-action"
										type="button"
										disabled={busy}
										onClick={() =>
											run(() =>
												pairCall("ApproveFolder", request.peerId, request.id),
											)
										}
									>
										Choose and approve folder
									</button>
									<button
										className="action"
										type="button"
										disabled={busy}
										onClick={() =>
											run(() =>
												pairCall("DeclineFolder", request.peerId, request.id),
											)
										}
									>
										Decline
									</button>
								</div>
							</li>
						))}
					</ul>
				</section>
			)}
			<section className="panel device-panel" aria-labelledby="saved-pairs">
				<h2 id="saved-pairs">Saved pairs</h2>
				<form
					className="folder-actions pair-form"
					onSubmit={(event) => {
						event.preventDefault();
						void run(async () => {
							const id = await pairCall<string>("CreatePair", name);
							if (id) {
								setSelected(id);
								setName("");
							}
						});
					}}
				>
					<label>
						New pair name
						<input
							id="pair-name"
							value={name}
							maxLength={120}
							onChange={(event) => setName(event.target.value)}
						/>
					</label>
					<button
						className="action primary-action"
						type="submit"
						disabled={busy || !active?.pairs || !name.trim()}
					>
						Choose local folder and create pair
					</button>
				</form>
				{!active?.pairs && (
					<p>
						Connect to a device that supports directory pairs to create a pair.
					</p>
				)}
				{(status?.pairs.length ?? 0) > 0 && (
					<label className="pair-field">
						Open a saved pair
						<select
							className="action"
							value={selected}
							disabled={busy}
							onChange={(event) => setSelected(event.target.value)}
						>
							<option value="">Select a pair</option>
							{status?.pairs.map((item) => (
								<option key={item.id} value={item.id}>
									{item.name} ({item.peerName})
								</option>
							))}
						</select>
					</label>
				)}
				{error && <p role="alert">{error}</p>}
				{pair && (
					<PairDetails
						key={pair.id}
						pair={pair}
						busy={busy}
						run={run}
						session={active?.id === pair.peerId ? device?.session : undefined}
						onRemove={() => setSelected("")}
						onTransfer={onTransfer}
						confirmSync={confirmSync}
					/>
				)}
			</section>
			{shares.length > 0 && (
				<section
					className="panel device-panel"
					aria-labelledby="shared-folders"
				>
					<h2 id="shared-folders">Folders you approved</h2>
					<ul className="device-list">
						{shares.map((share) => (
							<li key={share.peerId + share.id}>
								<div className="device-copy">
									<strong>
										{share.name} ({share.peerName})
									</strong>
									<small>{share.folder}</small>
									{share.automatic && (
										<small>Automatic Sync {share.automatic}</small>
									)}
								</div>
								<div className="folder-actions">
									{share.automatic && (
										<button
											className="action"
											type="button"
											disabled={busy}
											onClick={() =>
												run(() =>
													pairCall(
														"RevokeSharedAutomatic",
														share.peerId,
														share.id,
													),
												)
											}
										>
											Revoke Automatic Sync
										</button>
									)}
									<button
										className="action"
										type="button"
										disabled={busy}
										onClick={() =>
											run(() =>
												pairCall("RevokeFolder", share.peerId, share.id),
											)
										}
									>
										Revoke approval
									</button>
								</div>
							</li>
						))}
					</ul>
				</section>
			)}
		</>
	);
}

function PairDetails({
	pair,
	session,
	busy,
	run,
	onRemove,
	onTransfer,
	confirmSync,
}: {
	pair: Pair;
	session?: number;
	busy: boolean;
	run: Run;
	onRemove: () => void;
	onTransfer: () => void;
	confirmSync: boolean;
}) {
	const [name, setName] = useState(pair.name);
	const [mode, setMode] = useState("quick");
	const [notice, setNotice] = useState("");
	const [scanning, setScanning] = useState(false);
	const [results, setResults] = useState<{
		page: ComparisonPage;
		mode: string;
		session?: number;
	}>();
	const automaticState = pair.automatic.state;
	const manualActions =
		automaticState === "manual" || automaticState === "approval-needed";

	async function startTransfer(method: string, revision: number) {
		await pairCall(method, pair.id, revision);
		setResults(undefined);
		onTransfer();
	}

	function action(callback: () => Promise<void>) {
		setNotice("");
		setResults(undefined);
		return run(callback);
	}

	function ask(op: string) {
		return action(async () => {
			const state = await pairCall<string>("RequestFolder", pair.id, op);
			setNotice(approvalMessage[state] ?? "");
		});
	}

	function compare() {
		setScanning(true);
		void action(async () => {
			try {
				const page = await pairCall<ComparisonPage>(
					"CompareFolders",
					pair.id,
					mode,
				);
				setResults({ page, mode, session });
			} finally {
				setScanning(false);
			}
		});
	}

	return (
		<div className="pair-details">
			<div className="folder-actions">
				<strong>{automaticLabels[automaticState]}</strong>
				{!manualActions && automaticState !== "approval-pending" && (
					<button
						className="action"
						type="button"
						disabled={busy}
						onClick={() =>
							run(() =>
								pairCall(
									"SetAutomatic",
									pair.id,
									automaticState === "paused" ? "resume" : "pause",
								),
							)
						}
					>
						{automaticState === "paused"
							? "Resume Automatic Sync"
							: "Pause Automatic Sync"}
					</button>
				)}
				{automaticState !== "manual" &&
					automaticState !== "approval-pending" && (
						<button
							className="action"
							type="button"
							disabled={busy}
							onClick={() =>
								run(() => pairCall("SetAutomatic", pair.id, "disable"))
							}
						>
							Switch to Manual Sync
						</button>
					)}
			</div>
			{pair.automatic.last && <p role="status">{pair.automatic.last}</p>}
			<form
				className="folder-actions pair-form"
				onSubmit={(event) => {
					event.preventDefault();
					void run(() => pairCall("RenamePair", pair.id, name));
				}}
			>
				<label>
					Pair name
					<input
						value={name}
						maxLength={120}
						onChange={(event) => setName(event.target.value)}
					/>
				</label>
				<button
					className="action"
					type="submit"
					disabled={busy || !name.trim() || name.trim() === pair.name}
				>
					Rename
				</button>
			</form>
			<div className="folder-grid">
				<div className="folder-card">
					<h3>{pair.localSource ? "Source" : "Destination"} · This device</h3>
					<p className="folder-path">{pair.local}</p>
					<button
						className="action"
						type="button"
						disabled={busy}
						onClick={() => action(() => pairCall("ChangeLocalFolder", pair.id))}
					>
						Change local folder
					</button>
				</div>
				<div className="folder-card">
					<h3>
						{pair.localSource ? "Destination" : "Source"} · {pair.peerName}
					</h3>
					<p className="folder-path">{pair.remote || "No approved folder"}</p>
					<div className="folder-actions">
						<button
							className="action"
							type="button"
							disabled={busy || !session}
							onClick={() => ask(pair.remote ? "replace" : "request")}
						>
							{pair.remote
								? "Request different folder"
								: "Request remote folder"}
						</button>
						<button
							className="action"
							type="button"
							disabled={busy || !session}
							onClick={() => ask("status")}
						>
							Check approval
						</button>
					</div>
				</div>
			</div>
			<div className="folder-actions comparison-controls">
				<button
					className="action"
					type="button"
					disabled={busy}
					onClick={() => action(() => pairCall("ReversePair", pair.id))}
				>
					Reverse direction
				</button>
				<label className="comparison-mode">
					Comparison mode
					<select
						className="action"
						value={mode}
						disabled={busy}
						onChange={(event) => setMode(event.target.value)}
					>
						<option value="quick">Quick</option>
						<option value="verified">Verified (SHA-256)</option>
					</select>
				</label>
				<button
					className="action primary-action"
					type="button"
					disabled={busy || !session || !pair.remote}
					onClick={compare}
				>
					Compare paired folders
				</button>
				{scanning && (
					<button
						className="action"
						type="button"
						onClick={() => {
							void pairCall("CancelScan").catch((err) =>
								setNotice(String(err)),
							);
						}}
					>
						Cancel scan
					</button>
				)}
			</div>
			<p role="status">{scanning ? "Comparing folders…" : notice}</p>
			{results && session && results.session === session && (
				<ComparisonPreview
					key={results.page.revision}
					initial={results.page}
					mode={results.mode}
					invoke={pairCall}
					confirmSync={confirmSync}
					direction={
						pair.localSource
							? `This device → ${pair.peerName} · ${pair.remote}`
							: `${pair.peerName} → ${pair.local}`
					}
					onSync={
						manualActions
							? (revision) => startTransfer("StartTransfer", revision)
							: undefined
					}
					onAutomatic={
						manualActions
							? (revision) => startTransfer("EnableAutomatic", revision)
							: undefined
					}
				/>
			)}
			<button
				className="action pair-remove"
				type="button"
				disabled={busy}
				onClick={() =>
					action(async () => {
						await pairCall("RemovePair", pair.id);
						onRemove();
					})
				}
			>
				Remove saved pair
			</button>
		</div>
	);
}
