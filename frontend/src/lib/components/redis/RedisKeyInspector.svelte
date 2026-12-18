<script lang="ts">
	import { untrack } from 'svelte';
	import {
		AlertCircle,
		Check,
		Clock3,
		Copy,
		HardDrive,
		Loader2,
		Pencil,
		Plus,
		RefreshCw,
		Save,
		Trash2,
		X
	} from 'lucide-svelte';
	import {
		InspectRedisKey,
		MutateRedisKey
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import type { database } from '$lib/bindings/models';
	import { createServiceError } from '$lib/errors/service';
	import { addConsoleLog } from '$lib/stores/status.svelte';

	interface Props {
		connectionId: string;
		schema: string;
		keyName: string | null;
		writeBlocked?: boolean;
		onClose: () => void;
		onKeyChanged?: (event: { action: 'updated' | 'renamed' | 'deleted'; key: string }) => void;
	}

	let {
		connectionId,
		schema,
		keyName,
		writeBlocked = false,
		onClose,
		onKeyChanged
	}: Props = $props();

	let detail = $state<database.RedisKeyDetail | null>(null);
	let loading = $state(false);
	let saving = $state(false);
	let error = $state('');
	let statusNotice = $state('');
	let copiedKey = $state(false);

	// String editor state
	let stringDraft = $state('');
	let prettyJsonMode = $state(false);

	// TTL & Rename inline editors
	let editingTtl = $state(false);
	let ttlDraft = $state('');
	let editingRename = $state(false);
	let renameDraft = $state('');
	let confirmDelete = $state(false);

	// Collection filter & add forms
	let itemFilter = $state('');
	let newField = $state('');
	let newValue = $state('');
	let newScore = $state('0');
	let editingHashField = $state<string | null>(null);
	let editingHashValue = $state('');
	let editingListIndex = $state<number | null>(null);
	let editingListValue = $state('');

	const typeBadgeClass = $derived.by(() => {
		const t = detail?.type || '';
		if (t === 'string') return 'border-info-border bg-info-soft text-info-foreground';
		if (t === 'hash') return 'border-success-border bg-success-soft text-success-foreground';
		if (t === 'stream') return 'border-warning-border bg-warning-soft text-warning-foreground';
		if (t === 'zset') return 'border-[var(--brand-border)] bg-[var(--brand-soft)] text-primary';
		return 'border-border bg-muted text-foreground';
	});

	const canPrettyJson = $derived.by(() => {
		if (detail?.type !== 'string') return false;
		const trimmed = stringDraft.trim();
		if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return false;
		try {
			JSON.parse(trimmed);
			return true;
		} catch {
			return false;
		}
	});

	const filteredHashEntries = $derived.by(() => {
		const list = detail?.hashEntries ?? [];
		const q = itemFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((e) => `${e.field} ${e.value}`.toLowerCase().includes(q));
	});

	const filteredListEntries = $derived.by(() => {
		const list = detail?.listEntries ?? [];
		const q = itemFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((e) => `${e.index} ${e.value}`.toLowerCase().includes(q));
	});

	const filteredSetMembers = $derived.by(() => {
		const list = detail?.setMembers ?? [];
		const q = itemFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((m) => m.toLowerCase().includes(q));
	});

	const filteredZSetEntries = $derived.by(() => {
		const list = detail?.zsetEntries ?? [];
		const q = itemFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((e) => `${e.member} ${e.score}`.toLowerCase().includes(q));
	});

	const filteredStreamEntries = $derived.by(() => {
		const list = detail?.streamEntries ?? [];
		const q = itemFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((e) =>
			`${e.id} ${e.fields.map((f) => `${f.field}:${f.value}`).join(' ')}`.toLowerCase().includes(q)
		);
	});

	function formatBytes(bytes: number): string {
		if (!bytes || bytes <= 0) return '-';
		if (bytes < 1024) return `${bytes} B`;
		if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
		return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
	}

	function formatTtl(sec: number): string {
		if (sec < 0) return 'No expiry';
		if (sec < 60) return `${sec}s`;
		if (sec < 3600) return `${Math.floor(sec / 60)}m ${sec % 60}s`;
		return `${Math.floor(sec / 3600)}h ${Math.floor((sec % 3600) / 60)}m`;
	}

	async function loadDetail(targetKey: string) {
		if (!connectionId || !targetKey) return;
		loading = true;
		error = '';
		statusNotice = '';
		confirmDelete = false;
		editingTtl = false;
		editingRename = false;
		editingHashField = null;
		editingListIndex = null;
		try {
			const res = await InspectRedisKey(connectionId, schema || 'db0', targetKey);
			if (res.errors?.length || !res.data) {
				throw createServiceError(res.errors?.[0], `Could not inspect key "${targetKey}"`);
			}
			detail = res.data;
			stringDraft = res.data.stringValue ?? '';
			prettyJsonMode = false;
			ttlDraft = res.data.ttlSeconds >= 0 ? String(res.data.ttlSeconds) : '';
			renameDraft = res.data.key;
		} catch (e: any) {
			error = e?.message || `Could not inspect key "${targetKey}"`;
			detail = null;
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		const nextKey = keyName;
		if (nextKey) {
			untrack(() => {
				void loadDetail(nextKey);
			});
		} else {
			detail = null;
		}
	});

	function togglePrettyJson() {
		if (!canPrettyJson) return;
		try {
			const parsed = JSON.parse(stringDraft);
			if (prettyJsonMode) {
				stringDraft = JSON.stringify(parsed);
				prettyJsonMode = false;
			} else {
				stringDraft = JSON.stringify(parsed, null, 2);
				prettyJsonMode = true;
			}
		} catch {
			// ignore invalid JSON
		}
	}

	async function runMutation(
		req: Partial<database.RedisMutateKeyRequest> & { action: string },
		notice: string,
		eventAction: 'updated' | 'renamed' | 'deleted' = 'updated'
	) {
		if (!detail || saving || writeBlocked) return;
		saving = true;
		error = '';
		statusNotice = '';
		try {
			const payload: database.RedisMutateKeyRequest = {
				key: detail.key,
				action: req.action,
				newKey: req.newKey ?? '',
				ttlSeconds: req.ttlSeconds ?? 0,
				value: req.value ?? '',
				field: req.field ?? '',
				index: req.index ?? 0,
				score: req.score ?? 0,
				streamId: req.streamId ?? '',
				streamFields: req.streamFields ?? []
			};
			const res = await MutateRedisKey(connectionId, schema || 'db0', payload);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Redis key update failed');
			}
			const next = res.data;
			if (!next || next.type === 'none' || eventAction === 'deleted') {
				const removedKey = detail.key;
				detail = null;
				addConsoleLog(`Deleted Redis key "${removedKey}"`, 'info');
				onKeyChanged?.({ action: 'deleted', key: removedKey });
				onClose();
				return;
			}
			detail = next;
			stringDraft = next.stringValue ?? '';
			ttlDraft = next.ttlSeconds >= 0 ? String(next.ttlSeconds) : '';
			renameDraft = next.key;
			editingTtl = false;
			editingRename = false;
			editingHashField = null;
			editingListIndex = null;
			confirmDelete = false;
			statusNotice = notice;
			addConsoleLog(`${notice} (${next.key})`, 'info');
			onKeyChanged?.({ action: eventAction, key: next.key });
		} catch (e: any) {
			error = e?.message || 'Redis operation failed';
		} finally {
			saving = false;
		}
	}

	async function copyKeyName() {
		if (!detail) return;
		try {
			await navigator.clipboard.writeText(detail.key);
			copiedKey = true;
			setTimeout(() => (copiedKey = false), 1400);
		} catch {
			// clipboard unavailable
		}
	}
