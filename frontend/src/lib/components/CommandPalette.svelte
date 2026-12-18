<script lang="ts">
	import { tick } from 'svelte';
	import {
		Activity,
		AlignLeft,
		ArchiveRestore,
		ArrowLeft,
		ArrowRight,
		Bookmark,
		Command,
		CornerDownLeft,
		Keyboard,
		Network,
		PanelBottom,
		PanelLeft,
		Play,
		Plug,
		RefreshCw,
		RotateCcw,
		Search,
		Settings2,
		Table2,
		TerminalSquare,
		Upload,
		X
	} from 'lucide-svelte';
	import {
		commandDefinitions,
		formatShortcutForDisplay,
		shortcutFromKeyboardEvent,
		type CommandDefinition,
		type CommandID
	} from '$lib/commands/shortcuts';
	import { shortcutStore } from '$lib/stores/shortcuts.svelte';
	import { focusTrap } from '$lib/actions/focusTrap';

	interface TableEntry {
		schema: string;
		name: string;
	}

	interface Props {
		open: boolean;
		hasConnection: boolean;
		activeTabKind?: string;
		tables?: TableEntry[];
		onClose: () => void;
		onExecute: (command: CommandID) => void;
		onSelectTable?: (schema: string, table: string) => void;
	}

	type PaletteItem =
		| { kind: 'command'; key: string; command: CommandDefinition }
		| { kind: 'table'; key: string; schema: string; name: string };

	let {
		open,
		hasConnection,
		activeTabKind,
		tables = [],
		onClose,
		onExecute,
		onSelectTable
	}: Props = $props();
	let searchInput = $state<HTMLInputElement | null>(null);
	let query = $state('');
	let selectedIndex = $state(0);
	let shortcutsOpen = $state(false);
	let captureCommand = $state<CommandID | null>(null);
	let shortcutMessage = $state('');
	let wasOpen = false;

	const availableCommands = $derived.by(() => {
		if (!open) return [];
		return commandDefinitions.filter((command) => {
			if (
				!hasConnection &&
				command.id !== 'manageConnections' &&
				command.id !== 'commandPalette' &&
				command.id !== 'checkUpdates'
			) {
				return false;
			}
			if (command.queryOnly && activeTabKind !== 'query') return false;
			const needle = query.trim().toLowerCase();
			return (
				!needle ||
				`${command.label} ${command.description} ${command.group}`.toLowerCase().includes(needle)
			);
		});
	});

	const matchingTables = $derived.by(() => {
		if (!open || !hasConnection || !onSelectTable || tables.length === 0) return [];
		const needle = query.trim().toLowerCase();
		const filtered = needle
			? tables.filter((entry) =>
					`${entry.schema}.${entry.name} ${entry.name}`.toLowerCase().includes(needle)
				)
			: tables.slice(0, 8);
		return filtered.slice(0, 12);
	});

	function autoFocusInput(node: HTMLInputElement) {
		requestAnimationFrame(() => node.focus());
	}

	const paletteItems = $derived<PaletteItem[]>([
		...availableCommands.map(
			(command): PaletteItem => ({
				kind: 'command',
				key: `cmd:${command.id}`,
				command
			})
		),
		...matchingTables.map(
			(entry): PaletteItem => ({
				kind: 'table',
				key: `table:${entry.schema}.${entry.name}`,
				schema: entry.schema,
				name: entry.name
			})
		)
	]);

	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			query = '';
			selectedIndex = 0;
			shortcutsOpen = false;
			captureCommand = null;
			shortcutMessage = '';
			void tick().then(() => searchInput?.focus());
		} else if (!open) {
			wasOpen = false;
		}
	});

	function executeItem(item: PaletteItem): void {
		if (item.kind === 'command') {
			onExecute(item.command.id);
		} else {
			onSelectTable?.(item.schema, item.name);
		}
		onClose();
	}

	function handleDialogKeydown(event: KeyboardEvent): void {
		if (!open) return;
		if (captureCommand) return;
		if (event.key === 'Escape') {
			event.preventDefault();
			if (shortcutsOpen) shortcutsOpen = false;
			else onClose();
			return;
		}
		if (shortcutsOpen) return;
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			selectedIndex = Math.min(selectedIndex + 1, Math.max(paletteItems.length - 1, 0));
		} else if (event.key === 'ArrowUp') {
			event.preventDefault();
			selectedIndex = Math.max(selectedIndex - 1, 0);
		} else if (event.key === 'Enter' && paletteItems[selectedIndex]) {
			event.preventDefault();
			executeItem(paletteItems[selectedIndex]);
		}
	}

	function captureShortcut(event: KeyboardEvent, command: CommandID): void {
		event.preventDefault();
		event.stopPropagation();
		if (event.key === 'Escape') {
			captureCommand = null;
			shortcutMessage = '';
			return;
		}
		const shortcut = shortcutFromKeyboardEvent(event);
		if (!shortcut || ['Control', 'Meta', 'Alt', 'Shift'].includes(event.key)) return;
		const collision = commandDefinitions.find(
			(candidate) => candidate.id !== command && shortcutStore.get(candidate.id) === shortcut
		);
		if (collision) {
			shortcutMessage = `${formatShortcutForDisplay(shortcut)} is already assigned to ${collision.label}.`;
			return;
		}
		shortcutStore.set(command, shortcut);
		captureCommand = null;
		shortcutMessage = `${formatShortcutForDisplay(shortcut)} saved.`;
	}

	function openShortcutSettings(): void {
		shortcutsOpen = true;
		captureCommand = null;
		shortcutMessage = '';
	}

	function resetShortcuts(): void {
		shortcutStore.reset();
		captureCommand = null;
		shortcutMessage = 'Default shortcuts restored.';
	}

	function commandIcon(id: CommandID) {
		switch (id) {
			case 'newQuery':
				return TerminalSquare;
			case 'runQuery':
				return Play;
			case 'formatQuery':
				return AlignLeft;
			case 'explainQuery':
				return Activity;
			case 'saveQuery':
				return Bookmark;
			case 'importData':
				return Upload;
			case 'databaseTools':
				return ArchiveRestore;
			case 'schemaDiagram':
				return Network;
			case 'checkUpdates':
				return RefreshCw;
			case 'nextTab':
				return ArrowRight;
			case 'previousTab':
				return ArrowLeft;
			case 'toggleConsole':
				return PanelBottom;
			case 'toggleSidebar':
				return PanelLeft;
			case 'manageConnections':
				return Plug;
			default:
				return Command;
		}
	}
