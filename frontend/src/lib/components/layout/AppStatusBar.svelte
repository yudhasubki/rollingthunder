<script lang="ts">
	import { onMount } from 'svelte';
	import { getSegments, getLevel, getDatabaseInfo } from '$lib/stores/status.svelte';
	import { getStagedChanges, hasChanges } from '$lib/stores/staged.svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { GetAppVersion } from '$lib/bindings/rollingthunder/internal/db/service';
	import { hasBackendMethod } from '$lib/wails/backendCompatibility';
	import { displayVersion } from '$lib/update/notification';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import {
		CircleCheck,
		CircleAlert,
		CircleX,
		Database,
		Info,
		Network,
		RefreshCw
	} from 'lucide-svelte';

	const segments = $derived(getSegments());
	const level = $derived(getLevel());
	const dbInfo = $derived(getDatabaseInfo());
	const changes = $derived(hasChanges(tabsStore.activeTabId));
	const staged = $derived(tabsStore.activeTabId ? getStagedChanges(tabsStore.activeTabId) : null);
	let appVersion = $state('');

	onMount(() => {
		if (!hasBackendMethod('GetAppVersion')) return;
		void GetAppVersion()
			.then((response) => {
				if (!response.errors?.length && response.data) {
					appVersion = response.data;
				}
			})
			.catch(() => {});
	});

	function checkForUpdatesManually() {
		window.dispatchEvent(new CustomEvent('check-for-updates'));
	}

	const statusColor = $derived(
		level === 'error'
			? 'text-danger'
			: level === 'warn'
				? 'text-warning'
				: level === 'success'
					? 'text-success'
					: 'text-info'
	);

	const changeCount = $derived(
		(staged?.data.added.length || 0) +
			(staged?.data.updated.length || 0) +
			(staged?.data.deleted.length || 0)
	);
</script>

<footer
	class="flex h-7 shrink-0 items-center justify-between border-t bg-[var(--surface-raised)] px-3 text-[11px]"
	role="status"
	aria-live="polite"
	aria-atomic="true"
>
	<div class="flex items-center gap-2">
		{#if level === 'error'}
			<CircleX class="h-3 w-3 {statusColor}" />
		{:else if level === 'warn'}
			<CircleAlert class="h-3 w-3 {statusColor}" />
		{:else if level === 'success'}
			<CircleCheck class="h-3 w-3 {statusColor}" />
		{:else}
			<Info class="h-3 w-3 {statusColor}" />
		{/if}
		<span class="text-muted-foreground">
			{#if segments.length > 0}
				{segments.join(' • ')}
			{:else}
				Ready
			{/if}
		</span>
	</div>

	<div class="text-muted-foreground flex items-center gap-3">
		{#if changes}
			<span class="bg-warning-soft text-warning-foreground rounded px-1.5 py-0.5 font-semibold">
				{changeCount} pending changes
			</span>
		{/if}

		{#if connectionStore.activeConnection?.sshTunnel}
			<span
				class="bg-info-soft text-info-foreground inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-semibold"
				title="Active database session is routed over an SSH tunnel"
			>
				<Network class="h-2.5 w-2.5" aria-hidden="true" />
				SSH
			</span>
		{/if}

		{#if dbInfo}
			<div class="flex items-center gap-1">
				<DatabaseIcon
					driver={connectionStore.activeConnection?.driver || dbInfo.engine}
					class="h-3 w-3"
				/>
				<span class="font-semibold">{dbInfo.engine || 'Unknown'}</span>
			</div>
			<span class="h-3 border-l"></span>
			<span>{dbInfo.database || 'db'}</span>
		{/if}

		{#if appVersion}
			<span class="h-3 border-l"></span>
			<button
				type="button"
				class="hover:text-foreground inline-flex cursor-pointer items-center gap-1 font-mono text-[11px] transition-colors"
				onclick={checkForUpdatesManually}
				title="Check for updates"
				aria-label={`Rolling Thunder ${displayVersion(appVersion)} - Check for updates`}
			>
				<RefreshCw class="h-2.5 w-2.5" aria-hidden="true" />
				{displayVersion(appVersion)}
			</button>
		{/if}
	</div>
</footer>
