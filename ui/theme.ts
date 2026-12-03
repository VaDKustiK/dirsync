type Theme = "dark" | "light" | "system";
type ThemeStorage = Pick<Storage, "getItem" | "setItem">;

const themeKey = "dirsync.theme";

export const themes: { value: Theme; label: string }[] = [
	{ value: "dark", label: "Dark" },
	{ value: "light", label: "Light" },
	{ value: "system", label: "System" },
];

export function readTheme(storage: ThemeStorage): Theme {
	const saved = storage.getItem(themeKey);
	return saved === "light" || saved === "system" ? saved : "dark";
}

export function saveTheme(storage: ThemeStorage, theme: Theme) {
	storage.setItem(themeKey, theme);
}
