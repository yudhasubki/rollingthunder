<script lang="ts">
	import {
		Activity,
		Moon,
		Sun,
		Monitor,
		TerminalSquare,
		ChevronDown,
		Database,
		Plug,
		Plus,
		Settings2,
		Unplug,
		Search,
		HeartPulse,
		RefreshCw,
		ShieldCheck,
		ArchiveRestore,
		AlertTriangle,
		Bot,
		Lock,
		Network,
		Unlock,
		X
	} from 'lucide-svelte';
	import { focusTrap } from '$lib/actions/focusTrap';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import { createDropdownMenu, melt } from '@melt-ui/svelte';
	import { onMount } from 'svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import { fly } from 'svelte/transition';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import {
		CheckConnection,
		GetMCPGovernanceState,
		ReconnectConnection,
		SetConnectionWriteAccess
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { db } from '$lib/bindings/models';
	import { createServiceError } from '$lib/errors/service';
	import { updateStatus } from '$lib/stores/status.svelte';
	import { UI_RUNTIME, connectionEnvironmentOption, providerOption } from '$lib/config/application';
	import { getEngineUIProfile } from '$lib/database/engineProfile';

	interface Props {
		onOpenCommandPalette: () => void;
	}

	let { onOpenCommandPalette }: Props = $props();
	let theme: 'light' | 'dark' | 'system' = $state('system');
	let healthBusy = $state(false);
	let writeGuardOpen = $state(false);
	let writeGuardBusy = $state(false);
	let writeGuardConfirmation = $state('');
	let writeGuardError = $state('');
	let mcpPendingApprovals = $state(0);
	const isMac =
		typeof navigator !== 'undefined' &&
		/mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent);
	const isProduction = $derived(connectionStore.activeConnection?.environment === 'production');
	const activeEngineProfile = $derived(
		getEngineUIProfile(connectionStore.activeConnection?.driver)
	);

	// Create melt-ui dropdown menu for theme
	const {
		elements: { trigger, menu, item },
		states: { open }
	} = createDropdownMenu({
		positioning: {
			placement: 'bottom-end'
		}
	});

	// Create melt-ui dropdown menu for connections
	const {
		elements: { trigger: connTrigger, menu: connMenu, item: connItem },
		states: { open: connOpen }
	} = createDropdownMenu({
		positioning: {
			placement: 'bottom-start'
		}
	});

	onMount(() => {
		const stored = localStorage.getItem('theme');
		if (stored === 'dark' || stored === 'light') {
			theme = stored;
		}
		// Refresh connections on mount
		void connectionStore.refreshConnections();
		void pollMCPPendingCount();
		const healthRefreshTimer = globalThis.setInterval(() => {
			void connectionStore.refreshConnections();
		}, UI_RUNTIME.connectionHealthRefreshMs);
		const mcpPollTimer = globalThis.setInterval(() => {
			void pollMCPPendingCount();
		}, 6000);
		return () => {
			globalThis.clearInterval(healthRefreshTimer);
			globalThis.clearInterval(mcpPollTimer);
		};
	});

	function setTheme(newTheme: 'light' | 'dark' | 'system') {
		theme = newTheme;

		// Update localStorage
		if (newTheme === 'system') {
			localStorage.removeItem('theme');
		} else {
			localStorage.setItem('theme', newTheme);
		}

		// Update DOM
		document.documentElement.classList.remove('light', 'dark');
		if (newTheme === 'dark') {
			document.documentElement.classList.add('dark');
		} else if (newTheme === 'light') {
			document.documentElement.classList.add('light');
		} else {
			// System preference
			if (window.matchMedia('(prefers-color-scheme: dark)').matches) {
				document.documentElement.classList.add('dark');
			}
		}
	}

	async function handleSwitchConnection(id: string) {
		const switched = await connectionStore.switchToConnection(id);
		if (switched) {
			connOpen.set(false);
			window.dispatchEvent(new CustomEvent('connection-switched'));
		}
	}

	async function handleDisconnect(id: string, e: MouseEvent) {
		e.stopPropagation();
		await connectionStore.removeConnection(id);
	}

	function openConnectionManager(startNew = false) {
		connOpen.set(false);
		window.dispatchEvent(new CustomEvent('open-connection-manager', { detail: { startNew } }));
	}

	function openQueryTab() {
		const connectionId = connectionStore.activeConnection?.id;
		if (connectionId) tabsStore.newQueryTab(connectionId);
	}

	function openServerMonitorTab() {
		const connectionId = connectionStore.activeConnection?.id;
		if (connectionId) tabsStore.newServerMonitorTab(connectionId);
	}

	function openCommandPalette() {
		onOpenCommandPalette();
	}

	function openDiagnostics() {
		window.dispatchEvent(new CustomEvent('open-diagnostics'));
	}

	function openMCPGovernance() {
		window.dispatchEvent(new CustomEvent('open-mcp-governance'));
	}

	async function pollMCPPendingCount() {
		try {
			const res = await GetMCPGovernanceState();
			if (!res.errors?.length && res.data) {
				mcpPendingApprovals = res.data.pendingCount || 0;
			}
		} catch {
			// Ignore polling errors when backend is unavailable
		}
	}

	function openDatabaseTools() {
		window.dispatchEvent(new CustomEvent('open-database-tools'));
	}

	function connectionEndpoint(connection: NonNullable<typeof connectionStore.activeConnection>) {
		if (connection.driver === 'sqlite') return connection.database;
		if (connection.driver === 'redis') {
			return `db ${connection.database || '0'} · ${connection.host}`;
		}
		return `${connection.database} · ${connection.host}`;
	}

	function writeConfirmationName(connection: NonNullable<typeof connectionStore.activeConnection>) {
		return connection.name || connection.database;
	}

	function healthColor(state?: string): string {
		switch (state) {
			case 'healthy':
				return 'bg-success';
			case 'degraded':
				return 'bg-danger';
			case 'reconnecting':
				return 'bg-warning';
			default:
				return 'bg-muted-foreground';
		}
	}

	function healthLabel(state?: string): string {
		switch (state) {
			case 'healthy':
				return 'Healthy';
			case 'degraded':
				return 'Needs attention';
			case 'reconnecting':
				return 'Reconnecting';
			default:
				return 'Not checked';
		}
	}

	async function checkActiveConnection() {
		const connection = connectionStore.activeConnection;
		if (!connection || healthBusy) return;
		healthBusy = true;
		try {
			const response = await CheckConnection(connection.id);
			await connectionStore.refreshConnections();
			if (response.errors?.length) {
				updateStatus(response.errors[0].detail, 'error');
			} else {
				updateStatus(`Connection healthy · ${response.data?.latencyMs || 0}ms`, 'success');
			}
		} finally {
			healthBusy = false;
		}
	}

	async function reconnectActiveConnection() {
		const connection = connectionStore.activeConnection;
		if (!connection || healthBusy) return;
		healthBusy = true;
		updateStatus(`Reconnecting ${connection.name || connection.database} safely…`, 'info');
		try {
			const response = await ReconnectConnection(connection.id, crypto.randomUUID());
			await connectionStore.refreshConnections();
			if (response.errors?.length) {
				updateStatus(`${response.errors[0].detail} The previous connection was kept.`, 'error');
			} else {
				window.dispatchEvent(new CustomEvent('connection-switched'));
				updateStatus('Replacement connection is healthy and active', 'success');
			}
		} finally {
			healthBusy = false;
		}
	}

	async function setActiveWriteAccess(enable: boolean) {
		const connection = connectionStore.activeConnection;
		if (!connection || writeGuardBusy) return;
		writeGuardBusy = true;
		writeGuardError = '';
		try {
			const response = await SetConnectionWriteAccess(
				new db.SetConnectionWriteAccessRequest({
					connectionId: connection.id,
					enable,
					confirmation: enable ? writeGuardConfirmation : ''
				})
			);
			if (response.errors?.length) {
				throw createServiceError(
					response.errors[0],
					enable ? 'Could not unlock writes' : 'Could not lock writes'
				);
			}
			await connectionStore.refreshConnections();
			writeGuardOpen = false;
			writeGuardConfirmation = '';
			updateStatus(
				enable
					? `Writes temporarily unlocked for ${connection.name || connection.database}`
					: `Writes locked for ${connection.name || connection.database}`,
				enable ? 'info' : 'success'
			);
		} catch (error: any) {
			writeGuardError = error?.message || 'Could not change write access';
		} finally {
			writeGuardBusy = false;
		}
	}

	function handleWriteGuard() {
		const connection = connectionStore.activeConnection;
		if (!connection?.readOnly) return;
		connOpen.set(false);
		if (connection.writeUnlocked) {
			void setActiveWriteAccess(false);
			return;
		}
		writeGuardConfirmation = '';
		writeGuardError = '';
		writeGuardOpen = true;
	}
