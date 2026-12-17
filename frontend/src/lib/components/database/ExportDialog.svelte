<script lang="ts">
	import {
		Download,
		FileSpreadsheet,
		Rows3,
		Database,
		Braces,
		FileCode2,
		X,
		Loader2,
		TriangleAlert
	} from 'lucide-svelte';
	import {
		formatExportBytes,
		type CSVEncoding,
		type ExportFormat,
		type ExportScope,
		type ExportSettings
	} from '$lib/export/options';
	import FilterCombobox from '$lib/components/ui/FilterCombobox.svelte';
	import { database } from '$lib/bindings/models';
	import { focusTrap } from '$lib/actions/focusTrap';

	interface Props {
		open: boolean;
		source: 'table' | 'query';
		sourceName?: string;
		pageRows: number;
		totalRows: number;
		selectedRows?: number;
		initialScope?: ExportScope;
		truncated?: boolean;
		engine?: string;
		exporting?: boolean;
		cancelling?: boolean;
		progress?: database.ExportProgress | null;
		onClose: () => void;
		onCancelExport?: () => void | Promise<void>;
		onExport: (settings: ExportSettings) => void | Promise<void>;
	}

	let {
		open,
		source,
		sourceName = '',
		pageRows,
		totalRows,
		selectedRows = 0,
		initialScope,
		truncated = false,
		engine = '',
		exporting = false,
		cancelling = false,
		progress = null,
		onClose,
		onCancelExport,
		onExport
	}: Props = $props();

	let scope = $state<ExportScope>('page');
	let format = $state<ExportFormat>('csv');
	let delimiter = $state<',' | ';' | '\t'>(',');
	let csvEncoding = $state<CSVEncoding>('utf-8');
	let includeHeader = $state(true);
	let nullValue = $state('');
	let prettyJSON = $state(true);
	let sqlBatchSize = $state(100);
	let includeTransaction = $state(true);
	let upsert = $state(false);
	let wasOpen = false;
	const isOracle = $derived(engine.toLowerCase().includes('oracle'));
	const sqlBatchOptions = $derived(
		isOracle
			? [{ value: '1', label: '1 row per INSERT' }]
			: [
					{ value: '100', label: '100 rows' },
					{ value: '500', label: '500 rows' },
					{ value: '1000', label: '1,000 rows' }
				]
	);
	const csvEncodingOptions = [
		{ value: 'utf-8', label: 'UTF-8' },
		{ value: 'utf-8-bom', label: 'UTF-8 with BOM' },
		{ value: 'utf-16le', label: 'UTF-16 LE' }
	];
	const progressPercent = $derived(
		progress && progress.totalRows > 0
			? Math.min(100, Math.round((progress.rows / progress.totalRows) * 100))
			: null
	);

	$effect(() => {
		if (open && !wasOpen) {
			scope =
				initialScope === 'selected' && selectedRows > 0
					? 'selected'
					: source === 'query'
						? 'loaded'
						: 'page';
			format = 'csv';
			delimiter = ',';
			csvEncoding = 'utf-8';
			includeHeader = true;
			nullValue = '';
			prettyJSON = true;
			sqlBatchSize = isOracle ? 1 : 100;
			includeTransaction = true;
			upsert = false;
		}
		wasOpen = open;
	});

	$effect(() => {
		if (scope === 'selected' && selectedRows === 0) {
			scope = source === 'query' ? 'loaded' : 'page';
		}
	});

	function close() {
		if (!exporting) onClose();
	}

	function handleKeydown(event: KeyboardEvent) {
		if (open && event.key === 'Escape') close();
	}

	function submit() {
		void onExport({
			scope,
			format,
			delimiter,
			csvEncoding,
			includeHeader,
			nullValue,
			prettyJSON,
			sqlBatchSize,
			includeTransaction,
			upsert
		});
	}

	function cancel() {
		if (exporting) {
			if (!cancelling) void onCancelExport?.();
			return;
		}
		close();
	}

	function formatElapsed(milliseconds: number): string {
		if (!Number.isFinite(milliseconds) || milliseconds <= 0) return '0s';
		if (milliseconds < 1000) return `${Math.round(milliseconds)}ms`;
		return `${(milliseconds / 1000).toFixed(milliseconds < 10000 ? 1 : 0)}s`;
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<button
		type="button"
		class="bg-overlay/50 fixed inset-0 z-[80] cursor-default"
		onclick={close}
		aria-label="Close export dialog"
	></button>
	<dialog
		use:focusTrap
		open
		class="bg-popover text-popover-foreground fixed top-1/2 left-1/2 z-[81] m-0 flex max-h-[calc(100vh-32px)] w-[min(560px,calc(100vw-32px))] max-w-none -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-lg border p-0 shadow-2xl"
		aria-modal="true"
		aria-labelledby="export-dialog-title"
	>
		<header class="flex items-start justify-between border-b px-4 py-3.5">
			<div class="flex min-w-0 items-start gap-3">
				{#if format === 'json'}
					<Braces class="text-primary mt-0.5 h-5 w-5 shrink-0" />
				{:else if format === 'sql'}
					<FileCode2 class="text-primary mt-0.5 h-5 w-5 shrink-0" />
				{:else}
					<FileSpreadsheet class="text-primary mt-0.5 h-5 w-5 shrink-0" />
				{/if}
				<div class="min-w-0">
					<h2 id="export-dialog-title" class="text-[14px] font-bold">Export data</h2>
					<p class="text-muted-foreground mt-0.5 text-[12px]">
						Choose what to export, then select the destination file.
					</p>
				</div>
			</div>
			<button
				type="button"
				class="rt-toolbar-button h-8 w-8 cursor-pointer"
				onclick={close}
				disabled={exporting}
				aria-label="Close export dialog"
			>
				<X class="h-4 w-4" />
			</button>
		</header>

		<div class="min-h-0 space-y-4 overflow-y-auto p-4">
			<div>
				<div class="mb-2 flex items-center justify-between">
					<span class="text-[12px] font-semibold">Format</span>
					<span class="text-muted-foreground text-[11px]">
						{format === 'csv'
							? csvEncodingOptions.find((option) => option.value === csvEncoding)?.label
							: format === 'json'
								? 'Unicode'
								: engine || 'SQL'}
					</span>
				</div>
				<div class="grid gap-2 {source === 'table' ? 'grid-cols-3' : 'grid-cols-2'}">
					<button
						type="button"
						class="flex min-h-14 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors {format ===
						'csv'
							? 'border-primary bg-primary/8'
							: 'hover:bg-[var(--surface-hover)]'}"
						onclick={() => (format = 'csv')}
						disabled={exporting}
					>
						<FileSpreadsheet class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
						<span>
							<span class="block text-[12px] font-semibold">CSV</span>
							<span class="text-muted-foreground mt-0.5 block text-[11px]"> Tabular rows </span>
						</span>
					</button>
					<button
						type="button"
						class="flex min-h-14 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors {format ===
						'json'
							? 'border-primary bg-primary/8'
							: 'hover:bg-[var(--surface-hover)]'}"
						onclick={() => (format = 'json')}
						disabled={exporting}
					>
						<Braces class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
						<span>
							<span class="block text-[12px] font-semibold">JSON</span>
							<span class="text-muted-foreground mt-0.5 block text-[11px]"> Typed objects </span>
						</span>
					</button>
					{#if source === 'table'}
						<button
							type="button"
							class="flex min-h-14 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors {format ===
							'sql'
								? 'border-primary bg-primary/8'
								: 'hover:bg-[var(--surface-hover)]'}"
							onclick={() => (format = 'sql')}
							disabled={exporting}
						>
							<FileCode2 class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
							<span>
								<span class="block text-[12px] font-semibold">SQL</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px]">
									INSERT statements
								</span>
							</span>
						</button>
					{/if}
				</div>
			</div>

			<div>
				<div class="mb-2 flex items-center justify-between">
					<span class="text-[12px] font-semibold">Rows</span>
					<span class="text-muted-foreground font-mono text-[11px]">{format.toUpperCase()}</span>
				</div>

				{#if source === 'table'}
					<div class="grid grid-cols-3 gap-2">
						<button
							type="button"
							class="flex min-h-16 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors {scope ===
							'page'
								? 'border-primary bg-primary/8'
								: 'hover:bg-[var(--surface-hover)]'}"
							onclick={() => (scope = 'page')}
							disabled={exporting}
						>
							<Rows3 class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
							<span>
								<span class="block text-[12px] font-semibold">Current page</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px] tabular-nums"
									>{pageRows.toLocaleString()} loaded rows</span
								>
							</span>
						</button>
						<button
							type="button"
							class="flex min-h-16 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-45 {scope ===
							'selected'
								? 'border-primary bg-primary/8'
								: 'hover:bg-[var(--surface-hover)]'}"
							onclick={() => (scope = 'selected')}
							disabled={exporting || selectedRows === 0}
						>
							<Rows3 class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
							<span>
								<span class="block text-[12px] font-semibold">Selected</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px] tabular-nums"
									>{selectedRows.toLocaleString()} on this page</span
								>
							</span>
						</button>
						<button
							type="button"
							class="flex min-h-16 cursor-pointer items-start gap-2.5 rounded-md border p-3 text-left transition-colors {scope ===
							'all'
								? 'border-primary bg-primary/8'
								: 'hover:bg-[var(--surface-hover)]'}"
							onclick={() => (scope = 'all')}
							disabled={exporting}
						>
							<Database class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
							<span>
								<span class="block text-[12px] font-semibold">All filtered rows</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px] tabular-nums"
									>{totalRows.toLocaleString()} database rows</span
								>
							</span>
						</button>
					</div>
				{:else}
					<div class="grid {selectedRows > 0 ? 'grid-cols-2' : 'grid-cols-1'} gap-2">
						<button
							type="button"
							class="rounded-md border p-3 text-left transition-colors {scope === 'loaded'
								? 'border-primary bg-primary/8'
								: 'hover:bg-[var(--surface-hover)]'}"
							onclick={() => (scope = 'loaded')}
							disabled={exporting}
						>
							<span class="flex items-center gap-2">
								<Rows3 class="text-muted-foreground h-3.5 w-3.5" />
								<span class="text-[12px] font-semibold">Loaded query result</span>
								<span class="text-muted-foreground ml-auto font-mono text-[11px] tabular-nums"
									>{totalRows.toLocaleString()} rows</span
								>
							</span>
						</button>
						{#if selectedRows > 0}
							<button
								type="button"
								class="rounded-md border p-3 text-left transition-colors {scope === 'selected'
									? 'border-primary bg-primary/8'
									: 'hover:bg-[var(--surface-hover)]'}"
								onclick={() => (scope = 'selected')}
								disabled={exporting}
							>
								<span class="flex items-center gap-2">
									<Rows3 class="text-muted-foreground h-3.5 w-3.5" />
									<span class="text-[12px] font-semibold">Selected rows</span>
									<span class="text-muted-foreground ml-auto font-mono text-[11px] tabular-nums"
										>{selectedRows.toLocaleString()} rows</span
									>
								</span>
							</button>
						{/if}
					</div>
					<div class="mt-2 rounded-md bg-[var(--surface-sunken)] px-3 py-2.5">
						{#if truncated}
							<div class="text-warning-foreground flex items-start gap-2 text-[11px]">
								<TriangleAlert class="mt-0.5 h-3.5 w-3.5 shrink-0" />
								<span>
									The interactive result was capped. This export contains only the rows currently
									loaded in the query tab{scope === 'selected' ? ' and selected on this page' : ''}.
								</span>
							</div>
						{:else}
							<p class="text-muted-foreground text-[11px]">
								{scope === 'selected'
									? 'Only checked rows from the visible result page will be exported.'
									: 'All rows currently held by this query tab will be exported.'}
							</p>
						{/if}
					</div>
				{/if}
			</div>

			{#if format === 'csv'}
				<div>
					<span class="mb-2 block text-[12px] font-semibold">CSV options</span>
					<div class="grid grid-cols-[1fr_1fr] gap-3 rounded-md border p-3">
						<label class="space-y-1.5">
							<span class="text-muted-foreground block text-[11px] font-semibold">Encoding</span>
							<FilterCombobox
								id="export-csv-encoding"
								options={csvEncodingOptions}
								value={csvEncoding}
								onChange={(value) => (csvEncoding = value as CSVEncoding)}
								placeholder="Encoding"
								searchable={false}
								disabled={exporting}
								triggerClass="h-8 px-2.5 text-[12px]"
							/>
						</label>

						<label class="space-y-1.5">
							<span class="text-muted-foreground block text-[11px] font-semibold">Delimiter</span>
							<span class="flex rounded-md border bg-[var(--surface-sunken)] p-0.5">
								{#each [{ value: ',', label: 'Comma' }, { value: ';', label: 'Semicolon' }, { value: '\t', label: 'Tab' }] as option}
									<button
										type="button"
										class="h-7 flex-1 cursor-pointer rounded text-[11px] font-medium transition-colors {delimiter ===
										option.value
											? 'text-foreground bg-[var(--surface-raised)] font-semibold'
											: 'text-muted-foreground hover:text-foreground'}"
										onclick={() => (delimiter = option.value as ',' | ';' | '\t')}
										disabled={exporting}
									>
										{option.label}
									</button>
								{/each}
							</span>
						</label>

						<label class="col-span-2 space-y-1.5">
							<span class="text-muted-foreground block text-[11px] font-semibold">NULL value</span>
							<input
								class="rt-input h-8 w-full px-2.5 font-mono text-[12px]"
								value={nullValue}
								oninput={(event) => (nullValue = event.currentTarget.value)}
								placeholder="Empty field"
								disabled={exporting}
							/>
						</label>

						<label class="col-span-2 flex cursor-pointer items-center gap-2 border-t pt-3">
							<input
								type="checkbox"
								class="accent-primary h-3.5 w-3.5"
								checked={includeHeader}
								onchange={(event) => (includeHeader = event.currentTarget.checked)}
								disabled={exporting}
							/>
							<span class="text-[12px] font-medium">Include column names as the first row</span>
						</label>
					</div>
				</div>
			{:else if format === 'json'}
				<div>
					<span class="mb-2 block text-[12px] font-semibold">JSON options</span>
					<div class="rounded-md border p-3">
						<label class="flex cursor-pointer items-start gap-2.5">
							<input
								type="checkbox"
								class="accent-primary mt-0.5 h-3.5 w-3.5"
								checked={prettyJSON}
								onchange={(event) => (prettyJSON = event.currentTarget.checked)}
								disabled={exporting}
							/>
							<span>
								<span class="block text-[12px] font-semibold">Pretty-print JSON</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px] leading-relaxed">
									Use two-space indentation. Disable it for a smaller compact file.
								</span>
							</span>
						</label>
						<div class="text-muted-foreground mt-3 border-t pt-3 text-[11px] leading-relaxed">
							Exports one valid JSON array. Dates use ISO 8601 and binary values use a
							<code class="font-mono">base64:</code> prefix.
						</div>
					</div>
				</div>
			{:else}
				<div>
					<span class="mb-2 block text-[12px] font-semibold">SQL options</span>
					<div class="rounded-md border p-3">
						<div class="grid grid-cols-2 gap-3">
							<label class="space-y-1.5">
								<span class="text-muted-foreground block text-[11px] font-semibold">
									Rows per INSERT
								</span>
								<FilterCombobox
									id="export-sql-batch-size"
									options={sqlBatchOptions}
									value={String(sqlBatchSize)}
									onChange={(value) => (sqlBatchSize = Number(value))}
									placeholder="Rows per INSERT"
									searchable={false}
									disabled={exporting}
									triggerClass="h-8 px-2.5 text-[12px]"
								/>
							</label>

							<label
								class="flex cursor-pointer items-start gap-2 rounded-md bg-[var(--surface-sunken)] px-2.5 py-2"
							>
								<input
									type="checkbox"
									class="accent-primary mt-0.5 h-3.5 w-3.5"
									checked={includeTransaction}
									onchange={(event) => (includeTransaction = event.currentTarget.checked)}
									disabled={exporting}
								/>
								<span>
									<span class="block text-[12px] font-semibold">Wrap in transaction</span>
									<span class="text-muted-foreground mt-0.5 block text-[11px] leading-relaxed">
										{isOracle ? 'Use SET TRANSACTION and COMMIT.' : 'Add BEGIN and COMMIT.'}
									</span>
								</span>
							</label>
						</div>

						{#if engine.toLowerCase().includes('mysql') || engine.toLowerCase().includes('maria')}
							<label
								class="border-info-border bg-info-soft text-info-foreground mt-3 flex cursor-pointer items-start gap-2 rounded-md border px-2.5 py-2"
							>
								<input
									type="checkbox"
									class="accent-primary mt-0.5 h-3.5 w-3.5"
									checked={upsert}
									onchange={(event) => (upsert = event.currentTarget.checked)}
									disabled={exporting}
								/>
								<span>
									<span class="block text-[12px] font-semibold">Update duplicate keys</span>
									<span class="mt-0.5 block text-[11px] leading-relaxed opacity-85">
										Append ON DUPLICATE KEY UPDATE for non-key columns.
									</span>
								</span>
							</label>
						{/if}

						<div class="text-muted-foreground mt-3 border-t pt-3 text-[11px] leading-relaxed">
							{#if sourceName}
								<span class="text-foreground block truncate font-mono font-semibold">
									Target: {sourceName}
								</span>
							{/if}
							<span class:mt-1={sourceName !== ''} class="block">
								{engine || 'The active driver'} quotes native values. Generated columns are skipped{engine
									.toLowerCase()
									.includes('postgres')
									? '; sequence state is not changed.'
									: '.'}
							</span>
						</div>
					</div>
				</div>
			{/if}

			{#if exporting}
				<div class="rounded-md border bg-[var(--surface-sunken)] p-3" aria-live="polite">
					<div class="flex items-start justify-between gap-3">
						<div class="flex min-w-0 items-start gap-2.5">
							<Loader2 class="text-primary mt-0.5 h-4 w-4 shrink-0 animate-spin" />
							<span class="min-w-0">
								<span class="block text-[12px] font-semibold">
									{cancelling || progress?.status === 'cancelling'
										? 'Stopping export safely…'
										: progress?.status === 'running'
											? 'Writing export file…'
											: 'Choose a destination in the system dialog'}
								</span>
								<span class="text-muted-foreground mt-0.5 block text-[11px] tabular-nums">
									{#if progress?.status === 'running' || progress?.status === 'cancelling'}
										{progress.rows.toLocaleString()}
										{progress.totalRows > 0 ? ` of ${progress.totalRows.toLocaleString()}` : ''}
										rows · {formatExportBytes(progress.bytes)} · {formatElapsed(progress.elapsedMs)}
									{:else}
										No destination file is changed until writing completes.
									{/if}
								</span>
							</span>
						</div>
						{#if progressPercent !== null && progress?.status !== 'preparing'}
							<span class="text-primary font-mono text-[12px] font-bold tabular-nums"
								>{progressPercent}%</span
							>
						{/if}
					</div>
					<div
						class="bg-muted mt-3 h-1 overflow-hidden rounded-full"
						role="progressbar"
						aria-label="Export progress"
						aria-valuemin="0"
						aria-valuemax="100"
						aria-valuenow={progressPercent ?? undefined}
					>
						{#if progressPercent === null || progress?.status === 'preparing'}
							<div class="rt-loading-progress h-full w-full"></div>
						{:else}
							<div
								class="bg-primary h-full rounded-full transition-[width] duration-200"
								style={`width: ${progressPercent}%`}
							></div>
						{/if}
					</div>
				</div>
			{/if}
		</div>

		<footer class="flex items-center justify-between border-t bg-[var(--surface-sunken)] px-4 py-3">
			<span class="text-muted-foreground text-[11px]">
				{exporting
					? 'Cancellation keeps any existing destination file intact.'
					: 'The destination is written only after export completes.'}
			</span>
			<div class="flex items-center gap-2">
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
					onclick={cancel}
					disabled={exporting && (cancelling || progress?.cancellable === false)}
				>
					{exporting ? (cancelling ? 'Cancelling…' : 'Cancel export') : 'Cancel'}
				</button>
				<button
					type="button"
					class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold disabled:pointer-events-none disabled:opacity-60"
					onclick={submit}
					disabled={exporting}
				>
					{#if exporting}
						<Loader2 class="h-3.5 w-3.5 animate-spin" />
						{cancelling ? 'Stopping…' : 'Exporting…'}
					{:else}
						<Download class="h-3.5 w-3.5" />
						Choose destination
					{/if}
				</button>
			</div>
		</footer>
	</dialog>
{/if}
