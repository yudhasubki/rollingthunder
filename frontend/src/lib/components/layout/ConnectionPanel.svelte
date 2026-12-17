<script lang="ts">
	import { Plus, Unplug } from 'lucide-svelte';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import {
		connectionState,
		refreshConnections,
		switchToConnection,
		removeConnection
	} from '$lib/stores/connectionStore.svelte';
	import { goto } from '$app/navigation';
	import { getContextMenuPosition } from '$lib/utils/contextMenu';
	import { fly } from 'svelte/transition';
	import { connectionEnvironmentOption, providerOption } from '$lib/config/application';

	// Refresh on mount
	$effect(() => {
		refreshConnections();
	});

	// Context menu state
	let showContextMenu = $state(false);
	let contextMenuPos = $state({ x: 0, y: 0 });
	let contextMenuConnId = $state<string | null>(null);
	const contextMenuConnection = $derived(
		connectionState.connections.find((connection) => connection.id === contextMenuConnId) ?? null
	);
	const showRail = $derived(connectionState.connections.length > 1);

	async function handleSwitch(id: string) {
		const success = await switchToConnection(id);
		if (success) {
			window.dispatchEvent(new CustomEvent('connection-switched'));
		}
	}

	function handleNewConnection() {
		window.dispatchEvent(new CustomEvent('open-connection-manager'));
	}

	function handleContextMenu(e: MouseEvent, connId: string) {
		e.preventDefault();
		contextMenuPos = getContextMenuPosition(e, 236, 132);
		contextMenuConnId = connId;
		showContextMenu = true;
	}

	function closeContextMenu() {
		showContextMenu = false;
		contextMenuConnId = null;
	}

	async function handleDisconnect() {
		if (contextMenuConnId) {
			const success = await removeConnection(contextMenuConnId);
			closeContextMenu();

			if (success && connectionState.connections.length === 0) {
				goto('/');
			}
		}
	}

	function connectionEndpoint(connection: (typeof connectionState.connections)[number]): string {
		if (connection.driver === 'sqlite') return connection.database;
		return `${connection.database} · ${connection.host}${connection.sshTunnel ? ' · SSH' : ''}`;
	}
</script>

{#if showRail}
	<aside
		class="flex h-full w-[52px] shrink-0 flex-col items-center border-r bg-[var(--rail)] py-2.5"
		aria-label="Active connections"
	>
		<div class="flex w-full flex-1 flex-col items-center gap-1.5 overflow-auto px-1.5">
			{#each connectionState.connections as conn (conn.id)}
				{@const env = connectionEnvironmentOption(conn.environment)}
				<button
					type="button"
					class="group relative flex h-10 w-10 shrink-0 cursor-pointer items-center justify-center rounded-lg border transition-colors {conn.isActive
						? 'border-border bg-[var(--surface-raised)] shadow-sm'
						: 'hover:border-border border-transparent hover:bg-[var(--surface-hover)]'}"
					onclick={() => handleSwitch(conn.id)}
					oncontextmenu={(e) => handleContextMenu(e, conn.id)}
					title="{conn.name || conn.database} · {providerOption(conn.driver)
						.name} · {connectionEndpoint(conn)}"
					aria-label="Switch to {conn.name || conn.database}"
				>
					<DatabaseIcon driver={conn.driver} class="h-5 w-5" />
					<span
						class="ring-background absolute right-1 bottom-1 h-2 w-2 rounded-full ring-2 {env.dotClass}"
						aria-hidden="true"
					></span>
					{#if conn.isActive}
						<span
							class="bg-primary absolute top-1/2 -left-[6px] h-5 w-[3px] -translate-y-1/2 rounded-r"
							aria-hidden="true"
						></span>
					{/if}
					<span
						class="rt-popover text-popover-foreground pointer-events-none absolute left-full z-50 ml-2 hidden rounded-md px-2.5 py-1.5 text-[11px] font-medium whitespace-nowrap group-hover:block"
					>
						{conn.name || conn.database}
					</span>
				</button>
			{/each}
		</div>

		<div class="mt-2 flex w-10 flex-col items-center gap-1.5 border-t pt-2">
			<button
				type="button"
				class="rt-toolbar-button !border-border h-9 w-9 cursor-pointer border-dashed"
				onclick={handleNewConnection}
				title="New connection"
				aria-label="New connection"
			>
				<Plus class="h-4 w-4" />
			</button>
		</div>

		<!-- Right-click Context Menu -->
		{#if showContextMenu && contextMenuConnection}
			<button
				type="button"
				class="fixed inset-0 z-40 cursor-default"
				onclick={closeContextMenu}
				aria-label="Close menu"
			></button>
			<div
				class="rt-context-menu fixed z-50"
				style="left: {contextMenuPos.x}px; top: {contextMenuPos.y}px;"
				transition:fly={{ duration: 100, y: -5 }}
				role="menu"
				data-context-menu="connection"
			>
				<div class="rt-context-header">
					<span class="rt-context-header-icon">
						<DatabaseIcon driver={contextMenuConnection.driver} class="h-4 w-4" />
					</span>
					<span class="min-w-0">
						<span class="rt-context-title"
							>{contextMenuConnection.name || contextMenuConnection.database}</span
						>
						<span class="rt-context-meta"
							>{providerOption(contextMenuConnection.driver).name} · {connectionEndpoint(
								contextMenuConnection
							)}</span
						>
					</span>
				</div>
				<button
					type="button"
					class="rt-context-item rt-context-item--danger"
					onclick={handleDisconnect}
					role="menuitem"
				>
					<span class="rt-context-item-icon">
						<Unplug class="h-3.5 w-3.5" />
					</span>
					<span>
						<span class="rt-context-label">Disconnect</span>
						<span class="rt-context-meta">Close this database session</span>
					</span>
				</button>
			</div>
		{/if}
	</aside>
{/if}
