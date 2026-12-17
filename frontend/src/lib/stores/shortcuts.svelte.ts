import {
	defaultShortcuts,
	parseShortcuts,
	SHORTCUT_STORAGE_KEY,
	type CommandID,
	type ShortcutMap
} from '$lib/commands/shortcuts';

function loadInitialShortcuts(): ShortcutMap {
	if (typeof window === 'undefined') return { ...defaultShortcuts };
	try {
		return parseShortcuts(localStorage.getItem(SHORTCUT_STORAGE_KEY));
	} catch {
		return { ...defaultShortcuts };
	}
}

let shortcuts = $state<ShortcutMap>(loadInitialShortcuts());

function persist(): void {
	if (typeof window === 'undefined') return;
	localStorage.setItem(SHORTCUT_STORAGE_KEY, JSON.stringify(shortcuts));
}

export const shortcutStore = {
	get bindings(): ShortcutMap {
		return shortcuts;
	},
	get(command: CommandID): string {
		return shortcuts[command];
	},
	set(command: CommandID, shortcut: string) {
		shortcuts = { ...shortcuts, [command]: shortcut };
		persist();
	},
	reset() {
		shortcuts = { ...defaultShortcuts };
		persist();
	}
};
