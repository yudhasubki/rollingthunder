<script lang="ts">
	import { tick } from 'svelte';
	import { ChevronDown, Check } from 'lucide-svelte';
	import { portal } from '$lib/actions/portal';

	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		options: Option[];
		value: string;
		onChange: (value: string) => void;
		placeholder?: string;
		class?: string;
		disabled?: boolean;
		searchable?: boolean;
		triggerClass?: string;
		searchPlaceholder?: string;
		emptyText?: string;
		id?: string;
	}

	let {
		options,
		value,
		onChange,
		placeholder = 'Select...',
		class: className = '',
		disabled = false,
		searchable = true,
		triggerClass = 'h-8 px-2.5 text-[12px]',
		searchPlaceholder = 'Search...',
		emptyText = 'No results',
		id = undefined
	}: Props = $props();

	let open = $state(false);
	let searchQuery = $state('');
	let highlightedIndex = $state(0);
	let triggerEl = $state<HTMLButtonElement | null>(null);
	let menuEl = $state<HTMLDivElement | null>(null);
	let searchInputElement = $state<HTMLInputElement | null>(null);
	let menuStyle = $state('');

	const displayLabel = $derived(options.find((o) => o.value === value)?.label ?? '');

	const filteredOptions = $derived(
		searchable && searchQuery
			? options.filter((opt) => opt.label.toLowerCase().includes(searchQuery.toLowerCase()))
			: options
	);

	function updatePosition() {
		if (!triggerEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const width = Math.min(Math.max(rect.width, 140), window.innerWidth - 16);
		const left = Math.min(Math.max(8, rect.left), window.innerWidth - width - 8);
		const spaceBelow = window.innerHeight - rect.bottom - 8;
		const spaceAbove = rect.top - 8;
		const openUpward = spaceBelow < 224 && spaceAbove > spaceBelow;

		if (openUpward) {
			const bottom = Math.max(8, window.innerHeight - rect.top + 4);
			menuStyle = `left: ${left}px; bottom: ${bottom}px; width: ${width}px;`;
		} else {
			const top = Math.min(window.innerHeight - 48, rect.bottom + 4);
			menuStyle = `left: ${left}px; top: ${top}px; width: ${width}px;`;
		}
	}

	function openMenu() {
		if (disabled) return;
		updatePosition();
		const selectedIdx = filteredOptions.findIndex((opt) => opt.value === value);
		highlightedIndex = selectedIdx >= 0 ? selectedIdx : 0;
		open = true;
	}

	function closeMenu(returnFocus = false) {
		open = false;
		searchQuery = '';
		if (returnFocus) {
			triggerEl?.focus();
		}
	}

	function toggleMenu() {
		if (open) {
			closeMenu();
		} else {
			openMenu();
		}
	}

	function selectOption(opt: Option) {
		onChange(opt.value);
		closeMenu(true);
	}

	function handleNavigationKey(event: KeyboardEvent) {
		if (!open) {
			if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
				event.preventDefault();
				openMenu();
			}
			return;
		}

		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			closeMenu(true);
			return;
		}
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			if (filteredOptions.length > 0) {
				highlightedIndex = (highlightedIndex + 1) % filteredOptions.length;
			}
			return;
		}
		if (event.key === 'ArrowUp') {
			event.preventDefault();
			if (filteredOptions.length > 0) {
				highlightedIndex = (highlightedIndex - 1 + filteredOptions.length) % filteredOptions.length;
			}
			return;
		}
		if (event.key === 'Enter') {
			const target = filteredOptions[highlightedIndex];
			if (target) {
				event.preventDefault();
				selectOption(target);
			}
		}
	}

	$effect(() => {
		if (!open) return;
		if (searchable) {
			tick().then(() => searchInputElement?.focus());
		}

		function handlePointerDown(event: PointerEvent) {
			const target = event.target as Node | null;
			if (!target) return;
			if (menuEl?.contains(target) || triggerEl?.contains(target)) return;
			closeMenu();
		}

		function handleScroll(event: Event) {
			const target = event.target as Node | null;
			if (target && menuEl?.contains(target)) return;
			updatePosition();
		}

		function handleResize() {
			updatePosition();
		}

		window.addEventListener('pointerdown', handlePointerDown, true);
		window.addEventListener('scroll', handleScroll, true);
		window.addEventListener('resize', handleResize);
		return () => {
			window.removeEventListener('pointerdown', handlePointerDown, true);
			window.removeEventListener('scroll', handleScroll, true);
			window.removeEventListener('resize', handleResize);
		};
	});

	$effect(() => {
		if (highlightedIndex >= filteredOptions.length) {
			highlightedIndex = 0;
		}
	});
</script>

<div class="relative {className}">
	<!-- Trigger Button -->
	<button
		bind:this={triggerEl}
		{id}
		type="button"
		role="combobox"
		aria-expanded={open}
		aria-haspopup="listbox"
		aria-controls={id ? `${id}-listbox` : undefined}
		onclick={toggleMenu}
		onkeydown={handleNavigationKey}
		class="rt-input flex w-full cursor-pointer items-center justify-between gap-2 disabled:cursor-not-allowed disabled:opacity-55 {triggerClass}"
		{disabled}
	>
		<span class="truncate {displayLabel ? '' : 'text-muted-foreground'}">
			{displayLabel || placeholder}
		</span>
		<ChevronDown
			class="text-muted-foreground h-4 w-4 shrink-0 transition-transform {open ? 'rotate-180' : ''}"
		/>
	</button>

	<!-- Dropdown Menu -->
	{#if open}
		<div
			use:portal
			bind:this={menuEl}
			id={id ? `${id}-listbox` : undefined}
			role="listbox"
			class="rt-popover text-popover-foreground fixed z-[140] max-h-56 min-w-[140px] overflow-hidden rounded-md p-1"
			style={menuStyle}
			data-filter-dropdown={id ?? 'options'}
		>
			{#if searchable}
				<div class="p-1">
					<input
						bind:this={searchInputElement}
						bind:value={searchQuery}
						class="rt-input placeholder:text-muted-foreground h-7 w-full px-2 text-[12px]"
						placeholder={searchPlaceholder}
						onkeydown={(event) => {
							event.stopPropagation();
							handleNavigationKey(event);
						}}
					/>
				</div>
			{/if}

			<!-- Options -->
			<div class="max-h-44 overflow-auto">
				{#if filteredOptions.length === 0}
					<div class="text-muted-foreground px-2 py-1.5 text-[12px]">{emptyText}</div>
				{:else}
					{#each filteredOptions as opt, index (opt.value)}
						{@const selected = opt.value === value}
						{@const highlighted = index === highlightedIndex}
						<button
							type="button"
							role="option"
							aria-selected={selected}
							data-selected={selected ? '' : undefined}
							data-highlighted={highlighted ? '' : undefined}
							onmouseenter={() => (highlightedIndex = index)}
							onclick={() => selectOption(opt)}
							class="hover:bg-accent hover:text-accent-foreground data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground data-[selected]:bg-accent flex w-full cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-[12px] outline-none"
						>
							<span class="truncate">{opt.label}</span>
							{#if selected}
								<Check class="text-primary h-3.5 w-3.5 shrink-0" />
							{/if}
						</button>
					{/each}
				{/if}
			</div>
		</div>
	{/if}
</div>
