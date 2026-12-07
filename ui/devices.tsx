import { useCallback, useEffect, useRef, useState } from "react";

type Peer = {
	id: string;
	name: string;
	os: string;
	version: string;
	address: string;
	trusted: boolean;
	pairs: boolean;
};

export type DeviceStatus = {
	online: boolean;
	name: string;
	addresses: string[];
	discovered: Peer[];
	trusted: Peer[];
	phase: "idle" | "connecting" | "pairing" | "waiting" | "connected";
	session: number;
	peer?: Peer;
	code?: string;
	message?: string;
	discovery?: string;
};

const platforms: Record<string, string> = {
	windows: "Windows",
	linux: "Linux",
	darwin: "macOS",
};

function deviceName(peer: Peer) {
	return peer.name.trim() || peer.address;
}

async function deviceCall<T>(
	method: string,
	...args: (string | number | boolean)[]
): Promise<T> {
	const { Call } = await import("@wailsio/runtime");
	return Call.ByName(`dirsync/src/devices.Service.${method}`, ...args);
}

export function useDeviceStatus() {
	const [status, setStatus] = useState<DeviceStatus>();
	const request = useRef(0);

	const refreshStatus = useCallback(async () => {
		const current = ++request.current;
		const next = await deviceCall<DeviceStatus>("Status");
		if (current === request.current) setStatus(next);
	}, []);

	useEffect(() => {
		if (window.location.hostname === "127.0.0.1") return;
		let stopped = false;
		let timer: ReturnType<typeof setTimeout>;
		async function refresh() {
			try {
				await refreshStatus();
			} catch {
				// The browser preview has no desktop bridge.
			}
			if (!stopped) timer = setTimeout(refresh, 700);
		}
		void refresh();
		return () => {
			stopped = true;
			request.current++;
			clearTimeout(timer);
		};
	}, [refreshStatus]);
	return { status, refreshStatus };
}

export function Devices({
	status,
	refreshStatus,
}: {
	status?: DeviceStatus;
	refreshStatus: () => Promise<void>;
}) {
	const [address, setAddress] = useState("");
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");

	async function run(method: string, ...args: (string | number | boolean)[]) {
		setBusy(true);
		setError("");
		try {
			await deviceCall(method, ...args);
			await refreshStatus();
		} catch (err) {
			setError(String(err));
		} finally {
			setBusy(false);
		}
	}

	if (!status) {
		return <p>Device controls are available in the desktop app.</p>;
	}
	const available = status.online && status.phase === "idle" && !busy;
	const peer = status.peer;

	return (
		<div className="devices">
			<section
				className="panel device-panel this-device"
				aria-labelledby="device-self"
			>
				<h2 id="device-self">This device</h2>
				<div className="device-heading">
					<div className="device-identity">
						<strong>{status.name}</strong>
						<p>{status.online ? "Available for connections" : "Offline"}</p>
					</div>
					<button
						className="online-switch"
						role="switch"
						aria-checked={status.online}
						aria-disabled={busy}
						type="button"
						onClick={() => {
							if (!busy) void run(status.online ? "Stop" : "Start");
						}}
					>
						Online
						<span className="switch-track" aria-hidden="true" />
					</button>
				</div>
				<dl className="local-address">
					<dt>Local IP and port</dt>
					<dd className="device-addresses">
						{status.addresses.length > 0
							? status.addresses.map((item) => <code key={item}>{item}</code>)
							: status.online
								? "No address available"
								: "Go online to see your address"}
					</dd>
				</dl>
				{status.message && <p role="status">{status.message}</p>}
				{error && <p role="alert">{error}</p>}
				{status.phase !== "idle" && (
					<div className="device-session" aria-live="polite">
						<h3>
							{status.phase === "connected"
								? `Connected to ${peer ? deviceName(peer) : "other device"}`
								: peer
									? `Pair with ${deviceName(peer)}`
									: "Connecting…"}
						</h3>
						{peer?.address && (
							<p>
								Peer address <code>{peer.address}</code>
							</p>
						)}
						{status.code && (
							<>
								<p>
									Check that both devices show the same code before approving.
								</p>
								<code className="pairing-code">{status.code}</code>
							</>
						)}
						<div className="folder-actions">
							{status.phase === "pairing" ? (
								<>
									<button
										className="action primary-action"
										disabled={busy}
										type="button"
										onClick={() => run("Respond", status.session, true)}
									>
										Approve pairing
									</button>
									<button
										className="action"
										disabled={busy}
										type="button"
										onClick={() => run("Respond", status.session, false)}
									>
										Reject
									</button>
								</>
							) : (
								<button
									className="action"
									disabled={busy}
									type="button"
									onClick={() => run("Disconnect")}
								>
									{status.phase === "connected"
										? "Disconnect"
										: "Cancel connection"}
								</button>
							)}
						</div>
						{status.phase === "waiting" && <p>Waiting for the other device.</p>}
					</div>
				)}
			</section>

			<section
				className="panel device-panel nearby-devices"
				aria-labelledby="device-nearby"
			>
				<h2 id="device-nearby">Nearby devices</h2>
				{status.discovery && <p>{status.discovery}</p>}
				{status.discovered.length === 0 && !status.discovery && (
					<p className="device-empty">
						{status.online
							? "No nearby DirSync devices found."
							: "Go online to look for nearby devices."}
					</p>
				)}
				{status.discovered.length > 0 && (
					<ul className="device-list">
						{status.discovered.map((item) => (
							<li key={item.id}>
								<DeviceDetails peer={item} />
								<button
									className="action"
									type="button"
									disabled={!available}
									onClick={() => run("Connect", item.address, item.id)}
								>
									Connect
								</button>
							</li>
						))}
					</ul>
				)}
				<form
					className="device-manual"
					onSubmit={(event) => {
						event.preventDefault();
						void run("Connect", address, "");
					}}
				>
					<label htmlFor="device-address">Connect by address</label>
					<div className="folder-actions">
						<input
							className="action"
							id="device-address"
							value={address}
							disabled={!available}
							onChange={(event) => setAddress(event.target.value)}
							placeholder="192.168.1.20:47584"
							maxLength={280}
						/>
						<button
							className="action"
							type="submit"
							disabled={!available || !address.trim()}
						>
							Connect manually
						</button>
					</div>
				</form>
			</section>

			{status.trusted.length > 0 && (
				<section
					className="panel device-panel trusted-devices"
					aria-labelledby="device-trusted"
				>
					<h2 id="device-trusted">Trusted devices</h2>
					<ul className="device-list">
						{status.trusted.map((item) => {
							const nearby = status.discovered.find(
								(other) => other.id === item.id,
							);
							return (
								<li key={item.id}>
									<DeviceDetails peer={item} />
									<div className="folder-actions">
										<button
											className="action"
											type="button"
											disabled={!available}
											onClick={() =>
												run("Connect", nearby?.address ?? item.address, item.id)
											}
										>
											Reconnect
										</button>
										<button
											className="action"
											type="button"
											disabled={busy}
											onClick={() => run("Forget", item.id)}
										>
											Forget
										</button>
									</div>
								</li>
							);
						})}
					</ul>
				</section>
			)}
		</div>
	);
}

function DeviceDetails({ peer }: { peer: Peer }) {
	return (
		<div className="device-summary">
			<span className="device-icon machine-icon" aria-hidden="true" />
			<div>
				<strong>{deviceName(peer)}</strong>
				<small>
					{platforms[peer.os] ?? peer.os} · {peer.version}
					{peer.trusted && " · Trusted"}
				</small>
			</div>
		</div>
	);
}
