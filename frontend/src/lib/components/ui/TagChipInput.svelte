<script lang="ts">
	import { Plus, X } from 'lucide-svelte';

	interface Props {
		id?: string;
		tags: string[];
		suggestions?: string[];
		placeholder?: string;
		disabled?: boolean;
		onChange: (tags: string[]) => void;
	}

	let {
		id,
		tags,
		suggestions = [],
		placeholder = 'Add tag and press Enter…',
		disabled = false,
		onChange
	}: Props = $props();

	let draft = $state('');
	let focused = $state(false);
	let rootEl = $state<HTMLDivElement | null>(null);
	let inputEl = $state<HTMLInputElement | null>(null);

	const normalizedSelected = $derived(new Set(tags.map((t) => t.toLowerCase())));

	const availableSuggestions = $derived.by(() => {
		const seen = new Set<string>();
		const needle = draft.trim().toLowerCase();
		const out: string[] = [];
		for (const raw of suggestions) {
			const clean = raw.trim();
			if (!clean) continue;
			const lower = clean.toLowerCase();
			if (normalizedSelected.has(lower) || seen.has(lower)) continue;
			if (needle && !lower.includes(needle)) continue;
			seen.add(lower);
			out.push(clean);
		}
		return out.sort((a, b) => a.localeCompare(b)).slice(0, 8);
	});

	function addTag(raw: string) {
		const parts = raw
			.split(',')
			.map((part) => part.trim())
			.filter(Boolean);
		if (parts.length === 0) return;

		const next = [...tags];
		const existing = new Set(next.map((t) => t.toLowerCase()));
		for (const part of parts) {
			const lower = part.toLowerCase();
			if (!existing.has(lower)) {
				existing.add(lower);
				next.push(part);
			}
		}
		onChange(next);
		draft = '';
	}

	function removeTag(tag: string) {
		onChange(tags.filter((item) => item !== tag));
	}

	function handleKeydown(event: KeyboardEvent) {
		if (disabled) return;
		if (event.key === 'Enter' || event.key === ',') {
			if (draft.trim()) {
				event.preventDefault();
				addTag(draft);
			} else if (event.key === ',') {
				event.preventDefault();
			}
		} else if (event.key === 'Backspace' && !draft && tags.length > 0) {
			onChange(tags.slice(0, -1));
		} else if (event.key === 'Escape' && focused) {
			event.stopPropagation();
			focused = false;
			inputEl?.blur();
		}
	}

	function handleFocusOut(event: FocusEvent) {
		const nextTarget = event.relatedTarget as Node | null;
		if (rootEl && nextTarget && rootEl.contains(nextTarget)) return;
		if (draft.trim()) {
			addTag(draft);
		}
		focused = false;
	}
</script>

<div bind:this={rootEl} class="relative" onfocusout={handleFocusOut}>
	<div
		class="rt-input flex min-h-8 w-full flex-wrap items-center gap-1 px-2 py-1 text-[12.5px] {focused
			? 'border-primary bg-[var(--surface-raised)]'
			: ''}"
	>
		{#each tags as tag (tag)}
			<span
				class="bg-muted text-foreground inline-flex h-5 items-center gap-1 rounded px-1.5 font-mono text-[11px] font-medium"
			>
				<span>{tag}</span>
				{#if !disabled}
					<button
						type="button"
						class="text-muted-foreground hover:text-foreground inline-flex h-3.5 w-3.5 cursor-pointer items-center justify-center rounded-xs"
						onclick={() => removeTag(tag)}
						aria-label="Remove tag {tag}"
					>
						<X class="h-2.5 w-2.5" aria-hidden="true" />
					</button>
				{/if}
			</span>
		{/each}
		<input
			bind:this={inputEl}
			{id}
			type="text"
			class="text-foreground placeholder:text-muted-foreground/75 h-5 min-w-[120px] flex-1 border-0 bg-transparent px-1 text-[12.5px] outline-none"
			placeholder={tags.length === 0 ? placeholder : 'Add tag…'}
			{disabled}
			bind:value={draft}
			onfocus={() => (focused = true)}
			onkeydown={handleKeydown}
		/>
	</div>

	{#if !disabled && availableSuggestions.length > 0}
		<div class="mt-2 flex flex-wrap items-center gap-1">
			<span class="text-muted-foreground mr-0.5 text-[11px]">Existing:</span>
			{#each availableSuggestions as suggestion (suggestion)}
				<button
					type="button"
					class="bg-muted text-muted-foreground hover:text-foreground inline-flex h-5 cursor-pointer items-center gap-1 rounded px-1.5 font-mono text-[11px] font-medium transition-colors hover:bg-[var(--surface-hover)]"
					onmousedown={(e) => {
						e.preventDefault();
						addTag(suggestion);
					}}
				>
					<Plus class="h-2.5 w-2.5" aria-hidden="true" />
					<span>{suggestion}</span>
				</button>
			{/each}
		</div>
	{/if}
</div>
