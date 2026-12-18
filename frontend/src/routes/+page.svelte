<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import {
		ConnectSavedConnection,
		GetSavedConnections
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { db } from '$lib/bindings/models';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import ConnectionManagerModal from '$lib/components/ConnectionManagerModal.svelte';
	import DiagnosticsDialog from '$lib/components/DiagnosticsDialog.svelte';
	import MCPGovernanceDialog from '$lib/components/MCPGovernanceDialog.svelte';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import {
		CONNECTION_TIMEOUT_SECONDS,
		cancelConnectionAttempt,
		createConnectionAttemptID,
		startConnectionElapsedTimer
	} from '$lib/connection/attempt';
	import { createServiceError } from '$lib/errors/service';
	import {
		APPLICATION,
		CONNECTION_DEFAULTS,
		CONNECTION_ENVIRONMENTS,
		DATABASE_PROVIDERS,
		connectionEnvironmentOption,
		normalizeConnectionEnvironment,
		providerOption
	} from '$lib/config/application';
	import {
		BACKEND_RESTART_MESSAGE,
		hasBackendMethod,
		isBackendVersionMismatch
	} from '$lib/wails/backendCompatibility';
	import {
		AlertCircle,
		ArrowRight,
		Bot,
		Check,
		FolderOpen,
		Loader2,
		Lock,
		Monitor,
		Moon,
		Network,
		Pencil,
		Plus,
		Search,
		ShieldCheck,
		Sun,
		X
	} from 'lucide-svelte';

	let profiles = $state<db.SavedConnection[]>([]);
	let searchQuery = $state('');
	let environmentFilter = $state<string>('all');
	let loadingProfiles = $state(false);
	let connectingId = $state<string | null>(null);
	let message = $state('');
	let messageLevel = $state<'info' | 'error' | 'success'>('info');
	let managerOpen = $state(false);
	let managerInitialId = $state<string | null>(null);
	let managerStartNew = $state(false);
	let diagnosticsOpen = $state(false);
	let mcpGovernanceOpen = $state(false);
	let theme = $state<'light' | 'dark' | 'system'>('system');
	let connectionAttemptID = $state<string | null>(null);
	let connectionElapsedSeconds = $state(0);
	let cancellingConnection = $state(false);
	let stopConnectionElapsedTimer: (() => void) | null = null;

	const environmentCounts = $derived.by(() => {
		const counts: Record<string, number> = { all: profiles.length };
		for (const env of CONNECTION_ENVIRONMENTS) {
			counts[env.value] = 0;
		}
		for (const profile of profiles) {
			const normalized = normalizeConnectionEnvironment(profile.config.environment);
			counts[normalized] = (counts[normalized] || 0) + 1;
		}
		return counts;
	});

	const filteredProfiles = $derived(
		profiles.filter((profile) => {
			if (environmentFilter !== 'all') {
				const env = normalizeConnectionEnvironment(profile.config.environment);
				if (env !== environmentFilter) return false;
			}
			const query = searchQuery.trim().toLowerCase();
			if (!query) return true;
			const config = profile.config;
			return `${config.name} ${config.driver || CONNECTION_DEFAULTS.provider} ${config.environment || ''} ${config.host} ${config.db} ${config.user} ${config.sshEnabled ? `ssh ${config.sshHost || ''} ${config.sshUser || ''}` : ''}`
				.toLowerCase()
				.includes(query);
		})
	);

	onMount(() => {
		const storedTheme = localStorage.getItem('theme');
		if (storedTheme === 'dark' || storedTheme === 'light') {
			theme = storedTheme;
		}

		if (!hasBackendMethod('GetDiagnosticsSettings')) {
			message = BACKEND_RESTART_MESSAGE;
			messageLevel = 'error';
		} else {
			void Promise.all([loadProfiles(), connectionStore.refreshConnections()]);
		}
		return () => {
			stopConnectionElapsedTimer?.();
			if (connectionAttemptID) {
				void cancelConnectionAttempt(connectionAttemptID).catch(() => {});
			}
		};
	});

	function setTheme(next: 'light' | 'dark' | 'system') {
		theme = next;
		if (next === 'system') {
			localStorage.removeItem('theme');
		} else {
			localStorage.setItem('theme', next);
		}
		document.documentElement.classList.remove('light', 'dark');
		if (next === 'dark') {
			document.documentElement.classList.add('dark');
		} else if (next === 'light') {
			document.documentElement.classList.add('light');
		} else if (window.matchMedia('(prefers-color-scheme: dark)').matches) {
			document.documentElement.classList.add('dark');
		}
	}

	async function loadProfiles() {
		loadingProfiles = true;
		try {
			const response = await GetSavedConnections();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not load saved profiles');
			}
			profiles = response.data || [];
		} catch (error: any) {
			message = isBackendVersionMismatch(error)
				? BACKEND_RESTART_MESSAGE
				: error?.message || 'Could not load saved profiles';
			messageLevel = 'error';
		} finally {
			loadingProfiles = false;
		}
	}

	function isConnected(profile: db.SavedConnection) {
		return connectionStore.connections.some(
			(connection) =>
				connection.profileId === profile.id ||
				(connection.name === profile.config.name &&
					connection.driver === (profile.config.driver || CONNECTION_DEFAULTS.provider) &&
					connection.host === profile.config.host &&
					connection.database === profile.config.db)
		);
	}

	function cycleTheme() {
		if (theme === 'system') {
			setTheme('light');
		} else if (theme === 'light') {
			setTheme('dark');
		} else {
			setTheme('system');
		}
	}

	const activeEnvironments = $derived(
		CONNECTION_ENVIRONMENTS.filter((env) => (environmentCounts[env.value] || 0) > 0)
	);

	const groupedProfiles = $derived.by(() => {
		const groups = new Map<string, db.SavedConnection[]>();
		for (const profile of filteredProfiles) {
			const groupName = profile.config.folder?.trim() || 'Saved connections';
			const existing = groups.get(groupName);
			if (existing) {
				existing.push(profile);
			} else {
				groups.set(groupName, [profile]);
			}
		}
		return Array.from(groups.entries()).map(([name, items]) => ({ name, items }));
	});

	function profileEndpoint(profile: db.SavedConnection): string {
		const driver = profile.config.driver || CONNECTION_DEFAULTS.provider;
		if (driver === 'sqlite') {
			return profile.config.db;
		}
		if (driver === 'redis') {
			return `${profile.config.host}:${profile.config.port || '6379'} / db ${profile.config.db || '0'}`;
		}
		if (driver === 'dynamodb') {
			return profile.config.host
				? `${profile.config.host}${profile.config.port ? `:${profile.config.port}` : ''} · ${profile.config.db || 'us-east-1'}`
				: `AWS · ${profile.config.db || 'us-east-1'}`;
		}
		if (driver === 'mongodb' && profile.config.host?.startsWith('mongodb')) {
			return profile.config.host;
		}
		return `${profile.config.host}:${profile.config.port} / ${profile.config.db}`;
	}

	function providerName(profile: db.SavedConnection): string {
		if (profile.config.driver === 'mariadb') return 'MySQL / MariaDB';
		return providerOption(profile.config.driver).name;
	}

	async function connectProfile(profile: db.SavedConnection) {
		if (connectingId !== null) return;
		const attemptID = createConnectionAttemptID();
		connectingId = profile.id;
		connectionAttemptID = attemptID;
		connectionElapsedSeconds = 0;
		cancellingConnection = false;
		stopConnectionElapsedTimer?.();
		stopConnectionElapsedTimer = startConnectionElapsedTimer((seconds) => {
			connectionElapsedSeconds = seconds;
		});
		message = `Connecting to ${profileEndpoint(profile)} (timeout ${CONNECTION_TIMEOUT_SECONDS}s).`;
		messageLevel = 'info';

		try {
			const response = await ConnectSavedConnection(profile.id, attemptID);
			if (response.errors?.length || !response.data?.connected) {
				throw createServiceError(response.errors?.[0], 'Connection failed');
			}
			await connectionStore.refreshConnections();
			goto('/workspace');
		} catch (error: any) {
			const detail = error?.message || 'Could not connect to the database';
			message = detail;
			messageLevel =
				error?.code === 'CONNECTION_CANCELLED' || detail.toLowerCase().includes('cancelled')
					? 'info'
					: 'error';
		} finally {
			if (connectionAttemptID === attemptID) {
				connectionAttemptID = null;
				stopConnectionElapsedTimer?.();
				stopConnectionElapsedTimer = null;
			}
			cancellingConnection = false;
			connectingId = null;
		}
	}

	async function cancelProfileConnection() {
		if (!connectionAttemptID || cancellingConnection) return;
		cancellingConnection = true;
		message = 'Cancelling connection attempt…';
		messageLevel = 'info';

		try {
			await cancelConnectionAttempt(connectionAttemptID);
		} catch (error: any) {
			cancellingConnection = false;
			message = error?.message || 'Could not cancel connection attempt';
			messageLevel = 'error';
		}
	}

	function openNewProfile() {
		managerInitialId = null;
		managerStartNew = true;
		managerOpen = true;
	}

	function editProfile(profile: db.SavedConnection) {
		managerInitialId = profile.id;
		managerStartNew = false;
		managerOpen = true;
	}

	async function closeManager() {
		managerOpen = false;
		await loadProfiles();
	}