</script>

{#if keyName}
	<aside
		class="flex h-full min-h-0 w-[440px] shrink-0 flex-col border-l bg-[var(--surface-raised)]"
		aria-label="Redis key inspector"
	>
		<!-- Inspector Header -->
		<div class="shrink-0 border-b px-4 py-3">
			<div class="flex items-start justify-between gap-2">
				<div class="min-w-0 flex-1">
					{#if editingRename && detail}
						<div class="flex items-center gap-1.5">
							<input
								type="text"
								aria-label="New key name"
								class="rt-input h-7 flex-1 font-mono text-[12px]"
								bind:value={renameDraft}
							/>
							<button
								type="button"
								class="rt-primary-button h-7 cursor-pointer rounded px-2 text-[11px] font-semibold"
								onclick={() =>
									runMutation({ action: 'rename', newKey: renameDraft }, 'Renamed key', 'renamed')}
								disabled={saving || !renameDraft.trim()}
							>
								Save
							</button>
							<button
								type="button"
								class="rt-toolbar-button h-7 w-7 cursor-pointer"
								onclick={() => (editingRename = false)}
								aria-label="Cancel rename"
							>
								<X class="h-3.5 w-3.5" />
							</button>
						</div>
					{:else}
						<div class="flex items-center gap-1.5">
							{#if detail}
								<span
									class="shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px] font-bold uppercase {typeBadgeClass}"
								>
									{detail.type}
								</span>
							{/if}
							<h3 class="truncate font-mono text-[12.5px] font-bold" title={detail?.key || keyName}>
								{detail?.key || keyName}
							</h3>
						</div>
					{/if}
				</div>

				<div class="flex shrink-0 items-center gap-1">
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={copyKeyName}
						title="Copy key name"
						aria-label="Copy key name"
					>
						{#if copiedKey}
							<Check class="text-success-foreground h-3.5 w-3.5" />
						{:else}
							<Copy class="h-3.5 w-3.5" />
						{/if}
					</button>
					{#if !writeBlocked && detail}
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer"
							onclick={() => (editingRename = !editingRename)}
							title="Rename key"
							aria-label="Rename key"
						>
							<Pencil class="h-3.5 w-3.5" />
						</button>
					{/if}
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={() => detail && loadDetail(detail.key)}
						disabled={loading}
						title="Refresh key"
						aria-label="Refresh key"
					>
						<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
					</button>
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={onClose}
						title="Close inspector"
						aria-label="Close inspector"
					>
						<X class="h-3.5 w-3.5" />
					</button>
				</div>
			</div>

			{#if detail}
				<div class="mt-2.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
					<button
						type="button"
						class="border-border inline-flex h-6 cursor-pointer items-center gap-1 rounded border bg-[var(--surface-sunken)] px-2 text-[11px] hover:bg-[var(--surface-hover)]"
						onclick={() => !writeBlocked && (editingTtl = !editingTtl)}
						title={writeBlocked ? 'Connection is read-only' : 'Edit TTL / expiration'}
					>
						<Clock3 class="h-3 w-3 opacity-70" />
						<span>TTL: {formatTtl(detail.ttlSeconds)}</span>
					</button>

					{#if detail.memoryBytes > 0}
						<span
							class="border-border text-muted-foreground inline-flex h-6 items-center gap-1 rounded border bg-[var(--surface-sunken)] px-2"
						>
							<HardDrive class="h-3 w-3 opacity-70" />
							{formatBytes(detail.memoryBytes)}
						</span>
					{/if}

					{#if detail.encoding}
						<span
							class="border-border text-muted-foreground inline-flex h-6 items-center rounded border bg-[var(--surface-sunken)] px-2"
						>
							{detail.encoding}
						</span>
					{/if}

					<span
						class="border-border text-muted-foreground inline-flex h-6 items-center rounded border bg-[var(--surface-sunken)] px-2 tabular-nums"
					>
						{detail.length.toLocaleString()}
						{detail.type === 'string' ? 'bytes' : 'items'}
					</span>

					{#if !writeBlocked}
						<div class="ml-auto">
							{#if confirmDelete}
								<div class="flex items-center gap-1">
									<button
										type="button"
										class="border-danger-border bg-danger-soft text-danger-foreground h-6 cursor-pointer rounded border px-2 text-[10.5px] font-semibold"
										onclick={() => runMutation({ action: 'delete' }, 'Deleted key', 'deleted')}
										disabled={saving}
									>
										Confirm DEL
									</button>
									<button
										type="button"
										class="rt-toolbar-button h-6 px-1.5 text-[10.5px]"
										onclick={() => (confirmDelete = false)}
									>
										Cancel
									</button>
								</div>
							{:else}
								<button
									type="button"
									class="rt-toolbar-button text-danger-foreground hover:bg-danger-soft h-6 w-6 cursor-pointer"
									onclick={() => (confirmDelete = true)}
									title="Delete key"
									aria-label="Delete key"
								>
									<Trash2 class="h-3.5 w-3.5" />
								</button>
							{/if}
						</div>
					{/if}
				</div>

				{#if editingTtl && !writeBlocked}
					<div
						class="mt-2 flex items-center gap-1.5 rounded-md border bg-[var(--surface-sunken)] p-2"
					>
						<input
							type="number"
							min="0"
							aria-label="TTL in seconds"
							class="rt-input h-7 flex-1 font-mono text-[11.5px]"
							placeholder="Seconds (e.g. 300)"
							bind:value={ttlDraft}
						/>
						<button
							type="button"
							class="rt-primary-button h-7 cursor-pointer rounded px-2 text-[11px] font-semibold"
							onclick={() =>
								runMutation(
									{ action: 'set_ttl', ttlSeconds: Number(ttlDraft) || 0 },
									`Updated TTL to ${ttlDraft || '0'}s`
								)}
							disabled={saving}
						>
							Set TTL
						</button>
						<button
							type="button"
							class="rt-toolbar-button border-border h-7 cursor-pointer border px-2 text-[11px]"
							onclick={() =>
								runMutation({ action: 'set_ttl', ttlSeconds: -1 }, 'Removed expiration (PERSIST)')}
							disabled={saving}
						>
							Persist
						</button>
					</div>
				{/if}
			{/if}
		</div>

		{#if error}
			<div
				role="alert"
				class="border-danger-border bg-danger-soft text-danger-foreground flex shrink-0 items-center gap-2 border-b px-4 py-2 text-[11.5px]"
			>
				<AlertCircle class="h-3.5 w-3.5 shrink-0" />
				<span class="min-w-0 break-words">{error}</span>
			</div>
		{:else if statusNotice}
			<div
				role="status"
				class="border-success-border bg-success-soft text-success-foreground shrink-0 border-b px-4 py-1.5 text-[11.5px] font-medium"
			>
				{statusNotice}
			</div>
		{/if}

		<!-- Type-Aware Body -->
		<div class="min-h-0 flex-1 overflow-y-auto p-4">
			{#if loading && !detail}
				<div class="text-muted-foreground flex h-48 items-center justify-center gap-2 text-[12px]">
					<Loader2 class="h-4 w-4 animate-spin" />
					Inspecting key…
				</div>
			{:else if detail}
				{#if detail.type === 'string'}
					<div class="flex h-full flex-col gap-2.5">
						<div class="flex items-center justify-between gap-2">
							<span class="text-muted-foreground text-[11px] font-semibold">String value</span>
							<div class="flex items-center gap-1.5">
								{#if canPrettyJson}
									<button
										type="button"
										class="rt-toolbar-button border-border h-7 cursor-pointer border px-2 text-[11px] font-medium"
										onclick={togglePrettyJson}
									>
										{prettyJsonMode ? 'Compact JSON' : 'Pretty JSON'}
									</button>
								{/if}
								{#if !writeBlocked}
									<button
										type="button"
										class="rt-primary-button inline-flex h-7 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
										onclick={() =>
											runMutation(
												{ action: 'set_string', value: stringDraft },
												'Saved string value'
											)}
										disabled={saving}
									>
										<Save class="h-3 w-3" />
										Save
									</button>
								{/if}
							</div>
						</div>
						<textarea
							aria-label="Redis string value"
							class="rt-input min-h-[280px] flex-1 resize-y p-2.5 font-mono text-[12px] leading-relaxed"
							bind:value={stringDraft}
							readonly={writeBlocked}
						></textarea>
					</div>
				{:else if detail.type === 'hash'}
					<div class="space-y-3">
						<input
							type="search"
							aria-label="Filter hash fields"
							class="rt-input h-8 w-full text-[12px]"
							placeholder="Filter fields or values…"
							bind:value={itemFilter}
						/>

						{#if !writeBlocked}
							<div class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-1.5">
								<input
									type="text"
									aria-label="New hash field"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Field"
									bind:value={newField}
								/>
								<input
									type="text"
									aria-label="New hash value"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Value"
									bind:value={newValue}
								/>
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
									onclick={async () => {
										await runMutation(
											{ action: 'hset', field: newField, value: newValue },
											`Set field "${newField}"`
										);
										newField = '';
										newValue = '';
									}}
									disabled={saving || !newField.trim()}
								>
									<Plus class="h-3.5 w-3.5" />
									HSET
								</button>
							</div>
						{/if}

						<div class="overflow-hidden rounded-md border">
							<table class="w-full table-fixed text-left text-[12px]">
								<thead class="bg-[var(--surface-sunken)]">
									<tr class="border-b">
										<th class="h-8 w-[38%] px-2.5 text-[11px] font-semibold">Field</th>
										<th class="h-8 px-2.5 text-[11px] font-semibold">Value</th>
										{#if !writeBlocked}
											<th class="h-8 w-16 px-2"></th>
										{/if}
									</tr>
								</thead>
								<tbody class="divide-y">
									{#each filteredHashEntries as entry (entry.field)}
										<tr>
											<td
												class="truncate px-2.5 py-2 font-mono text-[11.5px] font-semibold"
												title={entry.field}
											>
												{entry.field}
											</td>
											<td class="px-2.5 py-2 font-mono text-[11.5px] break-all">
												{#if editingHashField === entry.field}
													<div class="flex items-center gap-1">
														<input
															type="text"
															class="rt-input h-7 flex-1 font-mono text-[11.5px]"
															bind:value={editingHashValue}
														/>
														<button
															type="button"
															class="rt-primary-button h-7 cursor-pointer rounded px-2 text-[11px]"
															onclick={() =>
																runMutation(
																	{ action: 'hset', field: entry.field, value: editingHashValue },
																	`Updated field "${entry.field}"`
																)}
														>
															Save
														</button>
													</div>
												{:else}
													{entry.value}
												{/if}
											</td>
											{#if !writeBlocked}
												<td class="px-1.5 py-2 text-right">
													<div class="flex items-center justify-end gap-0.5">
														<button
															type="button"
															class="rt-toolbar-button h-6 w-6 cursor-pointer"
															onclick={() => {
																editingHashField = entry.field;
																editingHashValue = entry.value;
															}}
															aria-label={`Edit field ${entry.field}`}
														>
															<Pencil class="h-3 w-3" />
														</button>
														<button
															type="button"
															class="rt-toolbar-button text-danger-foreground h-6 w-6 cursor-pointer"
															onclick={() =>
																runMutation(
																	{ action: 'hdel', field: entry.field },
																	`Deleted field "${entry.field}"`
																)}
															aria-label={`Delete field ${entry.field}`}
														>
															<Trash2 class="h-3 w-3" />
														</button>
													</div>
												</td>
											{/if}
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{:else if detail.type === 'list'}
					<div class="space-y-3">
						<input
							type="search"
							aria-label="Filter list items"
							class="rt-input h-8 w-full text-[12px]"
							placeholder="Filter list items…"
							bind:value={itemFilter}
						/>

						{#if !writeBlocked}
							<div class="flex items-center gap-1.5">
								<input
									type="text"
									aria-label="New list value"
									class="rt-input h-8 flex-1 font-mono text-[11.5px]"
									placeholder="Item value"
									bind:value={newValue}
								/>
								<button
									type="button"
									class="rt-toolbar-button border-border h-8 cursor-pointer border px-2 text-[11px] font-semibold"
									onclick={async () => {
										await runMutation(
											{ action: 'lpush', value: newValue },
											'Pushed item to head (LPUSH)'
										);
										newValue = '';
									}}
									disabled={saving || !newValue}
								>
									LPUSH
								</button>
								<button
									type="button"
									class="rt-primary-button h-8 cursor-pointer rounded px-2.5 text-[11px] font-semibold"
									onclick={async () => {
										await runMutation(
											{ action: 'rpush', value: newValue },
											'Appended item to tail (RPUSH)'
										);
										newValue = '';
									}}
									disabled={saving || !newValue}
								>
									RPUSH
								</button>
							</div>
						{/if}

						<div class="overflow-hidden rounded-md border">
							<table class="w-full table-fixed text-left text-[12px]">
								<thead class="bg-[var(--surface-sunken)]">
									<tr class="border-b">
										<th class="h-8 w-14 px-2.5 text-[11px] font-semibold">#</th>
										<th class="h-8 px-2.5 text-[11px] font-semibold">Value</th>
										{#if !writeBlocked}
											<th class="h-8 w-16 px-2"></th>
										{/if}
									</tr>
								</thead>
								<tbody class="divide-y">
									{#each filteredListEntries as item (item.index)}
										<tr>
											<td
												class="text-muted-foreground px-2.5 py-2 font-mono text-[11px] tabular-nums"
											>
												{item.index}
											</td>
											<td class="px-2.5 py-2 font-mono text-[11.5px] break-all">
												{#if editingListIndex === item.index}
													<div class="flex items-center gap-1">
														<input
															type="text"
															class="rt-input h-7 flex-1 font-mono text-[11.5px]"
															bind:value={editingListValue}
														/>
														<button
															type="button"
															class="rt-primary-button h-7 cursor-pointer rounded px-2 text-[11px]"
															onclick={() =>
																runMutation(
																	{ action: 'lset', index: item.index, value: editingListValue },
																	`Updated index ${item.index}`
																)}
														>
															Save
														</button>
													</div>
												{:else}
													{item.value}
												{/if}
											</td>
											{#if !writeBlocked}
												<td class="px-1.5 py-2 text-right">
													<div class="flex items-center justify-end gap-0.5">
														<button
															type="button"
															class="rt-toolbar-button h-6 w-6 cursor-pointer"
															onclick={() => {
																editingListIndex = item.index;
																editingListValue = item.value;
															}}
															aria-label={`Edit index ${item.index}`}
														>
															<Pencil class="h-3 w-3" />
														</button>
														<button
															type="button"
															class="rt-toolbar-button text-danger-foreground h-6 w-6 cursor-pointer"
															onclick={() =>
																runMutation(
																	{ action: 'lrem', value: item.value },
																	'Removed item (LREM)'
																)}
															aria-label={`Remove index ${item.index}`}
														>
															<Trash2 class="h-3 w-3" />
														</button>
													</div>
												</td>
											{/if}
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{:else if detail.type === 'set'}
					<div class="space-y-3">
						<input
							type="search"
							aria-label="Filter set members"
							class="rt-input h-8 w-full text-[12px]"
							placeholder="Filter set members…"
							bind:value={itemFilter}
						/>

						{#if !writeBlocked}
							<div class="flex items-center gap-1.5">
								<input
									type="text"
									aria-label="New set member"
									class="rt-input h-8 flex-1 font-mono text-[11.5px]"
									placeholder="Member value"
									bind:value={newValue}
								/>
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
									onclick={async () => {
										await runMutation(
											{ action: 'sadd', value: newValue },
											'Added set member (SADD)'
										);
										newValue = '';
									}}
									disabled={saving || !newValue}
								>
									<Plus class="h-3.5 w-3.5" />
									SADD
								</button>
							</div>
						{/if}

						<div class="divide-y overflow-hidden rounded-md border">
							{#each filteredSetMembers as member (member)}
								<div
									class="flex items-center justify-between gap-2 px-3 py-2 font-mono text-[11.5px]"
								>
									<span class="min-w-0 break-all">{member}</span>
									{#if !writeBlocked}
										<button
											type="button"
											class="rt-toolbar-button text-danger-foreground h-6 w-6 shrink-0 cursor-pointer"
											onclick={() =>
												runMutation({ action: 'srem', value: member }, 'Removed set member')}
											aria-label={`Remove member ${member}`}
										>
											<Trash2 class="h-3 w-3" />
										</button>
									{/if}
								</div>
							{/each}
						</div>
					</div>
				{:else if detail.type === 'zset'}
					<div class="space-y-3">
						<input
							type="search"
							aria-label="Filter sorted set"
							class="rt-input h-8 w-full text-[12px]"
							placeholder="Filter members or scores…"
							bind:value={itemFilter}
						/>

						{#if !writeBlocked}
							<div class="grid grid-cols-[88px_minmax(0,1fr)_auto] gap-1.5">
								<input
									type="number"
									step="any"
									aria-label="Member score"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Score"
									bind:value={newScore}
								/>
								<input
									type="text"
									aria-label="Sorted set member"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Member"
									bind:value={newValue}
								/>
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
									onclick={async () => {
										await runMutation(
											{ action: 'zadd', score: Number(newScore) || 0, value: newValue },
											'Updated sorted set (ZADD)'
										);
										newValue = '';
									}}
									disabled={saving || !newValue}
								>
									<Plus class="h-3.5 w-3.5" />
									ZADD
								</button>
							</div>
						{/if}

						<div class="overflow-hidden rounded-md border">
							<table class="w-full table-fixed text-left text-[12px]">
								<thead class="bg-[var(--surface-sunken)]">
									<tr class="border-b">
										<th class="h-8 w-24 px-2.5 text-[11px] font-semibold">Score</th>
										<th class="h-8 px-2.5 text-[11px] font-semibold">Member</th>
										{#if !writeBlocked}
											<th class="h-8 w-10 px-2"></th>
										{/if}
									</tr>
								</thead>
								<tbody class="divide-y">
									{#each filteredZSetEntries as item (item.member)}
										<tr>
											<td
												class="text-primary px-2.5 py-2 font-mono text-[11.5px] font-semibold tabular-nums"
											>
												{item.score}
											</td>
											<td class="px-2.5 py-2 font-mono text-[11.5px] break-all">{item.member}</td>
											{#if !writeBlocked}
												<td class="px-1.5 py-2 text-right">
													<button
														type="button"
														class="rt-toolbar-button text-danger-foreground h-6 w-6 cursor-pointer"
														onclick={() =>
															runMutation(
																{ action: 'zrem', value: item.member },
																'Removed zset member'
															)}
														aria-label={`Remove ${item.member}`}
													>
														<Trash2 class="h-3 w-3" />
													</button>
												</td>
											{/if}
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{:else if detail.type === 'stream'}
					<div class="space-y-3">
						{#if detail.streamGroups?.length}
							<div class="rounded-md border bg-[var(--surface-sunken)] p-2.5">
								<div class="text-muted-foreground mb-1.5 text-[11px] font-semibold">
									Consumer groups ({detail.streamGroups.length})
								</div>
								<div class="flex flex-wrap gap-1.5">
									{#each detail.streamGroups as grp (grp.name)}
										<span
											class="rounded border bg-[var(--surface-raised)] px-2 py-1 font-mono text-[11px]"
										>
											<strong>{grp.name}</strong> · {grp.consumers} consumers · {grp.pending} pending
										</span>
									{/each}
								</div>
							</div>
						{/if}

						{#if !writeBlocked}
							<div class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-1.5">
								<input
									type="text"
									aria-label="Stream field"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Field (e.g. event)"
									bind:value={newField}
								/>
								<input
									type="text"
									aria-label="Stream value"
									class="rt-input h-8 font-mono text-[11.5px]"
									placeholder="Value"
									bind:value={newValue}
								/>
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
									onclick={async () => {
										await runMutation(
											{
												action: 'xadd',
												streamId: '*',
												streamFields: [{ field: newField, value: newValue }]
											},
											'Appended stream entry (XADD)'
										);
										newField = '';
										newValue = '';
									}}
									disabled={saving || !newField.trim()}
								>
									<Plus class="h-3.5 w-3.5" />
									XADD
								</button>
							</div>
						{/if}

						<input
							type="search"
							aria-label="Filter stream entries"
							class="rt-input h-8 w-full text-[12px]"
							placeholder="Filter stream IDs or fields…"
							bind:value={itemFilter}
						/>

						<div class="divide-y overflow-hidden rounded-md border">
							{#each filteredStreamEntries as entry (entry.id)}
								<div class="p-2.5">
									<div class="flex items-center justify-between gap-2">
										<span class="text-primary font-mono text-[11.5px] font-semibold">
											{entry.id}
										</span>
										{#if !writeBlocked}
											<button
												type="button"
												class="rt-toolbar-button text-danger-foreground h-6 w-6 cursor-pointer"
												onclick={() =>
													runMutation(
														{ action: 'xdel', streamId: entry.id },
														`Deleted entry ${entry.id}`
													)}
												aria-label={`Delete stream entry ${entry.id}`}
											>
												<Trash2 class="h-3 w-3" />
											</button>
										{/if}
									</div>
									<div class="mt-1.5 flex flex-wrap gap-1">
										{#each entry.fields as f (f.field)}
											<span class="bg-muted rounded px-1.5 py-0.5 font-mono text-[11px]">
												<span class="text-muted-foreground">{f.field}=</span>{f.value}
											</span>
										{/each}
									</div>
								</div>
							{:else}
								<div class="text-muted-foreground p-6 text-center text-[12px]">
									No stream entries found.
								</div>
							{/each}
						</div>
					</div>
				{:else}
					<pre
						class="bg-muted overflow-x-auto rounded-md p-3 font-mono text-[11.5px] whitespace-pre-wrap">{detail.stringValue ||
							'Unsupported type'}</pre>
				{/if}

				{#if detail.truncated}
					<p class="text-muted-foreground mt-3 text-[11px]">
						Showing first items of {detail.length.toLocaleString()} total entries.
					</p>
				{/if}
			{/if}
		</div>
	</aside>
{/if}
