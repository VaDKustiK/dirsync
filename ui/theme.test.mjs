import assert from "node:assert/strict";
import { test } from "node:test";
import { readTheme, saveTheme } from "./theme.ts";

function memoryStorage() {
	const values = new Map();
	return {
		getItem: (key) => values.get(key) ?? null,
		setItem: (key, value) => values.set(key, value),
	};
}

test("fresh or invalid appearance settings fall back to dark", () => {
	const storage = memoryStorage();
	assert.equal(readTheme(storage), "dark");
	storage.setItem("dirsync.theme", "invalid");
	assert.equal(readTheme(storage), "dark");
});

test("appearance choice survives loading settings again", () => {
	const storage = memoryStorage();
	for (const theme of ["light", "system", "dark"]) {
		saveTheme(storage, theme);
		assert.equal(readTheme(storage), theme);
	}
});
