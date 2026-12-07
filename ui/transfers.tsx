import { useEffect, useState } from "react";
import { pairCall } from "./directory-pairs.tsx";

export type TransferStatus = {
	id?: string;
	phase?:
		| "approval"
		| "waiting"
		| "running"
		| "finished"
		| "cancelled"
		| "declined"
		| "interrupted";
	from?: string;
	to?: string;
	total: number;
	bytes: number;
	copied: number;
	completed: number;
	failed: number;
	current?: string;
	message?: string;
	automatic?: boolean;
};

const labels = {
	approval: "Approve incoming sync",
	waiting: "Waiting for the other device",
	running: "Sync in progress",
	finished: "Sync finished",
	cancelled: "Sync cancelled",
	declined: "Sync declined",
	interrupted: "Sync interrupted",
};

type Item = { path: string; kind: string; size: number };

export type TransferRecord = {
	id: string;
	ended: string;
	outcome: "finished" | "cancelled" | "declined" | "interrupted";
	automatic: boolean;
	completed: number;
	failed: number;
};

export function Transfers({
	status,
	history,
}: {
	status?: TransferStatus;
	history?: TransferRecord[];
}) {
	return (
		<>
			{status?.id && status.phase ? (
				<Transfer key={status.id} id={status.id} status={status} />
			) : (
				!history?.length && (
					<section className="panel empty-state">
						<h2>No transfers</h2>
						<p>
							Approve incoming sync requests and see progress and recent results
							here.
						</p>
					</section>
				)
			)}
			{!!history?.length && (
				<section
					className="panel device-panel"
					aria-labelledby="transfer-history"
				>
					<h2 id="transfer-history">Recent transfers</h2>
					<ul className="device-list">
						{history.map((item) => (
							<li key={item.id}>
								<div className="device-copy">
									<strong>
										{item.automatic ? "Automatic" : "Manual"} ·{" "}
										{labels[item.outcome]}
									</strong>
									<small>
										{new Date(item.ended).toLocaleString()} · {item.completed}{" "}
										completed · {item.failed} failed
									</small>
								</div>
							</li>
						))}
					</ul>
				</section>
			)}
		</>
	);
}

function Transfer({ id, status }: { id: string; status: TransferStatus }) {
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const [page, setPage] = useState(0);
	const [items, setItems] = useState<Item[]>();
	const phase = status.phase;
	useEffect(() => {
		if (phase !== "approval") return;
		let stale = false;
		setItems(undefined);
		void pairCall<Item[]>("TransferSelection", id, page)
			.then((next) => {
				if (!stale) setItems(next);
			})
			.catch((err) => {
				if (!stale) setError(String(err));
			});
		return () => {
			stale = true;
		};
	}, [id, page, phase]);

	async function act(method: string, approve?: boolean) {
		setBusy(true);
		setError("");
		try {
			if (approve === undefined) await pairCall(method, id);
			else await pairCall(method, id, approve);
		} catch (err) {
			setError(String(err));
		} finally {
			setBusy(false);
		}
	}

	return (
		<section className="panel device-panel">
			<h2>
				{phase === "approval" && status.automatic
					? "Approve Automatic Sync"
					: phase
						? labels[phase]
						: ""}
			</h2>
			<p className="folder-path">
				{status.from} → {status.to}
			</p>
			<p>
				{status.total.toLocaleString()} selected{" "}
				{status.total === 1 ? "entry" : "entries"} ·{" "}
				{status.bytes.toLocaleString()} bytes
			</p>
			{phase === "approval" && (
				<>
					{status.automatic && (
						<p>
							Approval covers this direction and future missing entries in this
							pair while both devices are connected. Revoke access at any time
							in Directory Pairs.
						</p>
					)}
					<ul className="device-list" aria-label="Selected transfer entries">
						{items?.map((item) => (
							<li key={item.path}>
								<span className="folder-path">{item.path}</span>
								<small>
									{item.kind === "folder"
										? "Folder"
										: `${item.size.toLocaleString()} bytes`}
								</small>
							</li>
						))}
					</ul>
					{status.total > 30 && (
						<div className="folder-actions">
							<button
								className="action"
								type="button"
								disabled={page === 0}
								onClick={() => setPage(page - 1)}
							>
								Previous
							</button>
							<span>
								Page {page + 1} of {Math.ceil(status.total / 30)}
							</span>
							<button
								className="action"
								type="button"
								disabled={(page + 1) * 30 >= status.total}
								onClick={() => setPage(page + 1)}
							>
								Next
							</button>
						</div>
					)}
					<div className="folder-actions">
						<button
							className="action primary-action"
							type="button"
							disabled={busy || !items}
							onClick={() => act("RespondTransfer", true)}
						>
							{status.automatic ? "Approve Automatic Sync" : "Approve sync"}
						</button>
						<button
							className="action"
							type="button"
							disabled={busy}
							onClick={() => act("RespondTransfer", false)}
						>
							Decline
						</button>
					</div>
				</>
			)}
			{phase === "running" && (
				<>
					<progress
						aria-label="Sync progress"
						max={Math.max(1, status.bytes || status.total)}
						value={
							status.bytes
								? Math.min(status.bytes, status.copied)
								: status.completed + status.failed
						}
					/>
					<p className="folder-path">
						{status.current || "Preparing entries…"}
					</p>
					<p>
						{status.copied.toLocaleString()} of {status.bytes.toLocaleString()}{" "}
						bytes streamed
					</p>
				</>
			)}
			{(phase === "waiting" || phase === "running") && (
				<button
					className="action"
					type="button"
					disabled={busy}
					onClick={() => act("CancelTransfer")}
				>
					Cancel sync
				</button>
			)}
			{phase && phase !== "waiting" && phase !== "approval" && (
				<p role="status">
					{status.completed} completed · {status.failed} failed
				</p>
			)}
			{status.message && <p className="folder-path">{status.message}</p>}
			{error && <p role="alert">{error}</p>}
		</section>
	);
}
