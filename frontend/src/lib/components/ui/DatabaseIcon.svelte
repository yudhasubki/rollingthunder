<script lang="ts">
	import { Database } from 'lucide-svelte';

	interface Props {
		driver?: string | null;
		class?: string;
		framed?: boolean;
		frameClass?: string;
	}

	let {
		driver = '',
		class: iconClass = 'h-4 w-4',
		framed = false,
		frameClass = 'h-8 w-8 rounded-md'
	}: Props = $props();

	const normalized = $derived.by(() => {
		const raw = String(driver || '')
			.trim()
			.toLowerCase();
		if (raw.includes('postgres') || raw === 'pg') return 'postgres';
		if (raw.includes('mysql') || raw.includes('maria')) return 'mysql';
		if (raw.includes('sqlite')) return 'sqlite';
		if (raw.includes('oracle')) return 'oracle';
		if (raw.includes('sqlserver') || raw.includes('mssql') || raw.includes('sql server')) {
			return 'sqlserver';
		}
		if (raw.includes('redis') || raw.includes('valkey')) return 'redis';
		if (raw.includes('mongo')) return 'mongodb';
		if (raw.includes('dynamo')) return 'dynamodb';
		return null;
	});

	const iconSrc = $derived(normalized ? `/icons/db/${normalized}.svg` : null);
</script>

{#snippet glyph()}
	{#if iconSrc}
		<img
			src={iconSrc}
			alt=""
			class="{iconClass} shrink-0 object-contain select-none"
			draggable="false"
			aria-hidden="true"
		/>
	{:else}
		<Database class="text-muted-foreground {iconClass} shrink-0" aria-hidden="true" />
	{/if}
{/snippet}

{#if framed}
	<span
		class="border-border/80 inline-flex shrink-0 items-center justify-center border bg-[var(--surface-sunken)] {frameClass}"
	>
		{@render glyph()}
	</span>
{:else}
	{@render glyph()}
{/if}
