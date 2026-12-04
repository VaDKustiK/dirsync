import assert from "node:assert/strict";
import { test } from "node:test";
import {
	readConfirmSync,
	readTheme,
	saveConfirmSync,
	saveTheme,
} from "./theme.ts";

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

test("manual confirmation is off by default and persists independently of appearance", () => {
	const storage = memoryStorage();
	assert.equal(readConfirmSync(storage), false);
	saveConfirmSync(storage, true);
	saveTheme(storage, "light");
	assert.equal(readConfirmSync(storage), true);
	saveConfirmSync(storage, false);
	assert.equal(readConfirmSync(storage), false);
	assert.equal(readTheme(storage), "light");
});
