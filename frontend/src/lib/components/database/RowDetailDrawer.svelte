<script lang="ts">
	import type { database } from '$lib/bindings/models';
	import { getColumnTypeLabel } from '$lib/table/cells';
	import { getForeignRelation, type ForeignRelation } from '$lib/table/relations';
	import {
		formatRowsAsInsertSQL,
		formatRowsAsMarkdown,
		inspectJsonValue
	} from '$lib/table/clipboard';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import {
		Check,
		ChevronLeft,
		ChevronRight,
		Code2,
		Copy,
		FileJson2,
		KeyRound,
		Link2,
		Rows3,
		Search,
		Table2,
		X
	} from 'lucide-svelte';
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
		defaultSchema?: string;
		canPrev?: boolean;
		canNext?: boolean;
		onPrev?: () => void;
		onNext?: () => void;
		onOpenReference?: (column: database.Structure, value: any) => void;
		onClose: () => void;
	}

	let {
		open,
		row,
		columns,
		rowNumber,
		title = 'Table row',
		defaultSchema = '',
		canPrev = false,
		canNext = false,
		onPrev,
		onNext,
		onOpenReference,
		onClose
	}: Props = $props();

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
				const relation = column ? getForeignRelation(column, defaultSchema) : null;
				return {
					name,
					column,
					relation,
					isPrimary: Boolean(column?.is_primary),
					type: column ? getColumnTypeLabel(column) : inferValueType(row[name]),
					value: row[name],
					isJson: jsonInfo.isJson,
					formatted: jsonInfo.formatted,
					compact: jsonInfo.compact
				};
			});
	});

	const foreignReferences = $derived.by(() => {
		if (!row) return [] as { column: database.Structure; relation: ForeignRelation; value: any }[];
		const refs: { column: database.Structure; relation: ForeignRelation; value: any }[] = [];
		for (const column of columns) {
			const relation = getForeignRelation(column, defaultSchema);
			if (relation) {
				refs.push({ column, relation, value: row[column.name] });
			}
		}
		return refs;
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
		if (event.altKey && event.key === 'ArrowUp' && canPrev && onPrev) {
			event.preventDefault();
			onPrev();
			return;
		}
		if (event.altKey && event.key === 'ArrowDown' && canNext && onNext) {
			event.preventDefault();
			onNext();
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

{#if open && row}
	<button
		type="button"
		class="bg-overlay/25 fixed inset-0 z-[60] cursor-default"
		aria-label="Close row details"
		onclick={onClose}
		transition:fade={{ duration: 120 }}
	></button>

	<div
		use:focusTrap
		class="border-border bg-background fixed inset-y-0 right-0 z-[70] flex w-[min(440px,calc(100vw-24px))] flex-col border-l shadow-2xl"
		role="dialog"
		aria-modal="true"
		aria-label={`${title} details`}
		transition:fly={{ x: 42, duration: 160 }}
	>
		<header class="bg-[var(--surface-raised)]">
			<div class="flex h-12 items-center gap-2.5 border-b px-4">
				<Rows3 class="text-primary h-4 w-4 shrink-0" />
				<div class="flex min-w-0 flex-1 items-baseline gap-2">
					<h2 class="text-[13px] font-bold">
						{rowNumber ? `Row ${rowNumber.toLocaleString()}` : 'Row inspector'}
					</h2>
					<span class="text-muted-foreground truncate font-mono text-[11px]">
						{title}
					</span>
				</div>
				{#if onPrev || onNext}
					<div class="flex shrink-0 items-center gap-0.5">
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
							disabled={!canPrev}
							onclick={() => onPrev?.()}
							title="Previous row (Alt+Up)"
							aria-label="Previous row"
						>
							<ChevronLeft class="h-3.5 w-3.5" />
						</button>
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
							disabled={!canNext}
							onclick={() => onNext?.()}
							title="Next row (Alt+Down)"
							aria-label="Next row"
						>
							<ChevronRight class="h-3.5 w-3.5" />
						</button>
					</div>
				{/if}
				<button
					bind:this={closeButton}
					type="button"
					class="rt-toolbar-button h-7 w-7 cursor-pointer"
					onclick={onClose}
					title="Close inspector (Esc)"
					aria-label="Close row details"
				>
					<X class="h-4 w-4" />
				</button>
			</div>

			<div class="flex h-10 items-center gap-2 border-b px-4">
				<div class="relative min-w-0 flex-1">
					<Search
						class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
					/>
					<input
						type="search"
						class="rt-input h-7 w-full pr-10 pl-8 text-[12px]"
						placeholder="Filter fields…"
						bind:value={search}
						aria-label="Find a field"
					/>
					<span
						class="text-muted-foreground pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 font-mono text-[11px] tabular-nums"
					>
						{fields.length}
					</span>
				</div>
			</div>
		</header>

		<div class="min-h-0 flex-1 overflow-y-auto overscroll-contain">
			<div class="divide-y">
				{#each fields as field (field.name)}
					<section class="group px-4 py-2.5">
						<div class="flex min-w-0 items-center gap-1.5">
							{#if field.isPrimary}
								<KeyRound class="text-primary h-3 w-3 shrink-0" aria-hidden="true" />
							{:else if field.relation}
								<Link2 class="text-info-foreground h-3 w-3 shrink-0" aria-hidden="true" />
							{/if}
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
									{compactJsonFields[field.name] ? 'Raw' : 'Pretty'}
								</button>
							{/if}
							<span
								class="text-muted-foreground max-w-44 truncate font-mono text-[11px]"
								title={field.relation
									? `${field.type} -> ${field.relation.schema}.${field.relation.table}.${field.relation.column}`
									: field.type}
							>
								{field.type}{field.relation ? ` -> ${field.relation.table}` : ''}
							</span>
							<button
								type="button"
								class="rt-toolbar-button h-6 w-6 cursor-pointer opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
								onclick={() => copyText(displayedFieldText(field), field.name)}
								title={`Copy ${field.name}`}
								aria-label={`Copy ${field.name}`}
							>
								{#if copiedField === field.name}
									<Check class="text-success h-3 w-3" />
								{:else}
									<Copy class="h-3 w-3" />
								{/if}
							</button>
						</div>

						{#if field.value === null || field.value === undefined}
							<div
								class="text-muted-foreground mt-1.5 rounded border border-dashed px-2.5 py-1.5 font-mono text-[12px] italic"
							>
								NULL
							</div>
						{:else}
							<pre
								class="rt-code-surface mt-1.5 max-h-56 overflow-auto rounded border px-2.5 py-2 font-mono text-[12px] leading-relaxed break-words whitespace-pre-wrap">{displayedFieldText(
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

			{#if foreignReferences.length > 0 && !search.trim()}
				<div class="border-t bg-[var(--surface-sunken)] px-4 py-3">
					<div class="text-muted-foreground mb-2 text-[11px] font-semibold">References</div>
					<div class="space-y-1.5">
						{#each foreignReferences as ref (ref.column.name)}
							<button
								type="button"
								class="flex w-full cursor-pointer items-center justify-between gap-2 rounded-md border bg-[var(--surface-raised)] px-2.5 py-2 text-left transition-colors hover:bg-[var(--surface-hover)] disabled:cursor-default disabled:opacity-60"
								disabled={!onOpenReference}
								onclick={() => onOpenReference?.(ref.column, ref.value)}
								title={`Open ${ref.relation.schema}.${ref.relation.table}`}
							>
								<span class="flex min-w-0 items-center gap-2">
									<Link2 class="text-info-foreground h-3.5 w-3.5 shrink-0" />
									<span class="truncate font-mono text-[12px] font-semibold">
										{ref.relation.table}
									</span>
								</span>
								<span
									class="text-muted-foreground flex shrink-0 items-center gap-1 font-mono text-[11px]"
								>
									<span>
										{ref.relation.column} = {ref.value === null || ref.value === undefined
											? 'NULL'
											: String(ref.value)}
									</span>
									{#if onOpenReference}
										<ChevronRight class="h-3.5 w-3.5" />
									{/if}
								</span>
							</button>
						{/each}
					</div>
				</div>
			{/if}
		</div>

		<footer
			class="flex min-h-11 flex-wrap items-center justify-between gap-2 border-t bg-[var(--surface-raised)] px-4 py-2"
		>
			<span class="text-muted-foreground text-[11px]">Copy row</span>
			<div class="flex items-center gap-1.5">
				<button
					type="button"
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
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
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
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
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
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
