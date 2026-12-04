import { useId, useRef, useState } from "react";
import { call } from "./local-bridge.ts";

const labels = {
	missing: "Missing",
	matching: "Matching",
	unverified: "Unverified",
	conflict: "Conflicts",
	"destination-only": "Destination only",
	skipped: "Skipped",
};

type Status = keyof typeof labels;
type Filter = Status | "all";
const statuses = Object.keys(labels) as Status[];

type Row = {
	id: number;
	path: string;
	kind: "folder" | "file" | "";
	size: number;
	status: Status;
	reason?: string;
	side?: string;
	canSelect: boolean;
	selected: boolean;
	partial: boolean;
};

export type ComparisonPage = {
	revision: number;
	counts: Partial<Record<Status, number>>;
	rows: Row[];
	page: number;
	pages: number;
	selection: { files: number; folders: number; bytes: number };
};

function formatBytes(bytes: number) {
	return `${bytes.toLocaleString()} bytes`;
}

export function ComparisonPreview({
	initial,
	mode,
	invoke = call,
	onSync,
	onAutomatic,
	confirmSync = false,
	direction,
}: {
	initial: ComparisonPage;
	mode: string;
	invoke?: typeof call;
	onSync?: (revision: number) => Promise<void>;
	onAutomatic?: (revision: number) => Promise<void>;
	confirmSync?: boolean;
	direction?: string;
}) {
	const [results, setResults] = useState(initial);
	const [filter, setFilter] = useState<Filter>("all");
	const [query, setQuery] = useState("");
	const [search, setSearch] = useState("");
	const [pending, setPending] = useState(false);
	const [error, setError] = useState("");
	const [confirming, setConfirming] = useState(false);
	const confirmButton = useRef<HTMLButtonElement>(null);
	const syncButton = useRef<HTMLButtonElement>(null);
	const { selection } = results;
	const heading = useId();
	const searchID = useId();

	async function load(
		nextFilter: Filter,
		nextQuery: string,
		page: number,
		selectionChange?: { id: number; selected: boolean },
	) {
		setPending(true);
		setError("");
		try {
			if (selectionChange) {
				await invoke(
					"SelectPreviewItems",
					results.revision,
					selectionChange.id,
					selectionChange.selected,
				);
			}
			const next = await invoke<ComparisonPage>(
				"ComparisonPage",
				results.revision,
				nextFilter,
				nextQuery,
				page,
			);
			setResults(next);
			setFilter(nextFilter);
			setQuery(nextQuery);
		} catch (err) {
			setError(String(err));
		} finally {
			setPending(false);
		}
	}

	function select(id: number, selected: boolean) {
		return load(filter, query, results.page, { id, selected });
	}

	function start(action: (revision: number) => Promise<void>) {
		setPending(true);
		setError("");
		void action(results.revision)
			.catch((err) => setError(String(err)))
			.finally(() => setPending(false));
	}

	return (
		<section
			className="comparison-preview"
			aria-labelledby={heading}
			aria-busy={pending}
		>
			<h3 id={heading}>
				{mode === "verified" ? "Verified comparison" : "Quick comparison"}
			</h3>
			<fieldset className="comparison-filters" aria-label="Filter results">
				<button
					className="action"
					type="button"
					aria-pressed={filter === "all"}
					disabled={pending}
					onClick={() => load("all", query, 0)}
				>
					All
				</button>
				{statuses.map((status) => (
					<button
						className="action"
						key={status}
						type="button"
						aria-pressed={filter === status}
						disabled={pending}
						onClick={() => load(status, query, 0)}
					>
						{labels[status]} ({results.counts[status] ?? 0})
					</button>
				))}
			</fieldset>
			<form
				className="comparison-search"
				onSubmit={(event) => {
					event.preventDefault();
					void load(filter, search, 0);
				}}
			>
				<label htmlFor={searchID}>Search paths</label>
				<div className="folder-actions">
					<input
						className="action"
						id={searchID}
						type="search"
						value={search}
						disabled={pending}
						onChange={(event) => setSearch(event.target.value)}
					/>
					<button className="action" type="submit" disabled={pending}>
						Search
					</button>
				</div>
			</form>
			<div className="folder-actions">
				<button
					className="action"
					type="button"
					disabled={pending || !results.counts.missing}
					onClick={() => select(-1, true)}
				>
					Select all missing
				</button>
				<button
					className="action"
					type="button"
					disabled={pending || !(selection.files || selection.folders)}
					onClick={() => select(-1, false)}
				>
					Clear selection
				</button>
			</div>
			<p aria-live="polite">
				Selected {selection.files} {selection.files === 1 ? "file" : "files"}{" "}
				and {selection.folders} {selection.folders === 1 ? "folder" : "folders"}{" "}
				· {formatBytes(selection.bytes)}
			</p>
			{(onSync || onAutomatic) && (
				<div className="folder-actions">
					<span>{direction}</span>
					{onSync && !confirming && (
						<button
							ref={syncButton}
							className="action primary-action"
							type="button"
							disabled={pending || !(selection.files || selection.folders)}
							onClick={() => {
								if (confirmSync) {
									setConfirming(true);
									requestAnimationFrame(() => confirmButton.current?.focus());
								} else start(onSync);
							}}
						>
							Sync
						</button>
					)}
					{onSync && confirming && (
						<>
							<span>Send the selected entries?</span>
							<button
								ref={confirmButton}
								className="action primary-action"
								type="button"
								disabled={pending || !(selection.files || selection.folders)}
								onClick={() => start(onSync)}
							>
								Confirm Manual Sync
							</button>
							<button
								className="action"
								type="button"
								disabled={pending}
								onClick={() => {
									setConfirming(false);
									requestAnimationFrame(() => syncButton.current?.focus());
								}}
							>
								Keep reviewing
							</button>
						</>
					)}
					{onAutomatic && (
						<button
							className="action"
							type="button"
							disabled={pending}
							onClick={() => start(onAutomatic)}
						>
							Enable Automatic Sync
						</button>
					)}
				</div>
			)}
			{onAutomatic && (
				<p>
					Both devices approve this direction once. Automatic Sync includes all{" "}
					{results.counts.missing ?? 0} missing entries in this preview and
					future missing entries while both apps are connected.
				</p>
			)}
			{error && <p role="alert">{error}</p>}
			{results.pages > 1 && (
				<div className="folder-actions comparison-pages">
					<button
						className="action"
						type="button"
						disabled={pending || results.page === 0}
						onClick={() => load(filter, query, results.page - 1)}
					>
						Previous
					</button>
					<span>
						Page {results.page + 1} of {results.pages}
					</span>
					<button
						className="action"
						type="button"
						disabled={pending || results.page + 1 >= results.pages}
						onClick={() => load(filter, query, results.page + 1)}
					>
						Next
					</button>
				</div>
			)}
			{results.rows.length === 0 ? (
				<p>No entries match this view.</p>
			) : (
				<div className="comparison-table">
					<table aria-label="Comparison results">
						<thead>
							<tr>
								<th scope="col">Select</th>
								<th scope="col">Path</th>
								<th scope="col">Status</th>
							</tr>
						</thead>
						<tbody>
							{results.rows.map((row) => (
								<tr key={row.id}>
									<td>
										{row.canSelect && (
											<input
												type="checkbox"
												checked={row.selected}
												disabled={pending}
												ref={(input) => {
													if (input) input.indeterminate = row.partial;
												}}
												aria-label={
													row.kind === "folder"
														? `Select missing items in ${row.path}`
														: `Select ${row.path}`
												}
												onChange={(event) =>
													select(row.id, event.target.checked)
												}
											/>
										)}
									</td>
									<td>
										{row.path}
										<small>
											{row.kind === "folder"
												? "Folder"
												: row.kind === "file"
													? formatBytes(row.size)
													: row.side}
										</small>
									</td>
									<td>
										{labels[row.status]}
										{row.reason && <small>{row.reason}</small>}
									</td>
								</tr>
							))}
						</tbody>
					</table>
				</div>
			)}
		</section>
	);
}