</script>

<svelte:window onkeydown={handleDialogKeydown} />

{#if open}
	<div class="fixed inset-0 z-[140] flex items-start justify-center p-4 pt-[12vh]">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={onClose}
			aria-label="Close command palette"
		></button>
		<div
			use:focusTrap
			class="rt-popover relative flex max-h-[72vh] w-full max-w-[620px] flex-col overflow-hidden rounded-xl"
			role="dialog"
			aria-modal="true"
			aria-labelledby="command-palette-title"
		>
			<div class="flex h-13 shrink-0 items-center gap-3 border-b px-4">
				{#if shortcutsOpen}
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={() => (shortcutsOpen = false)}
						aria-label="Back to commands"
					>
						<ArrowLeft class="h-3.5 w-3.5" />
					</button>
					<div class="min-w-0 flex-1">
						<h2 id="command-palette-title" class="text-[13px] font-bold">Keyboard shortcuts</h2>
						<p class="text-muted-foreground text-[11px]">
							Select a binding, then press the new key combination.
						</p>
					</div>
					<button
						type="button"
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
						onclick={resetShortcuts}
					>
						<RotateCcw class="h-3.5 w-3.5" />
						Reset
					</button>
				{:else}
					<Search class="text-primary h-4 w-4 shrink-0" />
					<label class="min-w-0 flex-1">
						<span id="command-palette-title" class="sr-only">Command palette</span>
						<input
							bind:this={searchInput}
							use:autoFocusInput
							type="search"
							class="h-12 w-full border-0 bg-transparent text-[13px] outline-none"
							placeholder={hasConnection
								? 'Search commands or jump to a table…'
								: 'Search commands…'}
							bind:value={query}
							oninput={() => (selectedIndex = 0)}
							autocomplete="off"
						/>
					</label>
					<button
						type="button"
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
						onclick={openShortcutSettings}
					>
						<Settings2 class="h-3.5 w-3.5" />
						Shortcuts
					</button>
				{/if}
				<button
					type="button"
					class="rt-toolbar-button h-7 w-7 cursor-pointer"
					onclick={onClose}
					aria-label="Close command palette"
				>
					<X class="h-4 w-4" />
				</button>
			</div>

			{#if shortcutsOpen}
				<div class="min-h-0 flex-1 overflow-y-auto p-2">
					{#each commandDefinitions as command (command.id)}
						<div
							class="grid min-h-12 grid-cols-[minmax(0,1fr)_180px] items-center gap-3 rounded-md px-3 hover:bg-[var(--surface-hover)]"
						>
							<div class="min-w-0">
								<div class="truncate text-[12px] font-semibold">{command.label}</div>
								<div class="text-muted-foreground truncate text-[11px]">{command.description}</div>
							</div>
							<button
								type="button"
								class="rt-input flex h-8 cursor-pointer items-center justify-center font-mono text-[11px] {captureCommand ===
								command.id
									? 'border-primary text-primary ring-primary/20 ring-2'
									: ''}"
								onclick={() => {
									captureCommand = command.id;
									shortcutMessage = 'Press a key combination, or Escape to cancel.';
								}}
								onkeydown={(event) => captureShortcut(event, command.id)}
							>
								{captureCommand === command.id
									? 'Press shortcut…'
									: formatShortcutForDisplay(shortcutStore.get(command.id))}
							</button>
						</div>
					{/each}
				</div>
				<footer
					class="text-muted-foreground flex h-10 shrink-0 items-center border-t px-4 text-[11px]"
				>
					<Keyboard class="mr-1.5 h-3.5 w-3.5" />
					{shortcutMessage || 'Custom bindings are stored locally on this device.'}
				</footer>
			{:else}
				<div class="min-h-0 flex-1 overflow-y-auto p-2" role="listbox" aria-label="Commands">
					{#if paletteItems.length === 0}
						<div class="text-muted-foreground flex flex-col items-center py-12 text-[12px]">
							<Search class="mb-2 h-5 w-5 opacity-50" />
							No matching command or table
						</div>
					{:else}
						{#each paletteItems as item, index (item.key)}
							{#if item.kind === 'table' && index === availableCommands.length}
								<div
									class="text-muted-foreground mt-1 border-t px-3 pt-2.5 pb-1 text-[11px] font-semibold"
								>
									Tables
								</div>
							{/if}
							{#if item.kind === 'command'}
								{@const Icon = commandIcon(item.command.id)}
								<button
									type="button"
									class="flex min-h-11 w-full cursor-pointer items-center gap-3 rounded-md px-3 text-left {selectedIndex ===
									index
										? 'bg-[var(--surface-hover)]'
										: ''}"
									role="option"
									aria-selected={selectedIndex === index}
									onmouseenter={() => (selectedIndex = index)}
									onclick={() => executeItem(item)}
								>
									<Icon class="text-muted-foreground h-4 w-4 shrink-0" />
									<span class="min-w-0 flex-1">
										<span class="block truncate text-[12px] font-semibold"
											>{item.command.label}</span
										>
										<span class="text-muted-foreground block truncate text-[11px]">
											{item.command.description}
										</span>
									</span>
									<kbd
										class="border-border bg-muted text-muted-foreground rounded border px-2 py-0.5 font-mono text-[11px]"
									>
										{formatShortcutForDisplay(shortcutStore.get(item.command.id))}
									</kbd>
								</button>
							{:else}
								<button
									type="button"
									class="flex min-h-10 w-full cursor-pointer items-center gap-3 rounded-md px-3 text-left {selectedIndex ===
									index
										? 'bg-[var(--surface-hover)]'
										: ''}"
									role="option"
									aria-selected={selectedIndex === index}
									onmouseenter={() => (selectedIndex = index)}
									onclick={() => executeItem(item)}
								>
									<Table2 class="text-primary h-4 w-4 shrink-0" />
									<span class="min-w-0 flex-1">
										<span class="block truncate font-mono text-[12px] font-semibold"
											>{item.name}</span
										>
										<span class="text-muted-foreground block truncate font-mono text-[11px]">
											{item.schema}.{item.name}
										</span>
									</span>
									<span
										class="border-border bg-muted text-muted-foreground rounded border px-2 py-0.5 text-[10px] font-medium"
									>
										Table
									</span>
								</button>
							{/if}
						{/each}
					{/if}
				</div>
				<footer
					class="text-muted-foreground flex h-9 shrink-0 items-center justify-between border-t px-4 text-[11px]"
				>
					<span class="tabular-nums">
						{availableCommands.length} commands{#if matchingTables.length > 0}
							· {matchingTables.length} tables
						{/if}
					</span>
					<span class="flex items-center gap-1">
						<CornerDownLeft class="h-3.5 w-3.5" />
						run
					</span>
				</footer>
			{/if}
		</div>
	</div>
{/if}
