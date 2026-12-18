<script lang="ts">
	import { Check, ChevronDown, Folder, Plus, X } from 'lucide-svelte';

	interface Props {
		id?: string;
		value: string;
		folders: string[];
		placeholder?: string;
		disabled?: boolean;
		onChange: (value: string) => void;
	}

	let {
		id,
		value,
		folders,
		placeholder = 'Select or create folder…',
		disabled = false,
		onChange
	}: Props = $props();

	let open = $state(false);
	let query = $state('');
	let activeIndex = $state(0);
	let rootEl = $state<HTMLDivElement | null>(null);
	let inputEl = $state<HTMLInputElement | null>(null);

	$effect(() => {
		if (!open) {
			query = value;
		}
	});

	const uniqueFolders = $derived.by(() => {
		const seen = new Map<string, string>();
		for (const raw of folders) {
			const trimmed = raw.trim();
			if (!trimmed) continue;
			const key = trimmed.toLowerCase();
			if (!seen.has(key)) seen.set(key, trimmed);
		}
		return Array.from(seen.values()).sort((a, b) => a.localeCompare(b));
	});

	const trimmedQuery = $derived(query.trim());

	const filteredFolders = $derived.by(() => {
		if (!trimmedQuery) return uniqueFolders;
		const needle = trimmedQuery.toLowerCase();
		return uniqueFolders.filter((item) => item.toLowerCase().includes(needle));
	});

	const exactMatch = $derived(
		uniqueFolders.find((item) => item.toLowerCase() === trimmedQuery.toLowerCase()) ?? null
	);

	const canCreate = $derived(Boolean(trimmedQuery) && !exactMatch);

	type MenuOption =
		| { kind: 'folder'; label: string }
		| { kind: 'create'; label: string }
		| { kind: 'clear'; label: string };

	const menuOptions = $derived.by<MenuOption[]>(() => {
		const list: MenuOption[] = filteredFolders.map((label) => ({ kind: 'folder', label }));
		if (canCreate) {
			list.push({ kind: 'create', label: trimmedQuery });
		}
		if (value && !trimmedQuery) {
			list.push({ kind: 'clear', label: 'No folder' });
		}
		return list;
	});

	$effect(() => {
		if (activeIndex >= menuOptions.length) {
			activeIndex = Math.max(0, menuOptions.length - 1);
		}
	});

	function commit(nextValue: string) {
		const trimmed = nextValue.trim();
		const canonical =
			uniqueFolders.find((item) => item.toLowerCase() === trimmed.toLowerCase()) ?? trimmed;
		onChange(canonical);
		query = canonical;
		open = false;
	}

	function selectOption(option: MenuOption) {
		if (option.kind === 'clear') {
			commit('');
		} else {
			commit(option.label);
		}
	}

	function handleKeydown(event: KeyboardEvent) {
		if (disabled) return;
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			if (!open) {
				open = true;
				activeIndex = 0;
			} else if (menuOptions.length > 0) {
				activeIndex = (activeIndex + 1) % menuOptions.length;
			}
		} else if (event.key === 'ArrowUp') {
			event.preventDefault();
			if (!open) {
				open = true;
				activeIndex = Math.max(0, menuOptions.length - 1);
			} else if (menuOptions.length > 0) {
				activeIndex = (activeIndex - 1 + menuOptions.length) % menuOptions.length;
			}
		} else if (event.key === 'Enter' && open) {
			event.preventDefault();
			const picked = menuOptions[activeIndex];
			if (picked) {
				selectOption(picked);
			} else {
				commit(query);
			}
		} else if (event.key === 'Escape' && open) {
			event.preventDefault();
			event.stopPropagation();
			query = value;
			open = false;
		}
	}

	function handleFocusOut(event: FocusEvent) {
		const nextTarget = event.relatedTarget as Node | null;
		if (rootEl && nextTarget && rootEl.contains(nextTarget)) return;
		if (open) {
			commit(query);
		}
	}
</script>

<div bind:this={rootEl} class="relative" onfocusout={handleFocusOut}>
	<div class="relative flex items-center">
		<Folder
			class="text-muted-foreground pointer-events-none absolute left-2.5 h-3.5 w-3.5"
			aria-hidden="true"
		/>
		<input
			bind:this={inputEl}
			{id}
			type="text"
			role="combobox"
			aria-expanded={open}
			aria-autocomplete="list"
			aria-controls={id ? `${id}-listbox` : undefined}
			class="rt-input h-8 w-full pr-12 pl-8 text-[12.5px]"
			{placeholder}
			{disabled}
			bind:value={query}
			onfocus={() => {
				if (!disabled) {
					open = true;
					activeIndex = 0;
				}
			}}
			oninput={() => {
				if (!open) open = true;
				activeIndex = 0;
			}}
			onkeydown={handleKeydown}
		/>
		<div class="absolute right-1.5 flex items-center gap-0.5">
			{#if query && !disabled}
				<button
					type="button"
					class="text-muted-foreground hover:text-foreground flex h-5 w-5 cursor-pointer items-center justify-center rounded hover:bg-[var(--surface-hover)]"
					onclick={() => {
						commit('');
						inputEl?.focus();
					}}
					aria-label="Clear folder"
					title="Clear folder"
				>
					<X class="h-3 w-3" aria-hidden="true" />
				</button>
			{/if}
			<button
				type="button"
				class="text-muted-foreground hover:text-foreground flex h-5 w-5 cursor-pointer items-center justify-center rounded hover:bg-[var(--surface-hover)]"
				onclick={() => {
					if (disabled) return;
					open = !open;
					if (open) inputEl?.focus();
				}}
				{disabled}
				tabindex="-1"
				aria-label="Toggle folder list"
			>
				<ChevronDown
					class="h-3.5 w-3.5 transition-transform {open ? 'rotate-180' : ''}"
					aria-hidden="true"
				/>
			</button>
		</div>
	</div>

	{#if open && !disabled}
		<div
			id={id ? `${id}-listbox` : undefined}
			role="listbox"
			class="rt-popover absolute right-0 left-0 z-50 mt-1 max-h-52 overflow-auto rounded-lg p-1"
		>
			{#if menuOptions.length === 0}
				<div class="text-muted-foreground px-2.5 py-2 text-[11.5px]">
					Type a folder name to create one
				</div>
			{:else}
				{#each menuOptions as option, idx (`${option.kind}:${option.label}`)}
					{@const isHighlighted = idx === activeIndex}
					{@const isSelected =
						option.kind === 'folder' && option.label.toLowerCase() === value.trim().toLowerCase()}
					<button
						type="button"
						role="option"
						aria-selected={isSelected}
						class="flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-left text-[12px] transition-colors {isHighlighted
							? 'text-foreground bg-[var(--surface-hover)]'
							: 'text-foreground hover:bg-[var(--surface-hover)]'}"
						onmousedown={(e) => {
							e.preventDefault();
							selectOption(option);
						}}
						onmouseenter={() => (activeIndex = idx)}
					>
						{#if option.kind === 'create'}
							<Plus class="text-primary h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							<span class="min-w-0 flex-1 truncate">
								Create folder <span class="font-semibold">"{option.label}"</span>
							</span>
						{:else if option.kind === 'clear'}
							<X class="text-muted-foreground h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							<span class="text-muted-foreground min-w-0 flex-1 truncate">No folder (root)</span>
						{:else}
							<Folder class="text-muted-foreground h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							<span class="min-w-0 flex-1 truncate">{option.label}</span>
							{#if isSelected}
								<Check class="text-primary h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							{/if}
						{/if}
					</button>
				{/each}
			{/if}
		</div>
	{/if}
</div>
