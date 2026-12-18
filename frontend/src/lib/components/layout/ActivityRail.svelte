<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Activity,
		Database,
		History,
		Server,
		ShieldCheck,
		Waypoints,
		Wrench
	} from 'lucide-svelte';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import { GetMCPGovernanceState } from '$lib/bindings/rollingthunder/internal/db/service';

	export type RailPanel = 'connections' | 'data' | 'tools' | 'history';

	interface Props {
		activePanel: RailPanel;
		sidebarVisible: boolean;
		onSelectPanel: (panel: RailPanel) => void;
		onOpenMCP: () => void;
		onOpenDiagnostics: () => void;
	}

	let { activePanel, sidebarVisible, onSelectPanel, onOpenMCP, onOpenDiagnostics }: Props =
		$props();

	let mcpPendingApprovals = $state(0);
	const activeConnectionId = $derived(connectionStore.activeConnection?.id ?? null);
	const monitorActive = $derived(tabsStore.activeTab?.kind === 'serverMonitor');

	const navItems: {
		id: RailPanel;
		label: string;
		icon: typeof Server;
		requiresConnection: boolean;
	}[] = [
		{ id: 'connections', label: 'Connections', icon: Server, requiresConnection: false },
		{ id: 'data', label: 'Data explorer', icon: Database, requiresConnection: true },
		{ id: 'tools', label: 'Database tools', icon: Wrench, requiresConnection: true },
		{ id: 'history', label: 'Query history', icon: History, requiresConnection: true }
	];

	async function pollMCPPendingCount() {
		try {
			const res = await GetMCPGovernanceState();
			if (!res.errors?.length && res.data) {
				mcpPendingApprovals = res.data.pendingCount || 0;
			}
		} catch {
			// Ignore when backend is unavailable
		}
	}

	onMount(() => {
		void pollMCPPendingCount();
		const timer = setInterval(() => void pollMCPPendingCount(), 8000);
		return () => clearInterval(timer);
	});

	function openMonitor() {
		if (activeConnectionId) {
			tabsStore.newServerMonitorTab(activeConnectionId);
		}
	}
</script>

<nav
	class="flex h-full w-11 shrink-0 flex-col items-center justify-between border-r bg-[var(--rail)] py-2"
	aria-label="Workspace navigation"
>
	<div class="flex w-full flex-col items-center gap-1 px-1">
		{#each navItems as item (item.id)}
			{@const isDisabled = item.requiresConnection && !activeConnectionId}
			{@const isActive = sidebarVisible && activePanel === item.id && !isDisabled}
			<button
				type="button"
				class="group relative flex h-8 w-8 cursor-pointer items-center justify-center rounded-md transition-colors disabled:opacity-35 {isActive
					? 'text-primary bg-[var(--brand-soft)]'
					: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
				onclick={() => onSelectPanel(item.id)}
				disabled={isDisabled}
				aria-label={item.label}
				aria-pressed={isActive}
				title={item.label}
			>
				{#if isActive}
					<span
						class="bg-primary absolute top-1.5 bottom-1.5 -left-1 w-[2.5px] rounded-r-full"
						aria-hidden="true"
					></span>
				{/if}
				<item.icon class="h-4 w-4" aria-hidden="true" />
			</button>
		{/each}

		<div class="bg-border my-1 h-px w-5"></div>

		<button
			type="button"
			class="group relative flex h-8 w-8 cursor-pointer items-center justify-center rounded-md transition-colors disabled:opacity-35 {monitorActive
				? 'text-primary bg-[var(--brand-soft)]'
				: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
			onclick={openMonitor}
			disabled={!activeConnectionId}
			aria-label="Server monitor"
			aria-pressed={monitorActive}
			title="Live server monitor & charts"
		>
			{#if monitorActive}
				<span
					class="bg-primary absolute top-1.5 bottom-1.5 -left-1 w-[2.5px] rounded-r-full"
					aria-hidden="true"
				></span>
			{/if}
			<Activity class="h-4 w-4" aria-hidden="true" />
		</button>

		<button
			type="button"
			class="text-muted-foreground hover:text-foreground relative flex h-8 w-8 cursor-pointer items-center justify-center rounded-md transition-colors hover:bg-[var(--surface-hover)]"
			onclick={onOpenMCP}
			aria-label="AI MCP governance"
			title="AI MCP Server, policies & approvals"
		>
			<Waypoints class="h-4 w-4" aria-hidden="true" />
			{#if mcpPendingApprovals > 0}
				<span
					class="bg-warning text-on-solid absolute -top-0.5 -right-0.5 inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 font-mono text-[10px] font-bold"
				>
					{mcpPendingApprovals}
				</span>
			{/if}
		</button>
	</div>

	<div class="flex w-full flex-col items-center gap-1 px-1">
		<button
			type="button"
			class="text-muted-foreground hover:text-foreground flex h-8 w-8 cursor-pointer items-center justify-center rounded-md transition-colors hover:bg-[var(--surface-hover)]"
			onclick={onOpenDiagnostics}
			aria-label="Diagnostics and settings"
			title="Privacy & diagnostics"
		>
			<ShieldCheck class="h-4 w-4" aria-hidden="true" />
		</button>
	</div>
</nav>
