<script lang="ts">
	import { tick } from 'svelte';
	import { AlertCircle, KeyRound, Plus, X } from 'lucide-svelte';
	import { focusTrap } from '$lib/actions/focusTrap';
	import { CreateRedisKey } from '$lib/bindings/rollingthunder/internal/db/service';
	import { createServiceError } from '$lib/errors/service';
	import { addConsoleLog } from '$lib/stores/status.svelte';

	interface Props {
		open: boolean;
		connectionId: string;
		schema: string;
		onClose: () => void;
		onCreated: (keyName: string) => void;
	}

	let { open, connectionId, schema, onClose, onCreated }: Props = $props();

	const keyTypes = [
		{ id: 'string', label: 'String' },
		{ id: 'hash', label: 'Hash' },
		{ id: 'list', label: 'List' },
		{ id: 'set', label: 'Set' },
		{ id: 'zset', label: 'ZSet' },
		{ id: 'stream', label: 'Stream' }
	] as const;

	let keyName = $state('');
	let keyType = $state<(typeof keyTypes)[number]['id']>('string');
	let ttlSeconds = $state('');
	let stringValue = $state('');
	let fieldName = $state('field');
	let fieldValue = $state('');
	let score = $state('1');
	let saving = $state(false);
	let error = $state('');
	let keyInput = $state<HTMLInputElement | null>(null);

	$effect(() => {
		if (open) {
			error = '';
			void tick().then(() => keyInput?.focus());
		}
	});

	function handleKeydown(event: KeyboardEvent) {
		if (open && event.key === 'Escape') onClose();
	}

	async function submit() {
		if (!keyName.trim() || saving) return;
		saving = true;
		error = '';
		try {
			const ttl = ttlSeconds.trim() ? Number(ttlSeconds) : 0;
			const res = await CreateRedisKey(connectionId, schema || 'db0', {
				key: keyName.trim(),
				type: keyType,
				ttlSeconds: Number.isFinite(ttl) && ttl > 0 ? ttl : 0,
				stringValue: keyType === 'string' ? stringValue : '',
				hashEntries: keyType === 'hash' ? [{ field: fieldName.trim(), value: fieldValue }] : [],
				listValues: keyType === 'list' ? [fieldValue] : [],
				setMembers: keyType === 'set' ? [fieldValue] : [],
				zsetEntries: keyType === 'zset' ? [{ member: fieldValue, score: Number(score) || 0 }] : [],
				streamFields: keyType === 'stream' ? [{ field: fieldName.trim(), value: fieldValue }] : []
			});
			if (res.errors?.length || !res.data) {
				throw createServiceError(res.errors?.[0], 'Could not create Redis key');
			}
			const createdKey = res.data.key;
			addConsoleLog(`Created Redis ${keyType} key "${createdKey}"`, 'info');
			keyName = '';
			stringValue = '';
			fieldValue = '';
			ttlSeconds = '';
			onCreated(createdKey);
			onClose();
		} catch (e: any) {
			error = e?.message || 'Could not create Redis key';
		} finally {
			saving = false;
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div class="fixed inset-0 z-[140] flex items-center justify-center p-5">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={onClose}
			aria-label="Close new Redis key dialog"
		></button>
		<div
			use:focusTrap
			class="rt-popover relative flex w-full max-w-[480px] flex-col overflow-hidden rounded-lg"
			role="dialog"
			aria-modal="true"
			aria-labelledby="new-redis-key-title"
		>
			<header class="flex h-12 shrink-0 items-center justify-between border-b px-4">
				<div class="flex items-center gap-2">
					<KeyRound class="text-primary h-4 w-4" />
					<h2 id="new-redis-key-title" class="text-[13.5px] font-bold">New Redis key</h2>
				</div>
				<button
					type="button"
					class="rt-toolbar-button h-7 w-7 cursor-pointer"
					onclick={onClose}
					aria-label="Close"
				>
					<X class="h-4 w-4" />
				</button>
			</header>

			<div class="space-y-3.5 p-4">
				{#if error}
					<div
						role="alert"
						class="border-danger-border bg-danger-soft text-danger-foreground flex items-center gap-2 rounded-md border px-3 py-2 text-[12px]"
					>
						<AlertCircle class="h-4 w-4 shrink-0" />
						<span>{error}</span>
					</div>
				{/if}

				<div>
					<span class="text-muted-foreground mb-1.5 block text-[11px] font-semibold">Data type</span
					>
					<div
						class="grid grid-cols-6 gap-1 rounded-md border bg-[var(--surface-sunken)] p-1"
						role="group"
						aria-label="Redis data type"
					>
						{#each keyTypes as item (item.id)}
							<button
								type="button"
								class="h-7 cursor-pointer rounded text-[11px] font-medium transition-colors {keyType ===
								item.id
									? 'text-foreground bg-[var(--surface-raised)] font-semibold'
									: 'text-muted-foreground hover:text-foreground'}"
								aria-pressed={keyType === item.id}
								onclick={() => (keyType = item.id)}
							>
								{item.label}
							</button>
						{/each}
					</div>
				</div>

				<div class="grid grid-cols-[minmax(0,1fr)_110px] gap-2">
					<div>
						<label
							for="rt-new-redis-key"
							class="text-muted-foreground mb-1 block text-[11px] font-semibold"
						>
							Key name
						</label>
						<input
							id="rt-new-redis-key"
							bind:this={keyInput}
							type="text"
							class="rt-input h-8 w-full font-mono text-[12px]"
							placeholder="e.g. session:1042"
							bind:value={keyName}
						/>
					</div>
					<div>
						<label
							for="rt-new-redis-ttl"
							class="text-muted-foreground mb-1 block text-[11px] font-semibold"
						>
							TTL (sec)
						</label>
						<input
							id="rt-new-redis-ttl"
							type="number"
							min="0"
							class="rt-input h-8 w-full font-mono text-[12px]"
							placeholder="Optional"
							bind:value={ttlSeconds}
						/>
					</div>
				</div>

				{#if keyType === 'string'}
					<div>
						<label
							for="rt-new-redis-string"
							class="text-muted-foreground mb-1 block text-[11px] font-semibold"
						>
							Value
						</label>
						<textarea
							id="rt-new-redis-string"
							rows="4"
							class="rt-input w-full p-2 font-mono text-[12px]"
							placeholder="String or JSON payload"
							bind:value={stringValue}
						></textarea>
					</div>
				{:else if keyType === 'hash' || keyType === 'stream'}
					<div class="grid grid-cols-2 gap-2">
						<div>
							<label
								for="rt-new-redis-field"
								class="text-muted-foreground mb-1 block text-[11px] font-semibold"
							>
								Initial field
							</label>
							<input
								id="rt-new-redis-field"
								type="text"
								class="rt-input h-8 w-full font-mono text-[12px]"
								bind:value={fieldName}
							/>
						</div>
						<div>
							<label
								for="rt-new-redis-val"
								class="text-muted-foreground mb-1 block text-[11px] font-semibold"
							>
								Value
							</label>
							<input
								id="rt-new-redis-val"
								type="text"
								class="rt-input h-8 w-full font-mono text-[12px]"
								bind:value={fieldValue}
							/>
						</div>
					</div>
				{:else if keyType === 'zset'}
					<div class="grid grid-cols-[100px_minmax(0,1fr)] gap-2">
						<div>
							<label
								for="rt-new-redis-score"
								class="text-muted-foreground mb-1 block text-[11px] font-semibold"
							>
								Score
							</label>
							<input
								id="rt-new-redis-score"
								type="number"
								step="any"
								class="rt-input h-8 w-full font-mono text-[12px]"
								bind:value={score}
							/>
						</div>
						<div>
							<label
								for="rt-new-redis-member"
								class="text-muted-foreground mb-1 block text-[11px] font-semibold"
							>
								Initial member
							</label>
							<input
								id="rt-new-redis-member"
								type="text"
								class="rt-input h-8 w-full font-mono text-[12px]"
								bind:value={fieldValue}
							/>
						</div>
					</div>
				{:else}
					<div>
						<label
							for="rt-new-redis-item"
							class="text-muted-foreground mb-1 block text-[11px] font-semibold"
						>
							Initial {keyType === 'list' ? 'item' : 'member'}
						</label>
						<input
							id="rt-new-redis-item"
							type="text"
							class="rt-input h-8 w-full font-mono text-[12px]"
							bind:value={fieldValue}
						/>
					</div>
				{/if}
			</div>

			<footer
				class="flex items-center justify-end gap-2 border-t bg-[var(--surface-sunken)] px-4 py-2.5"
			>
				<button
					type="button"
					class="rt-toolbar-button border-border h-8 cursor-pointer border px-3 text-[12px] font-medium"
					onclick={onClose}
				>
					Cancel
				</button>
				<button
					type="button"
					class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
					onclick={submit}
					disabled={saving || !keyName.trim()}
				>
					<Plus class="h-3.5 w-3.5" />
					{saving ? 'Creating…' : 'Create key'}
				</button>
			</footer>
		</div>
	</div>
{/if}
