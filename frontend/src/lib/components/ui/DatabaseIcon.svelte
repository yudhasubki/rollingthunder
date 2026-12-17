<script lang="ts">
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
		return 'generic';
	});

	const colorVar = $derived.by(() => {
		switch (normalized) {
			case 'postgres':
				return 'var(--db-postgres)';
			case 'mysql':
				return 'var(--db-mysql)';
			case 'sqlite':
				return 'var(--db-sqlite)';
			case 'oracle':
				return 'var(--db-oracle)';
			case 'sqlserver':
				return 'var(--db-sqlserver)';
			default:
				return 'var(--muted-foreground)';
		}
	});

	const softVar = $derived.by(() => {
		switch (normalized) {
			case 'postgres':
				return 'var(--db-postgres-soft)';
			case 'mysql':
				return 'var(--db-mysql-soft)';
			case 'sqlite':
				return 'var(--db-sqlite-soft)';
			case 'oracle':
				return 'var(--db-oracle-soft)';
			case 'sqlserver':
				return 'var(--db-sqlserver-soft)';
			default:
				return 'var(--surface-sunken)';
		}
	});
</script>

{#snippet glyph()}
	{#if normalized === 'postgres'}
		<!-- PostgreSQL elephant silhouette -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<path
				d="M17.3 4.2c-1.4-.5-2.9-.2-4.1.6-.9-.3-1.9-.3-2.9 0-1.2-.8-2.7-1.1-4.1-.6C4.1 5 3 7.3 3.4 9.9c.3 2 1.3 4.2 2.9 5.5.4.3.7.2.9-.1.2-.3.1-.8-.2-1.1-1-1-1.7-2.6-1.9-4.1-.2-1.6.4-3.3 1.7-3.8.9-.3 1.9 0 2.7.7.4.3.9.4 1.3.2.8-.3 1.7-.3 2.5 0 .5.2 1 .1 1.3-.2.8-.7 1.8-1 2.7-.7 1.3.5 1.9 2.2 1.7 3.8-.3 2-1.2 4.1-2.5 5.1-.5.4-.9.2-1-.4l-.4-2.8c-.1-.8-.8-1.4-1.6-1.4h-.8c-.8 0-1.4.6-1.5 1.4l-.4 3.5c-.2 1.5-.9 2.6-2 3.2-.5.3-.7.9-.4 1.4.3.5.9.7 1.4.4 1.7-.9 2.8-2.6 3.1-4.8l.3-2.5h.4l.4 2.7c.2 1.6 1.5 2.7 3 2.5.9-.1 1.7-.6 2.3-1.2 1.8-1.6 3-4.2 3.3-6.7.4-2.6-.7-4.9-2.8-5.7Z"
				fill="currentColor"
			/>
			<circle cx="9.6" cy="9.5" r="1" fill="currentColor" />
			<circle cx="14.4" cy="9.5" r="1" fill="currentColor" />
		</svg>
	{:else if normalized === 'mysql'}
		<!-- MySQL leaping dolphin silhouette -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<path
				d="M19.8 18.8c-1.1-.4-2.2-.9-3.1-1.7-.3-.3-.3-.8 0-1.1.4-.4.9-.9 1.1-1.5.5-1.4.1-3-.9-4.1-.4-.5-.9-.9-1.4-1.3.3-.9.3-1.9-.1-2.7-.2-.4-.7-.5-1-.2-.6.5-1.1 1.2-1.5 1.9-1.5-.4-3.2-.2-4.6.5-2.1 1-3.6 3-4.1 5.3-.3 1.4-.2 2.9.3 4.2.1.3.5.5.8.3.4-.2.6-.6.5-1-.3-1-.3-2.1 0-3.1.4-1.5 1.4-2.8 2.8-3.4 1.4-.6 3-.6 4.4.1 1.5.7 2.6 2 2.9 3.6.1.5 0 1-.2 1.4-.3.5-.8.8-1.4.9-.5.1-.8.6-.7 1.1.1.4.4.7.8.7 1 .1 2-.1 2.9-.5.8.6 1.7 1.1 2.7 1.4.5.2 1-.1 1.1-.6.1-.5-.1-1-.6-1.2Z"
				fill="currentColor"
			/>
			<circle cx="10.4" cy="11.2" r="0.95" fill="currentColor" />
		</svg>
	{:else if normalized === 'sqlite'}
		<!-- SQLite cylinder + feather quill -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<path
				d="M10.5 4C6.9 4 4 5.3 4 7v10c0 1.7 2.9 3 6.5 3 1.3 0 2.5-.2 3.5-.5v-1.8c-.9.3-2.1.5-3.5.5-2.7 0-4.7-.9-4.7-1.7v-2.4c1.2.7 2.9 1.1 4.7 1.1.8 0 1.5-.1 2.2-.2l.8-1.7c-.9.2-1.9.3-3 .3-2.7 0-4.7-.9-4.7-1.7V9.5c1.2.7 2.9 1.1 4.7 1.1 1.5 0 2.9-.3 4-.8l.9-1.9C14.6 5.6 12.8 4 10.5 4Zm0 1.8c2.4 0 4.2.7 4.6 1.3-.4.6-2.2 1.3-4.6 1.3S6.3 7.7 5.8 7.1c.5-.6 2.3-1.3 4.7-1.3Z"
				fill="currentColor"
			/>
			<path
				d="M20.4 4.2c-2.6.5-4.9 2.3-6.2 4.8l-1.9 3.8 1.5.7-1.6 4.7c-.1.4.1.8.5.9.4.1.8-.1.9-.5l1.6-4.4 1.3.5c2.2-1.8 3.9-4.7 4.4-8.1.1-.8.1-1.6-.1-2.2-.1-.2-.2-.3-.4-.2Z"
				fill="currentColor"
			/>
		</svg>
	{:else if normalized === 'oracle'}
		<!-- Oracle stadium capsule mark -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<rect
				x="2.5"
				y="6.75"
				width="19"
				height="10.5"
				rx="5.25"
				stroke="currentColor"
				stroke-width="3"
			/>
		</svg>
	{:else if normalized === 'sqlserver'}
		<!-- SQL Server stacked database + grid mark -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<ellipse cx="10.5" cy="6.2" rx="6.5" ry="2.4" stroke="currentColor" stroke-width="1.8" />
			<path
				d="M4 6.2v5.1c0 1.3 2.9 2.4 6.5 2.4.7 0 1.4 0 2-.1M4 11.3v5.1c0 1.3 2.9 2.4 6.5 2.4.7 0 1.4 0 2-.1M17 6.2v4.3"
				stroke="currentColor"
				stroke-width="1.8"
				stroke-linecap="round"
			/>
			<rect x="13.5" y="12.5" width="3.2" height="3.2" rx="0.5" fill="currentColor" />
			<rect x="17.6" y="12.5" width="3.2" height="3.2" rx="0.5" fill="currentColor" />
			<rect x="13.5" y="16.6" width="3.2" height="3.2" rx="0.5" fill="currentColor" />
			<rect x="17.6" y="16.6" width="3.2" height="3.2" rx="0.5" fill="currentColor" />
		</svg>
	{:else}
		<!-- Generic database cylinder -->
		<svg
			viewBox="0 0 24 24"
			fill="none"
			class={iconClass}
			style={`color: ${colorVar};`}
			aria-hidden="true"
		>
			<ellipse cx="12" cy="6" rx="7" ry="2.5" stroke="currentColor" stroke-width="1.8" />
			<path
				d="M5 6v6c0 1.4 3.1 2.5 7 2.5s7-1.1 7-2.5V6M5 12v6c0 1.4 3.1 2.5 7 2.5s7-1.1 7-2.5v-6"
				stroke="currentColor"
				stroke-width="1.8"
			/>
		</svg>
	{/if}
{/snippet}

{#if framed}
	<span
		class="border-border/70 inline-flex shrink-0 items-center justify-center border {frameClass}"
		style={`background: ${softVar};`}
	>
		{@render glyph()}
	</span>
{:else}
	{@render glyph()}
{/if}
