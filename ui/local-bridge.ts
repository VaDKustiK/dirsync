export async function call<T>(
	method: string,
	...args: (string | number | boolean)[]
): Promise<T> {
	const { Call } = await import("@wailsio/runtime");
	return Call.ByName(`dirsync/src/localfs.Service.${method}`, ...args);
}