</script>

<svelte:head>
	<title>{APPLICATION.name} · Connections</title>
</svelte:head>

<div
	class="rt-connection-shell flex h-screen w-full flex-col overflow-hidden bg-[var(--background)]"
>
	<header
		class="flex h-12 shrink-0 items-center justify-between gap-4 border-b bg-[var(--surface-raised)] px-5"
	>
		<div class="flex min-w-0 items-center gap-3">
			<div class="flex items-center gap-2">
				<img
					src="/logo.png"
					alt={APPLICATION.name}
					width="22"
					height="22"
					fetchpriority="high"
					class="rt-brand-logo h-5.5 w-5.5 shrink-0"
				/>
				<span class="text-[13px] font-bold tracking-[-0.015em]">{APPLICATION.name}</span>
			</div>
			{#if connectionStore.connections.length > 0}
				<span class="h-4 border-l"></span>
				<button
					type="button"
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
					onclick={() => goto('/workspace')}
				>
					<span>Open workspace</span>
					<span
						class="bg-primary/15 text-primary rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold tabular-nums"
					>
						{connectionStore.connections.length}
					</span>
					<ArrowRight class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			{/if}
		</div>

		<div class="flex shrink-0 items-center gap-1.5">
			<button
				type="button"
				class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
				onclick={() => (mcpGovernanceOpen = true)}
				title="AI MCP Server, policies, approvals, and audit trail"
			>
				<Bot class="h-3.5 w-3.5" aria-hidden="true" />
				<span>AI MCP</span>
			</button>
			<button
				type="button"
				class="rt-toolbar-button h-8 w-8 cursor-pointer"
				onclick={() => (diagnosticsOpen = true)}
				title="Diagnostics & local storage"
				aria-label="Diagnostics and local storage"
			>
				<ShieldCheck class="h-4 w-4" aria-hidden="true" />
			</button>
			<button
				type="button"
				class="rt-toolbar-button h-8 w-8 cursor-pointer"
				onclick={cycleTheme}
				title={`Theme: ${theme}`}
				aria-label={`Switch theme (current: ${theme})`}
			>
				{#if theme === 'light'}
					<Sun class="h-4 w-4" aria-hidden="true" />
				{:else if theme === 'dark'}
					<Moon class="h-4 w-4" aria-hidden="true" />
				{:else}
					<Monitor class="h-4 w-4" aria-hidden="true" />
				{/if}
			</button>
			<button
				type="button"
				class="rt-primary-button ml-1 inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
				onclick={openNewProfile}
			>
				<Plus class="h-3.5 w-3.5" aria-hidden="true" />
				New connection
			</button>
		</div>
	</header>

	{#if message}
		<div
			role="status"
			aria-live="polite"
			class="flex shrink-0 items-center justify-center border-b px-5 py-2 text-[12px] font-medium {messageLevel ===
			'error'
				? 'border-danger-border bg-danger-soft text-danger-foreground'
				: messageLevel === 'success'
					? 'border-success-border bg-success-soft text-success-foreground'
					: 'text-muted-foreground bg-[var(--surface-sunken)]'}"
		>
			<div class="flex w-full max-w-[780px] items-center gap-2">
				{#if connectingId}
					<Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
				{:else if messageLevel === 'error'}
					<AlertCircle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				{:else}
					<Check class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				{/if}
				<span class="min-w-0 flex-1 break-words">{message}</span>
				{#if connectingId}
					<span class="shrink-0 font-mono text-[11px] tabular-nums">
						{connectionElapsedSeconds}s / {CONNECTION_TIMEOUT_SECONDS}s
					</span>
				{/if}
			</div>
		</div>
	{/if}

	<main id="main-content" tabindex="-1" class="min-h-0 flex-1 overflow-y-auto px-6 py-8">
		<div class="mx-auto flex w-full max-w-[780px] flex-col">
			{#if profiles.length > 0}
				<div class="flex flex-col gap-3">
					<div class="flex items-end justify-between gap-4">
						<div>
							<h1 class="text-[18px] font-bold tracking-[-0.02em]">Connections</h1>
							<p class="text-muted-foreground mt-0.5 text-[12px]">
								Double-click a profile to open its workspace, or press New connection to add one.
							</p>
						</div>
						<span class="text-muted-foreground font-mono text-[12px] tabular-nums">
							{filteredProfiles.length}
							{filteredProfiles.length === 1 ? 'profile' : 'profiles'}
						</span>
					</div>

					<div class="flex flex-wrap items-center gap-2">
						<div class="relative min-w-[240px] flex-1">
							<Search
								class="text-muted-foreground pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2"
								aria-hidden="true"
							/>
							<input
								type="search"
								aria-label="Filter connection profiles"
								class="rt-input h-9 w-full pr-3 pl-9 text-[12px]"
								placeholder="Search by name, host, database, engine, or SSH…"
								bind:value={searchQuery}
							/>
						</div>

						{#if activeEnvironments.length > 1}
							<div
								class="flex items-center gap-1 rounded-lg border bg-[var(--surface-sunken)] p-1"
								role="group"
								aria-label="Filter by environment"
							>
								<button
									type="button"
									class="h-7 cursor-pointer rounded-md px-2.5 text-[11px] font-medium transition-colors {environmentFilter ===
									'all'
										? 'text-foreground bg-[var(--surface-raised)] font-semibold'
										: 'text-muted-foreground hover:text-foreground'}"
									onclick={() => (environmentFilter = 'all')}
									aria-pressed={environmentFilter === 'all'}
								>
									All
								</button>
								{#each activeEnvironments as env (env.value)}
									<button
										type="button"
										class="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[11px] font-medium transition-colors {environmentFilter ===
										env.value
											? 'text-foreground bg-[var(--surface-raised)] font-semibold'
											: 'text-muted-foreground hover:text-foreground'}"
										onclick={() => (environmentFilter = env.value)}
										aria-pressed={environmentFilter === env.value}
									>
										<span class="h-1.5 w-1.5 rounded-full {env.dotClass}" aria-hidden="true"></span>
										{env.label}
									</button>
								{/each}
							</div>
						{/if}
					</div>
				</div>
			{/if}

			{#if loadingProfiles}
				<div class="text-muted-foreground flex h-64 items-center justify-center gap-2 text-[13px]">
					<Loader2 class="h-4 w-4 animate-spin" aria-hidden="true" />
					Loading saved connections…
				</div>
			{:else if filteredProfiles.length === 0}
				<div class="flex min-h-[calc(100vh-140px)] items-center justify-center">
					<div
						class="w-full max-w-[460px] rounded-xl border bg-[var(--surface-raised)] p-7 text-center"
					>
						<div class="flex items-center justify-center gap-2.5">
							{#each DATABASE_PROVIDERS as provider (provider.id)}
								<DatabaseIcon
									driver={provider.id}
									framed
									frameClass="h-9 w-9 rounded-lg"
									class="h-5 w-5"
								/>
							{/each}
						</div>
						<h1 class="text-foreground mt-5 text-[16px] font-bold tracking-[-0.015em]">
							{searchQuery || environmentFilter !== 'all'
								? 'No matching connections'
								: 'Connect your first database'}
						</h1>
						<p class="text-muted-foreground mt-1.5 text-[12px] leading-relaxed">
							{searchQuery || environmentFilter !== 'all'
								? 'Clear the search or environment filter to see all saved profiles.'
								: 'Supports PostgreSQL, MySQL, SQLite, Oracle, SQL Server, Redis, MongoDB, and DynamoDB with native SSH tunnels and TLS.'}
						</p>
						<div class="mt-5 flex items-center justify-center gap-2">
							{#if searchQuery || environmentFilter !== 'all'}
								<button
									type="button"
									class="rt-toolbar-button border-border h-9 cursor-pointer px-3 text-[12px] font-semibold"
									onclick={() => {
										searchQuery = '';
										environmentFilter = 'all';
									}}
								>
									Clear filters
								</button>
							{/if}
							<button
								type="button"
								class="rt-primary-button inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-md px-4 text-[12px] font-semibold"
								onclick={openNewProfile}
							>
								<Plus class="h-3.5 w-3.5" aria-hidden="true" />
								New connection
							</button>
						</div>
					</div>
				</div>
			{:else}
				<div class="mt-5 space-y-4">
					{#each groupedProfiles as group (group.name)}
						<section class="overflow-hidden rounded-xl border bg-[var(--surface-raised)]">
							<div
								class="text-muted-foreground flex h-8 items-center justify-between border-b bg-[var(--surface-sunken)] px-3.5 text-[11px] font-semibold"
							>
								<span class="flex items-center gap-1.5">
									<FolderOpen class="h-3.5 w-3.5 opacity-75" aria-hidden="true" />
									<span>{group.name}</span>
								</span>
								<span class="font-mono text-[10.5px] tabular-nums">{group.items.length}</span>
							</div>

							<div class="divide-y">
								{#each group.items as profile (profile.id)}
									{@const environment = connectionEnvironmentOption(profile.config.environment)}
									{@const connected = isConnected(profile)}
									<article
										class="group relative flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-[var(--surface-hover)]"
										ondblclick={() => {
											if (connectingId === null) void connectProfile(profile);
										}}
									>
										{#if connected}
											<span
												class="bg-primary absolute inset-y-2 left-0 w-[2.5px] rounded-r"
												aria-hidden="true"
											></span>
										{/if}

										<div class="relative shrink-0">
											<DatabaseIcon
												driver={profile.config.driver || CONNECTION_DEFAULTS.provider}
												framed
												frameClass="h-8 w-8 rounded-lg"
												class="h-4.5 w-4.5"
											/>
											{#if connected}
												<span
													class="bg-success ring-background absolute -right-0.5 -bottom-0.5 h-2 w-2 rounded-full ring-2"
													title="Connected"
												></span>
											{/if}
										</div>

										<div class="min-w-0 flex-1">
											<div class="flex items-center gap-1.5">
												<h2 class="truncate text-[13px] font-semibold tracking-[-0.01em]">
													{profile.config.name || 'Unnamed profile'}
												</h2>
												{#if environment.value !== 'unclassified'}
													<span
														class="inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] leading-none font-semibold {environment.toneClass}"
														title={environment.description}
													>
														<span
															class="h-1.5 w-1.5 rounded-full {environment.dotClass}"
															aria-hidden="true"
														></span>
														{environment.label}
													</span>
												{/if}
												{#if profile.config.sshEnabled}
													<span
														class="border-info-border bg-info-soft text-info-foreground inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] leading-none font-semibold"
														title="SSH tunnel {profile.config.sshHost || ''}:{profile.config
															.sshPort || CONNECTION_DEFAULTS.sshPort}"
													>
														<Network class="h-2.5 w-2.5" aria-hidden="true" />
														SSH
													</span>
												{/if}
												{#if profile.config.accessMode === 'read-only'}
													<span
														class="text-muted-foreground inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] leading-none font-medium"
													>
														<Lock class="h-2.5 w-2.5" aria-hidden="true" />
														Read only
													</span>
												{/if}
											</div>
											<p class="text-muted-foreground mt-0.5 truncate font-mono text-[11px]">
												<span>{providerName(profile)}</span>
												<span class="mx-1.5 opacity-45">·</span>
												<span>{profileEndpoint(profile)}</span>
											</p>
										</div>

										<div class="flex shrink-0 items-center gap-1.5">
											<button
												type="button"
												class="rt-toolbar-button h-7 w-7 cursor-pointer opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
												onclick={() => editProfile(profile)}
												disabled={connectingId !== null}
												title="Edit profile"
												aria-label="Edit {profile.config.name || profile.config.db}"
											>
												<Pencil class="h-3.5 w-3.5" aria-hidden="true" />
											</button>
											<button
												type="button"
												class="h-7 min-w-[76px] cursor-pointer gap-1.5 rounded-md px-2.5 text-[11.5px] font-semibold {connectingId ===
												profile.id
													? 'border-danger-border bg-danger-soft text-danger-foreground inline-flex items-center justify-center border'
													: connected
														? 'rt-toolbar-button border-border inline-flex items-center justify-center'
														: 'rt-primary-button inline-flex items-center justify-center'}"
												onclick={() =>
													connectingId === profile.id
														? cancelProfileConnection()
														: connected
															? goto('/workspace')
															: connectProfile(profile)}
												disabled={(connectingId !== null && connectingId !== profile.id) ||
													cancellingConnection}
											>
												{#if connectingId === profile.id}
													{#if cancellingConnection}
														<Loader2 class="h-3 w-3 animate-spin" aria-hidden="true" />
														Cancelling
													{:else}
														<X class="h-3 w-3" aria-hidden="true" />
														{connectionElapsedSeconds}s
													{/if}
												{:else if connected}
													Open
												{:else}
													Connect
												{/if}
											</button>
										</div>
									</article>
								{/each}
							</div>
						</section>
					{/each}
				</div>
			{/if}
		</div>
	</main>

	<ConnectionManagerModal
		open={managerOpen}
		onClose={closeManager}
		onConnected={() => goto('/workspace')}
		initialProfileId={managerInitialId}
		startNew={managerStartNew}
	/>
	<DiagnosticsDialog open={diagnosticsOpen} onClose={() => (diagnosticsOpen = false)} />
	<MCPGovernanceDialog open={mcpGovernanceOpen} onClose={() => (mcpGovernanceOpen = false)} />
</div>