</script>

<header
	class="rt-app-header z-20 flex h-12 shrink-0 items-center justify-between px-3 {isProduction
		? 'border-t-danger border-t-2'
		: ''}"
>
	<div class="flex min-w-0 items-center">
		{#if connectionStore.connections.length > 0}
			<div class="relative">
				<button
					use:melt={$connTrigger}
					class="group hover:border-border flex h-9 max-w-[460px] min-w-[200px] items-center gap-2.5 rounded-lg border border-transparent px-2 text-left transition-colors hover:bg-[var(--surface-hover)]"
					title="Switch connection"
					aria-label="Switch active connection"
					aria-expanded={$connOpen}
				>
					{#if connectionStore.activeConnection}
						{@const activeEnvironment = connectionEnvironmentOption(
							connectionStore.activeConnection.environment
						)}
						<span
							class="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-md border bg-[var(--surface-sunken)]"
						>
							<DatabaseIcon driver={connectionStore.activeConnection.driver} class="h-4 w-4" />
							<span
								class="ring-background absolute -right-0.5 -bottom-0.5 h-2 w-2 rounded-full ring-2 {healthColor(
									connectionStore.activeConnection.health?.state
								)}"
							></span>
						</span>
						<span class="min-w-0 flex-1">
							<span class="flex max-w-[380px] items-center gap-1.5">
								<span class="min-w-0 truncate text-[12px] font-bold">
									{connectionStore.activeConnection.name ||
										connectionStore.activeConnection.database}
								</span>
								<span
									class="shrink-0 rounded border px-1.5 py-0.5 text-[10px] font-semibold {activeEnvironment.toneClass}"
									title={activeEnvironment.description}
								>
									{activeEnvironment.label}
								</span>
								{#if connectionStore.activeConnection.sshTunnel}
									<span
										class="border-info-border bg-info-soft text-info-foreground inline-flex shrink-0 items-center gap-0.5 rounded border px-1.5 py-0.5 text-[10px] font-semibold"
										title="Connected through an SSH tunnel"
									>
										<Network class="h-2.5 w-2.5" aria-hidden="true" />
										SSH
									</span>
								{/if}
								{#if connectionStore.activeConnection.readOnly}
									<span
										class="text-muted-foreground flex shrink-0 items-center gap-0.5 rounded border px-1.5 py-0.5 text-[10px] font-semibold"
										title={connectionStore.activeConnection.writeUnlocked
											? 'Writes temporarily unlocked'
											: 'Database writes are blocked'}
									>
										{#if connectionStore.activeConnection.writeUnlocked}
											<Unlock class="h-2.5 w-2.5" aria-hidden="true" />
											Unlocked
										{:else}
											<Lock class="h-2.5 w-2.5" aria-hidden="true" />
											Read only
										{/if}
									</span>
								{/if}
							</span>
							<span
								class="text-muted-foreground block max-w-[380px] truncate font-mono text-[10px]"
							>
								{providerOption(connectionStore.activeConnection.driver).name} ·
								{connectionEndpoint(connectionStore.activeConnection)}
							</span>
						</span>
					{:else}
						<span
							class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border bg-[var(--surface-sunken)]"
						>
							<Plug class="text-muted-foreground h-3.5 w-3.5" />
						</span>
						<span class="text-xs font-semibold">No active connection</span>
					{/if}
					<ChevronDown
						class="text-muted-foreground ml-auto h-3.5 w-3.5 shrink-0 transition-transform {$connOpen
							? 'rotate-180'
							: ''}"
					/>
				</button>

				{#if $connOpen}
					<div
						use:melt={$connMenu}
						class="rt-popover text-popover-foreground z-50 w-[300px] rounded-xl p-1.5"
						transition:fly={{ duration: 120, y: -4 }}
					>
						<div class="flex items-center justify-between gap-2 px-2 py-1">
							<span class="text-muted-foreground text-[11px] font-semibold">Connections</span>
							<button
								type="button"
								class="rt-primary-button inline-flex h-6 cursor-pointer items-center gap-1 rounded-md px-2 text-[11px] font-semibold"
								onclick={() => openConnectionManager(true)}
								title="New database connection"
							>
								<Plus class="h-3 w-3" aria-hidden="true" />
								New
							</button>
						</div>

						<div class="mt-0.5 space-y-0.5">
							{#each connectionStore.connections as conn (conn.id)}
								<div
									class="group flex items-center rounded-lg border transition-colors {conn.isActive
										? 'border-border bg-[var(--surface-sunken)]'
										: 'border-transparent hover:bg-[var(--surface-hover)]'}"
								>
									<button
										type="button"
										use:melt={$connItem}
										class="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 px-2 py-1.5 text-left outline-none"
										onclick={() => handleSwitchConnection(conn.id)}
										aria-label="Switch to {conn.name || conn.database}"
									>
										<span
											class="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-md border bg-[var(--surface-raised)]"
										>
											<DatabaseIcon driver={conn.driver} class="h-3.5 w-3.5" />
											<span
												class="absolute -right-0.5 -bottom-0.5 h-2 w-2 rounded-full ring-2 ring-[var(--surface-raised)] {healthColor(
													conn.health?.state
												)}"
											></span>
										</span>
										<span class="min-w-0 flex-1">
											<span class="flex items-center gap-1.5">
												<span class="truncate text-[12px] font-semibold"
													>{conn.name || conn.database}</span
												>
												{#if conn.sshTunnel}
													<span
														class="border-info-border bg-info-soft text-info-foreground inline-flex shrink-0 items-center rounded border px-1 py-0.5 text-[10px] leading-none font-semibold"
													>
														SSH
													</span>
												{/if}
											</span>
											<span
												class="text-muted-foreground mt-0.5 block truncate font-mono text-[11px]"
												>{providerOption(conn.driver).name} · {connectionEndpoint(conn)}</span
											>
										</span>
										<span class="sr-only">{healthLabel(conn.health?.state)}</span>
									</button>
									{#if connectionStore.connections.length > 1}
										<button
											type="button"
											class="text-muted-foreground hover:bg-danger-soft hover:text-danger-foreground mr-1.5 flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
											onclick={(e) => handleDisconnect(conn.id, e)}
											title="Disconnect {conn.name || conn.database}"
											aria-label="Disconnect {conn.name || conn.database}"
										>
											<Unplug class="h-3.5 w-3.5" />
										</button>
									{/if}
								</div>
							{/each}
						</div>

						<div class="bg-border my-1.5 h-px"></div>

						<div class="space-y-0.5">
							<div class="flex items-center gap-1">
								<button
									type="button"
									class="flex h-8 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md px-2 text-left text-[12px] font-medium transition-colors hover:bg-[var(--surface-hover)] disabled:opacity-50"
									onclick={checkActiveConnection}
									disabled={healthBusy || !connectionStore.activeConnection}
									title={connectionStore.activeConnection?.health?.message || 'Run health check'}
								>
									<HeartPulse class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
									<span class="min-w-0 flex-1 truncate">
										{healthLabel(connectionStore.activeConnection?.health?.state)}
									</span>
									{#if connectionStore.activeConnection?.health?.state === 'healthy'}
										<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
											{connectionStore.activeConnection.health.latencyMs}ms
										</span>
									{/if}
								</button>
								{#if connectionStore.activeConnection}
									<button
										type="button"
										class="text-muted-foreground hover:text-foreground flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md transition-colors hover:bg-[var(--surface-hover)] disabled:opacity-50"
										onclick={reconnectActiveConnection}
										disabled={healthBusy}
										title="Reconnect active session"
										aria-label="Reconnect active session"
									>
										<RefreshCw class="h-3.5 w-3.5 {healthBusy ? 'animate-spin' : ''}" />
									</button>
								{/if}
							</div>

							{#if connectionStore.activeConnection?.readOnly}
								<button
									type="button"
									class="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left text-[12px] font-medium transition-colors hover:bg-[var(--surface-hover)] disabled:opacity-50"
									onclick={handleWriteGuard}
									disabled={writeGuardBusy}
									title={connectionStore.activeConnection.writeUnlocked
										? 'End this temporary write override'
										: 'Requires typing the connection name'}
								>
									{#if connectionStore.activeConnection.writeUnlocked}
										<Unlock class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
										<span>Lock writes</span>
									{:else}
										<Lock class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
										<span>Unlock writes…</span>
									{/if}
								</button>
							{/if}

							<button
								type="button"
								class="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left text-[12px] font-medium transition-colors hover:bg-[var(--surface-hover)]"
								onclick={() => openConnectionManager(false)}
							>
								<Settings2 class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
								<span>Manage connections…</span>
							</button>

							{#if connectionStore.activeConnection}
								<div class="bg-border my-1 h-px"></div>
								<button
									type="button"
									class="text-danger-foreground hover:bg-danger-soft flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left text-[12px] font-medium transition-colors"
									onclick={(e) => {
										if (connectionStore.activeConnection) {
											connOpen.set(false);
											void handleDisconnect(connectionStore.activeConnection.id, e);
										}
									}}
								>
									<Unplug class="h-3.5 w-3.5 shrink-0" />
									<span>Disconnect</span>
								</button>
							{/if}
						</div>
					</div>
				{/if}
			</div>
		{:else}
			<button
				type="button"
				class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
				onclick={() => openConnectionManager(true)}
			>
				<Plus class="h-3.5 w-3.5" aria-hidden="true" />
				<span>New connection</span>
			</button>
		{/if}
	</div>

	<div class="flex shrink-0 items-center gap-1.5">
		<button
			type="button"
			class="rt-toolbar-button hidden h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium lg:inline-flex"
			onclick={openServerMonitorTab}
			disabled={!connectionStore.activeConnection}
			title="Live server monitor charts, keyspace, Pub/Sub, and telemetry"
		>
			<Activity class="h-3.5 w-3.5" aria-hidden="true" />
			<span>Monitor</span>
		</button>
		<button
			type="button"
			class="rt-toolbar-button hidden h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium lg:inline-flex"
			onclick={openMCPGovernance}
			title="AI MCP Server, policies, approvals, and audit trail"
		>
			<Bot class="h-3.5 w-3.5" aria-hidden="true" />
			<span>AI MCP</span>
			{#if mcpPendingApprovals > 0}
				<span
					class="bg-warning text-on-solid inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold"
				>
					{mcpPendingApprovals}
				</span>
			{/if}
		</button>
		<button
			type="button"
			class="rt-toolbar-button hidden h-8 gap-1.5 px-2.5 text-[12px] font-medium lg:inline-flex"
			onclick={openDatabaseTools}
			disabled={!connectionStore.activeConnection}
			title="Schema migration, backup, security, and activity"
		>
			<ArchiveRestore class="h-3.5 w-3.5" aria-hidden="true" />
			<span>Tools</span>
		</button>
		<button
			type="button"
			class="rt-toolbar-button border-border hidden h-8 cursor-pointer gap-2 px-2.5 text-[12px] font-medium md:inline-flex"
			onclick={() => {
				connOpen.set(false);
				open.set(false);
				openCommandPalette();
			}}
			title="Command palette"
			aria-label="Open command palette"
		>
			<Search class="h-3.5 w-3.5" aria-hidden="true" />
			<span>Commands</span>
			<span class="text-muted-foreground rounded border px-1 py-0.5 font-mono text-[10px]"
				>{isMac ? '⌘K' : 'Ctrl+K'}</span
			>
		</button>
		<button
			class="rt-primary-button inline-flex h-8 items-center justify-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
			onclick={openQueryTab}
			disabled={!connectionStore.activeConnection}
		>
			<TerminalSquare class="h-3.5 w-3.5" aria-hidden="true" />
			<span class="hidden sm:inline">{activeEngineProfile.consoleActionLabel}</span>
		</button>

		<div class="mx-1 h-5 border-l"></div>

		<button
			type="button"
			class="rt-toolbar-button h-8 w-8 cursor-pointer"
			onclick={openDiagnostics}
			title="Privacy and diagnostics"
			aria-label="Open privacy and diagnostics"
		>
			<ShieldCheck class="h-4 w-4" />
		</button>

		<button use:melt={$trigger} class="rt-toolbar-button h-8 w-8 cursor-pointer" title="Appearance">
			{#if theme === 'light'}
				<Sun class="h-4 w-4" />
			{:else if theme === 'dark'}
				<Moon class="h-4 w-4" />
			{:else}
				<Monitor class="h-4 w-4" />
			{/if}
			<span class="sr-only">Toggle theme</span>
		</button>

		{#if $open}
			<div
				use:melt={$menu}
				class="rt-popover text-popover-foreground z-50 min-w-36 rounded-lg p-1.5"
				transition:fly={{ duration: 130, y: -6 }}
			>
				<div class="text-muted-foreground px-2 py-1 text-[11px] font-semibold">Appearance</div>
				<button
					use:melt={$item}
					class="hover:bg-accent flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-xs outline-none"
					onclick={() => setTheme('light')}
				>
					<Sun class="h-3.5 w-3.5" />
					Light
				</button>
				<button
					use:melt={$item}
					class="hover:bg-accent flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-xs outline-none"
					onclick={() => setTheme('dark')}
				>
					<Moon class="h-3.5 w-3.5" />
					Dark
				</button>
				<button
					use:melt={$item}
					class="hover:bg-accent flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-xs outline-none"
					onclick={() => setTheme('system')}
				>
					<Monitor class="h-3.5 w-3.5" />
					System
				</button>
			</div>
		{/if}
	</div>
</header>

{#if writeGuardOpen && connectionStore.activeConnection}
	<div class="fixed inset-0 z-[120] flex items-center justify-center p-5">
		<button
			type="button"
			class="bg-overlay/55 absolute inset-0 cursor-default"
			aria-label="Cancel write unlock"
			onclick={() => {
				if (!writeGuardBusy) writeGuardOpen = false;
			}}
		></button>
		<div
			class="rt-popover relative w-full max-w-[430px] overflow-hidden rounded-xl"
			role="dialog"
			aria-modal="true"
			aria-labelledby="write-guard-title"
			tabindex="-1"
			use:focusTrap={{ active: writeGuardOpen }}
			onkeydown={(event) => {
				if (event.key === 'Escape' && !writeGuardBusy) writeGuardOpen = false;
			}}
		>
			<div class="flex items-start gap-3 border-b p-4">
				<AlertTriangle class="text-warning-foreground mt-0.5 h-5 w-5 shrink-0" />
				<div class="min-w-0 flex-1">
					<h2 id="write-guard-title" class="text-[14px] font-bold">Temporarily unlock writes</h2>
					<p class="text-muted-foreground mt-1 text-[12px] leading-relaxed">
						This enables data, schema, import, restore, and administrative changes until the
						connection closes or you lock it again.
					</p>
				</div>
				<button
					type="button"
					class="rt-toolbar-button h-8 w-8"
					aria-label="Close"
					disabled={writeGuardBusy}
					onclick={() => (writeGuardOpen = false)}
				>
					<X class="h-4 w-4" />
				</button>
			</div>
			<form
				class="p-4"
				onsubmit={(event) => {
					event.preventDefault();
					void setActiveWriteAccess(true);
				}}
			>
				<label for="write-guard-confirmation" class="text-[12px] font-semibold">
					Type <span class="font-mono"
						>{writeConfirmationName(connectionStore.activeConnection)}</span
					> to confirm
				</label>
				<input
					id="write-guard-confirmation"
					class="rt-input mt-2 h-9 w-full px-3 font-mono text-[12px]"
					bind:value={writeGuardConfirmation}
					autocomplete="off"
					disabled={writeGuardBusy}
				/>
				{#if writeGuardError}
					<p class="text-danger-foreground mt-2 text-[12px]">{writeGuardError}</p>
				{/if}
				<div class="mt-4 flex justify-end gap-2 border-t pt-3">
					<button
						type="button"
						class="rt-toolbar-button h-8 px-3 text-[12px] font-medium"
						disabled={writeGuardBusy}
						onclick={() => (writeGuardOpen = false)}
					>
						Cancel
					</button>
					<button
						type="submit"
						class="rt-primary-button h-8 rounded-md px-3.5 text-[12px] font-semibold"
						disabled={writeGuardBusy ||
							writeGuardConfirmation !== writeConfirmationName(connectionStore.activeConnection)}
					>
						{writeGuardBusy ? 'Unlocking…' : 'Unlock for this session'}
					</button>
				</div>
			</form>
		</div>
	</div>
{/if}
