<script lang="ts">
	import { ChevronDown, Check } from 'lucide-svelte';
	import { portal } from '$lib/actions/portal';

	interface DataType {
		name: string;
		category: string;
		description: string;
	}

	interface Props {
		dataTypes: DataType[];
		value: string;
		onChange: (value: string) => void;
	}

	let { dataTypes, value, onChange }: Props = $props();

	let open = $state(false);
	let triggerEl = $state<HTMLButtonElement | null>(null);
	let menuEl = $state<HTMLDivElement | null>(null);
	let menuStyle = $state('');

	const groupedTypes = $derived.by(() => {
		const groups: Record<string, DataType[]> = {};
		for (const dt of dataTypes) {
			if (!groups[dt.category]) {
				groups[dt.category] = [];
			}
			groups[dt.category].push(dt);
		}
		return groups;
	});

	function updatePosition() {
		if (!triggerEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const width = Math.min(Math.max(rect.width, 160), window.innerWidth - 16);
		const left = Math.min(Math.max(8, rect.left), window.innerWidth - width - 8);
		const spaceBelow = window.innerHeight - rect.bottom - 8;
		const spaceAbove = rect.top - 8;
		const openUpward = spaceBelow < 240 && spaceAbove > spaceBelow;

		if (openUpward) {
			const bottom = Math.max(8, window.innerHeight - rect.top + 4);
			menuStyle = `left: ${left}px; bottom: ${bottom}px; width: ${width}px;`;
		} else {
			const top = Math.min(window.innerHeight - 48, rect.bottom + 4);
			menuStyle = `left: ${left}px; top: ${top}px; width: ${width}px;`;
		}
	}

	function toggleMenu() {
		if (open) {
			open = false;
			return;
		}
		updatePosition();
		open = true;
	}

	function selectType(typeName: string) {
		onChange(typeName);
		open = false;
		triggerEl?.focus();
	}

	$effect(() => {
		if (!open) return;

		function handlePointerDown(event: PointerEvent) {
			const target = event.target as Node | null;
			if (!target) return;
			if (menuEl?.contains(target) || triggerEl?.contains(target)) return;
			open = false;
		}

		function handleKeydown(event: KeyboardEvent) {
			if (event.key === 'Escape') {
				event.preventDefault();
				event.stopPropagation();
				open = false;
				triggerEl?.focus();
			}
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
		window.addEventListener('keydown', handleKeydown, true);
		window.addEventListener('scroll', handleScroll, true);
		window.addEventListener('resize', handleResize);
		return () => {
			window.removeEventListener('pointerdown', handlePointerDown, true);
			window.removeEventListener('keydown', handleKeydown, true);
			window.removeEventListener('scroll', handleScroll, true);
			window.removeEventListener('resize', handleResize);
		};
	});
</script>

<div class="relative">
	<button
		bind:this={triggerEl}
		type="button"
		aria-expanded={open}
		aria-haspopup="listbox"
		onclick={toggleMenu}
		class="rt-input flex h-8 w-full cursor-pointer items-center justify-between px-2 text-[11px]"
	>
		<span class="truncate">{value || 'Select type...'}</span>
		<ChevronDown
			class="text-muted-foreground h-4 w-4 shrink-0 transition-transform {open ? 'rotate-180' : ''}"
		/>
	</button>

	{#if open}
		<div
			use:portal
			bind:this={menuEl}
			role="listbox"
			class="rt-popover text-popover-foreground fixed z-[140] max-h-60 overflow-auto rounded-lg p-1.5"
			style={menuStyle}
		>
			{#each Object.entries(groupedTypes) as [category, types] (category)}
				<div role="group" aria-label={category}>
					<div class="text-muted-foreground px-2 py-1.5 text-[11px] font-semibold">
						{category}
					</div>
					{#each types as dt (dt.name)}
						{@const selected = dt.name === value}
						<button
							type="button"
							role="option"
							aria-selected={selected}
							onclick={() => selectType(dt.name)}
							class="hover:bg-accent hover:text-accent-foreground flex w-full cursor-pointer items-center justify-between rounded-md px-2 py-1.5 text-left text-[12px] outline-none {selected
								? 'bg-accent text-accent-foreground font-medium'
								: ''}"
						>
							<span>{dt.name}</span>
							{#if selected}
								<Check class="h-4 w-4" />
							{/if}
						</button>
					{/each}
				</div>
			{/each}
		</div>
	{/if}
</div>
