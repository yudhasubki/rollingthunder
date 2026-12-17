<script lang="ts">
	import type { database } from '$lib/bindings/models';
	import { getColumnTypeLabel } from '$lib/table/cells';
	import {
		formatRowsAsInsertSQL,
		formatRowsAsMarkdown,
		inspectJsonValue
	} from '$lib/table/clipboard';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { Check, Code2, Copy, Database, FileJson2, Rows3, Search, Table2, X } from 'lucide-svelte';
	import { onDestroy } from 'svelte';
	import { fade, fly } from 'svelte/transition';
	import { focusTrap } from '$lib/actions/focusTrap';
	import { UI_RUNTIME } from '$lib/config/application';

	interface Props {
		open: boolean;
		row: Record<string, any> | null;
		columns: database.Structure[];
		rowNumber: number | null;
		title?: string;
		onClose: () => void;
	}

	let { open, row, columns, rowNumber, title = 'Table row', onClose }: Props = $props();

	let search = $state('');
	let copiedField = $state<string | null>(null);
	let compactJsonFields = $state<Record<string, boolean>>({});
	let closeButton = $state<HTMLButtonElement>();
	let copyResetTimer: ReturnType<typeof setTimeout> | null = null;
	let wasOpen = false;

	const fields = $derived.by(() => {
		if (!row) return [];

		const columnMap = new Map(columns.map((column) => [column.name, column]));
		const orderedNames = [
			...columns.map((column) => column.name),
			...Object.keys(row).filter((key) => !columnMap.has(key) && !key.startsWith('_'))
		];
		const normalizedSearch = search.trim().toLowerCase();

		return orderedNames
			.filter((name, index, names) => names.indexOf(name) === index)
			.filter((name) => !normalizedSearch || name.toLowerCase().includes(normalizedSearch))
			.map((name) => {
				const column = columnMap.get(name);
				const jsonInfo = inspectJsonValue(row[name]);
				return {
					name,
					type: column ? getColumnTypeLabel(column) : inferValueType(row[name]),
					value: row[name],
					isJson: jsonInfo.isJson,
					formatted: jsonInfo.formatted,
					compact: jsonInfo.compact
				};
			});
	});

	$effect(() => {
		if (open && !wasOpen) {
			search = '';
			compactJsonFields = {};
			requestAnimationFrame(() => closeButton?.focus());
		}
		wasOpen = open;
	});

	onDestroy(() => {
		if (copyResetTimer) clearTimeout(copyResetTimer);
	});

	function inferValueType(value: any): string {
		if (value === null || value === undefined) return 'null';
		if (Array.isArray(value)) return 'array';
		return typeof value === 'object' ? 'object' : typeof value;
	}

	function toggleJsonMode(fieldName: string) {
		compactJsonFields = {
			...compactJsonFields,
			[fieldName]: !compactJsonFields[fieldName]
		};
	}

	function displayedFieldText(field: (typeof fields)[number]): string {
		if (field.isJson && compactJsonFields[field.name]) {
			return field.compact;
		}
		return field.formatted;
	}

	async function copyText(value: string, key: string) {
		try {
			await navigator.clipboard.writeText(value);
			copiedField = key;
			if (copyResetTimer) clearTimeout(copyResetTimer);
			copyResetTimer = setTimeout(() => {
				copiedField = null;
			}, UI_RUNTIME.copyFeedbackMs);
		} catch {
			copiedField = null;
		}
	}

	function copyRowAsInsert() {
		if (!row) return;
		const names = fields.map((field) => field.name);
		const driver = connectionStore.activeConnection?.driver || 'postgres';
		const sql = formatRowsAsInsertSQL(title, names, [row], driver);
		if (sql) void copyText(sql, '__insert__');
	}

	function copyRowAsMarkdown() {
		if (!row) return;
		const names = fields.map((field) => field.name);
		const markdown = formatRowsAsMarkdown(names, [row]);
		if (markdown) void copyText(markdown, '__markdown__');
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (!open) return;

		if (event.key === 'Escape') {
			event.preventDefault();
			onClose();
			return;
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

{#if open && row}
	<button
		type="button"
		class="bg-overlay/35 fixed inset-0 z-[60] cursor-default"
		aria-label="Close row details"
		onclick={onClose}
		transition:fade={{ duration: 120 }}
	></button>

	<div
		use:focusTrap
		class="border-border bg-background fixed inset-y-0 right-0 z-[70] flex w-[min(460px,calc(100vw-24px))] flex-col border-l shadow-2xl"
		role="dialog"
		aria-modal="true"
		aria-label={`${title} details`}
		transition:fly={{ x: 42, duration: 160 }}
	>
		<header class="bg-[var(--surface-raised)]">
			<div class="flex min-h-14 items-center gap-3 border-b px-4">
				<Rows3 class="text-primary h-4 w-4 shrink-0" />
				<div class="min-w-0 flex-1">
					<p class="text-muted-foreground truncate font-mono text-[11px] font-medium">
						{title}
					</p>
					<h2 class="mt-0.5 text-[14px] font-bold">
						{rowNumber ? `Row ${rowNumber.toLocaleString()}` : 'Row details'}
					</h2>
				</div>
				<button
					bind:this={closeButton}
					type="button"
					class="rt-toolbar-button h-8 w-8"
					onclick={onClose}
					title="Close details"
					aria-label="Close row details"
				>
					<X class="h-4 w-4" />
				</button>
			</div>

			<div class="flex h-11 items-center gap-2 border-b px-4">
				<div class="relative min-w-0 flex-1">
					<Search
						class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
					/>
					<input
						type="search"
						class="rt-input h-8 w-full pr-3 pl-8 text-[12px]"
						placeholder="Find a field"
						bind:value={search}
						aria-label="Find a field"
					/>
				</div>
				<span class="text-muted-foreground shrink-0 text-[11px] font-medium tabular-nums">
					{fields.length}
					{fields.length === 1 ? 'field' : 'fields'}
				</span>
			</div>
		</header>

		<div class="min-h-0 flex-1 overflow-y-auto overscroll-contain">
			{#each fields as field (field.name)}
				<section class="group border-b px-4 py-3 last:border-b-0">
					<div class="flex min-w-0 items-center gap-2">
						<Database class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
						<span class="min-w-0 flex-1 truncate font-mono text-[12px] font-semibold">
							{field.name}
						</span>
						{#if field.isJson}
							<button
								type="button"
								class="border-info-border bg-info-soft text-info-foreground cursor-pointer rounded border px-1.5 py-0.5 font-mono text-[10px] font-semibold"
								onclick={() => toggleJsonMode(field.name)}
								title={compactJsonFields[field.name]
									? 'Switch to pretty JSON'
									: 'Switch to compact JSON'}
							>
								{compactJsonFields[field.name] ? 'JSON · Raw' : 'JSON · Pretty'}
							</button>
						{/if}
						<span
							class="bg-muted text-muted-foreground max-w-32 truncate rounded px-1.5 py-0.5 font-mono text-[11px] font-medium"
							title={field.type}
						>
							{field.type}
						</span>
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 opacity-60 group-hover:opacity-100 focus-visible:opacity-100"
							onclick={() => copyText(displayedFieldText(field), field.name)}
							title={`Copy ${field.name}`}
							aria-label={`Copy ${field.name}`}
						>
							{#if copiedField === field.name}
								<Check class="text-success h-3.5 w-3.5" />
							{:else}
								<Copy class="h-3.5 w-3.5" />
							{/if}
						</button>
					</div>

					{#if field.value === null || field.value === undefined}
						<div
							class="text-muted-foreground mt-2 rounded border border-dashed px-3 py-2 font-mono text-[12px] italic"
						>
							NULL
						</div>
					{:else}
						<pre
							class="rt-code-surface mt-2 max-h-64 overflow-auto rounded border px-3 py-2.5 font-mono text-[12px] leading-relaxed break-words whitespace-pre-wrap">{displayedFieldText(
								field
							)}</pre>
					{/if}
				</section>
			{:else}
				<div
					class="text-muted-foreground flex h-48 flex-col items-center justify-center px-6 text-center"
				>
					<Search class="h-5 w-5 opacity-45" />
					<p class="mt-2 text-[13px] font-semibold">No matching fields</p>
					<p class="mt-1 text-[12px]">Try another field name.</p>
				</div>
			{/each}
		</div>

		<footer
			class="flex min-h-12 flex-wrap items-center justify-between gap-2 border-t bg-[var(--surface-raised)] px-4 py-2"
		>
			<span class="text-muted-foreground text-[11px]">Copy row</span>
			<div class="flex items-center gap-1.5">
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
					onclick={copyRowAsInsert}
				>
					{#if copiedField === '__insert__'}
						<Check class="text-success h-3.5 w-3.5" />
						Copied
					{:else}
						<Code2 class="h-3.5 w-3.5" />
						SQL INSERT
					{/if}
				</button>
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
					onclick={copyRowAsMarkdown}
				>
					{#if copiedField === '__markdown__'}
						<Check class="text-success h-3.5 w-3.5" />
						Copied
					{:else}
						<Table2 class="h-3.5 w-3.5" />
						Markdown
					{/if}
				</button>
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
					onclick={() => copyText(JSON.stringify(row, null, 2), '__row__')}
				>
					{#if copiedField === '__row__'}
						<Check class="text-success h-3.5 w-3.5" />
						Copied
					{:else}
						<FileJson2 class="h-3.5 w-3.5" />
						JSON
					{/if}
				</button>
			</div>
		</footer>
	</div>
{/if}
