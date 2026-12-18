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
	import BrandWordmark from '$lib/components/ui/BrandWordmark.svelte';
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
		KeyRound,
		Loader2,
		Lock,
		Monitor,
		Moon,
		Network,
		Pencil,
		Plus,
		Search,
		Server,
		ShieldCheck,
		Sun,
		X
	} from 'lucide-svelte';

	let profiles = $state<db.SavedConnection[]>([]);
	let searchQuery = $state('');
	let environmentFilter = $state<string>('all');
	let engineFilter = $state<string>('all');
	let selectedProfileId = $state<string | null>(null);
	let searchInputEl = $state<HTMLInputElement | null>(null);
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

	const activeEngines = $derived.by(() => {
		const seen = new Set<string>();
		for (const p of profiles) {
			const d = (p.config.driver || CONNECTION_DEFAULTS.provider).toLowerCase();
			seen.add(d === 'mariadb' ? 'mysql' : d);
		}
		return DATABASE_PROVIDERS.filter((item) => seen.has(item.id));
	});

	const filteredProfiles = $derived(
		profiles.filter((profile) => {
			if (environmentFilter !== 'all') {
				const env = normalizeConnectionEnvironment(profile.config.environment);
				if (env !== environmentFilter) return false;
			}
			if (engineFilter !== 'all') {
				const raw = (profile.config.driver || CONNECTION_DEFAULTS.provider).toLowerCase();
				const normalizedDriver = raw === 'mariadb' ? 'mysql' : raw;
				if (normalizedDriver !== engineFilter) return false;
			}
			const query = searchQuery.trim().toLowerCase();
			if (!query) return true;
			const config = profile.config;
			return `${config.name} ${config.driver || CONNECTION_DEFAULTS.provider} ${config.environment || ''} ${config.host} ${config.db} ${config.user} ${config.folder || ''} ${(config.tags || []).join(' ')} ${config.sshEnabled ? `ssh ${config.sshHost || ''} ${config.sshUser || ''}` : ''}`
				.toLowerCase()
				.includes(query);
		})
	);

	const selectedProfile = $derived.by(() => {
		if (filteredProfiles.length === 0) return null;
		return filteredProfiles.find((p) => p.id === selectedProfileId) ?? filteredProfiles[0] ?? null;
	});

	function handleLauncherKeydown(event: KeyboardEvent) {
		if (managerOpen || diagnosticsOpen || mcpGovernanceOpen) return;
		const target = event.target as HTMLElement | null;
		const inInput = Boolean(
			target &&
				(target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
		);

		if (event.key === '/' && !inInput && !event.ctrlKey && !event.metaKey) {
			event.preventDefault();
			searchInputEl?.focus();
			return;
		}
		if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'n') {
			event.preventDefault();
			openNewProfile();
			return;
		}
		if (inInput || filteredProfiles.length === 0) return;

		const currentIndex = selectedProfile
			? filteredProfiles.findIndex((p) => p.id === selectedProfile.id)
			: 0;

		if (event.key === 'ArrowDown' || event.key === 'j') {
			event.preventDefault();
			const next = filteredProfiles[(currentIndex + 1) % filteredProfiles.length];
			if (next) selectedProfileId = next.id;
		} else if (event.key === 'ArrowUp' || event.key === 'k') {
			event.preventDefault();
			const prev =
				filteredProfiles[(currentIndex - 1 + filteredProfiles.length) % filteredProfiles.length];
			if (prev) selectedProfileId = prev.id;
		} else if (event.key === 'Enter' && selectedProfile && connectingId === null) {
			event.preventDefault();
			if (isConnected(selectedProfile)) {
				goto('/workspace');
			} else {
				void connectProfile(selectedProfile);
			}
		} else if (event.key.toLowerCase() === 'e' && selectedProfile && connectingId === null) {
			event.preventDefault();
			editProfile(selectedProfile);
		}
	}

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

	function shortEnvLabel(value: string, fallback: string): string {
		if (value === 'production') return 'Prod';
		if (value === 'development') return 'Dev';
		return fallback;
	}

	async function closeManager() {
		managerOpen = false;
		await loadProfiles();
	}
</script>

<svelte:window onkeydown={handleLauncherKeydown} />

<svelte:head>
	<title>{APPLICATION.name} · Connections</title>
</svelte:head>

<div
	class="rt-connection-shell flex h-screen w-full flex-col overflow-hidden bg-[var(--background)]"
>
	<header
		class="grid h-11 shrink-0 grid-cols-[minmax(0,1fr)_minmax(180px,380px)_minmax(0,1fr)] items-center gap-3 border-b bg-[var(--surface-raised)] px-4"
	>
		<div class="flex min-w-0 items-center gap-2.5">
			<BrandWordmark size="sm" />
			{#if connectionStore.connections.length > 0}
				<span class="h-3.5 border-l"></span>
				<button
					type="button"
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11.5px] font-medium"
					onclick={() => goto('/workspace')}
				>
					<span class="hidden sm:inline">Workspace</span>
					<span
						class="bg-primary/15 text-primary rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold tabular-nums"
					>
						{connectionStore.connections.length}
					</span>
					<ArrowRight class="h-3 w-3" aria-hidden="true" />
				</button>
			{/if}
		</div>

		<!-- Centered Search Bar (mirrors Workspace Command Bar geometry) -->
		<div class="flex justify-center">
			{#if profiles.length > 0}
				<div class="relative w-full max-w-[380px]">
					<Search
						class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
						aria-hidden="true"
					/>
					<input
						bind:this={searchInputEl}
						type="search"
						aria-label="Filter connection profiles"
						class="rt-input h-7 w-full pr-8 pl-8 text-[11.5px]"
						placeholder="Search connections, host, tag, or SSH…"
						bind:value={searchQuery}
					/>
					{#if !searchQuery}
						<kbd
							class="border-border text-muted-foreground pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded border bg-[var(--surface-raised)] px-1.5 py-0.5 font-mono text-[10px] leading-none"
						>
							/
						</kbd>
					{/if}
				</div>
			{/if}
		</div>

		<div class="flex shrink-0 items-center justify-end gap-1">
			<button
				type="button"
				class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11.5px] font-medium"
				onclick={() => (mcpGovernanceOpen = true)}
				title="AI MCP Server, policies, approvals, and audit trail"
			>
				<Bot class="h-3.5 w-3.5" aria-hidden="true" />
				<span class="hidden md:inline">AI MCP</span>
			</button>
			<button
				type="button"
				class="rt-toolbar-button h-7 w-7 cursor-pointer"
				onclick={() => (diagnosticsOpen = true)}
				title="Diagnostics & local storage"
				aria-label="Diagnostics and local storage"
			>
				<ShieldCheck class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
			<button
				type="button"
				class="rt-toolbar-button h-7 w-7 cursor-pointer"
				onclick={cycleTheme}
				title={`Theme: ${theme}`}
				aria-label={`Switch theme (current: ${theme})`}
			>
				{#if theme === 'light'}
					<Sun class="h-3.5 w-3.5" aria-hidden="true" />
				{:else if theme === 'dark'}
					<Moon class="h-3.5 w-3.5" aria-hidden="true" />
				{:else}
					<Monitor class="h-3.5 w-3.5" aria-hidden="true" />
				{/if}
			</button>
			<button
				type="button"
				class="rt-primary-button ml-1 inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[11.5px] font-semibold"
				onclick={openNewProfile}
			>
				<Plus class="h-3.5 w-3.5" aria-hidden="true" />
				<span>New connection</span>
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

	<main id="main-content" tabindex="-1" class="min-h-0 flex-1 overflow-hidden">
		{#if loadingProfiles}
			<div class="text-muted-foreground flex h-full items-center justify-center gap-2 text-[13px]">
				<Loader2 class="h-4 w-4 animate-spin" aria-hidden="true" />
				Loading saved connections…
			</div>
		{:else if profiles.length === 0}
			<div class="flex h-full items-center justify-center overflow-y-auto px-6 py-8">
				<div
					class="w-full max-w-[540px] rounded-xl border bg-[var(--surface-raised)] p-7 text-center"
				>
					<div class="flex flex-wrap items-center justify-center gap-2">
						{#each DATABASE_PROVIDERS as provider (provider.id)}
							<button
								type="button"
								class="group flex h-10 w-10 cursor-pointer items-center justify-center rounded-lg border bg-[var(--surface-sunken)] transition-colors hover:border-[var(--brand-border)] hover:bg-[var(--brand-soft)]"
								onclick={openNewProfile}
								title={`Connect ${provider.name}`}
								aria-label={`Connect ${provider.name}`}
							>
								<DatabaseIcon driver={provider.id} class="h-5 w-5" />
							</button>
						{/each}
					</div>
					<h1 class="text-foreground mt-5 text-[17px] font-bold tracking-[-0.02em]">
						Connect your first database
					</h1>
					<p class="text-muted-foreground mx-auto mt-1.5 max-w-md text-[12.5px] leading-relaxed">
						Supports PostgreSQL, MySQL, SQLite, Oracle, SQL Server, Redis, MongoDB, and DynamoDB
						with native SSH tunnels, TLS, and governed AI MCP.
					</p>
					<div class="mt-6 flex items-center justify-center gap-2">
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
			<div class="grid h-full min-h-0 grid-cols-1 lg:grid-cols-[minmax(0,1fr)_360px]">
				<!-- Left Pane: Filterable Connection Directory -->
				<div class="flex min-h-0 flex-col overflow-hidden">
					<div
						class="flex min-h-10 shrink-0 flex-wrap items-center justify-between gap-2 border-b bg-[var(--surface-sunken)] px-5 py-1.5"
					>
						<div class="flex flex-wrap items-center gap-1.5">
							<h1 class="mr-1 text-[12px] font-bold tracking-[-0.01em]">Connections</h1>
							<span
								class="bg-muted text-muted-foreground mr-1.5 rounded px-1.5 py-0.5 font-mono text-[10.5px] font-medium tabular-nums"
							>
								{filteredProfiles.length === profiles.length
									? profiles.length
									: `${filteredProfiles.length}/${profiles.length}`}
							</span>

							{#if activeEngines.length > 1}
								<span class="bg-border mr-1 h-3.5 w-px"></span>
								<div
									class="flex flex-wrap items-center gap-1"
									role="group"
									aria-label="Filter by engine"
								>
									<button
										type="button"
										class="h-6 cursor-pointer rounded-md border px-2 text-[11px] font-medium transition-colors {engineFilter ===
										'all'
											? 'text-foreground border-[var(--brand-border)] bg-[var(--brand-soft)] font-semibold'
											: 'text-muted-foreground hover:text-foreground border-transparent hover:bg-[var(--surface-hover)]'}"
										onclick={() => (engineFilter = 'all')}
										aria-pressed={engineFilter === 'all'}
									>
										All
									</button>
									{#each activeEngines as eng (eng.id)}
										<button
											type="button"
											class="inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-md border px-2 text-[11px] font-medium transition-colors {engineFilter ===
											eng.id
												? 'text-foreground border-[var(--brand-border)] bg-[var(--brand-soft)] font-semibold'
												: 'text-muted-foreground hover:text-foreground border-transparent hover:bg-[var(--surface-hover)]'}"
											onclick={() => (engineFilter = eng.id)}
											aria-pressed={engineFilter === eng.id}
										>
											<DatabaseIcon driver={eng.id} class="h-3.5 w-3.5" />
											{eng.name}
										</button>
									{/each}
								</div>
							{/if}
						</div>

						{#if activeEnvironments.length > 1}
							<div
								class="flex items-center gap-0.5 rounded-md border bg-[var(--surface-raised)] p-0.5"
								role="group"
								aria-label="Filter by environment"
							>
								<button
									type="button"
									class="h-6 cursor-pointer rounded px-2 text-[11px] font-medium transition-colors {environmentFilter ===
									'all'
										? 'text-foreground bg-[var(--surface-sunken)] font-semibold'
										: 'text-muted-foreground hover:text-foreground'}"
									onclick={() => (environmentFilter = 'all')}
									aria-pressed={environmentFilter === 'all'}
								>
									All
								</button>
								{#each activeEnvironments as env (env.value)}
									<button
										type="button"
										class="inline-flex h-6 cursor-pointer items-center gap-1 rounded px-2 text-[11px] font-medium transition-colors {environmentFilter ===
										env.value
											? 'text-foreground bg-[var(--surface-sunken)] font-semibold'
											: 'text-muted-foreground hover:text-foreground'}"
										onclick={() => (environmentFilter = env.value)}
										aria-pressed={environmentFilter === env.value}
									>
										<span class="h-1.5 w-1.5 rounded-full {env.dotClass}" aria-hidden="true"></span>
										{shortEnvLabel(env.value, env.label)}
									</button>
								{/each}
							</div>
						{/if}
					</div>

					<div class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
						{#if filteredProfiles.length === 0}
							<div class="mx-auto mt-10 max-w-sm rounded-lg border border-dashed py-10 text-center">
								<p class="text-[13px] font-semibold">No matching connections</p>
								<p class="text-muted-foreground mt-1 text-[12px]">
									Clear your search or filters to view all saved profiles.
								</p>
								<button
									type="button"
									class="rt-toolbar-button border-border mt-4 h-8 cursor-pointer px-3 text-[12px] font-semibold"
									onclick={() => {
										searchQuery = '';
										environmentFilter = 'all';
										engineFilter = 'all';
									}}
								>
									Reset filters
								</button>
							</div>
						{:else}
							<div class="space-y-4">
								{#each groupedProfiles as group (group.name)}
									<section>
										<div
											class="text-muted-foreground mb-1.5 flex items-center justify-between px-1 text-[11px] font-semibold"
										>
											<span class="flex items-center gap-1.5">
												<FolderOpen class="h-3.5 w-3.5 opacity-75" aria-hidden="true" />
												<span>{group.name}</span>
											</span>
											<span class="font-mono text-[10.5px] tabular-nums">{group.items.length}</span>
										</div>

										<div
											class="divide-y overflow-hidden rounded-lg border bg-[var(--surface-raised)]"
										>
											{#each group.items as profile (profile.id)}
												{@const environment = connectionEnvironmentOption(
													profile.config.environment
												)}
												{@const connected = isConnected(profile)}
												{@const isSelected = selectedProfile?.id === profile.id}
												<div
													class="group relative flex w-full items-center gap-2 pr-3 transition-colors {isSelected
														? 'bg-[var(--brand-soft)]'
														: 'hover:bg-[var(--surface-hover)]'}"
												>
													{#if isSelected || connected}
														<span
															class="absolute inset-y-2 left-0 w-[2.5px] rounded-r {connected
																? 'bg-success'
																: 'bg-primary'}"
															aria-hidden="true"
														></span>
													{/if}

													<button
														type="button"
														class="flex min-w-0 flex-1 cursor-pointer items-center gap-3 py-2.5 pl-3.5 text-left"
														aria-pressed={isSelected}
														onclick={() => (selectedProfileId = profile.id)}
														ondblclick={() => {
															if (connectingId === null) {
																if (connected) {
																	goto('/workspace');
																} else {
																	void connectProfile(profile);
																}
															}
														}}
													>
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
																<span class="truncate text-[13px] font-semibold tracking-[-0.01em]">
																	{profile.config.name || 'Unnamed profile'}
																</span>
																{#if environment.value !== 'unclassified'}
																	<span
																		class="inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] leading-none font-semibold {environment.toneClass}"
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
																	>
																		<Network class="h-2.5 w-2.5" aria-hidden="true" />
																		SSH
																	</span>
																{/if}
															</div>
															<p
																class="text-muted-foreground mt-0.5 truncate font-mono text-[11px]"
															>
																<span>{providerName(profile)}</span>
																<span class="mx-1.5 opacity-45">·</span>
																<span>{profileEndpoint(profile)}</span>
															</p>
														</div>
													</button>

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
															class="h-7 min-w-[74px] cursor-pointer gap-1.5 rounded-md px-2.5 text-[11.5px] font-semibold {connectingId ===
															profile.id
																? 'border-danger-border bg-danger-soft text-danger-foreground inline-flex items-center justify-center border'
																: connected
																	? 'rt-secondary-button inline-flex items-center justify-center'
																	: 'rt-primary-button inline-flex items-center justify-center'}"
															onclick={() => {
																if (connectingId === profile.id) {
																	void cancelProfileConnection();
																} else if (connected) {
																	goto('/workspace');
																} else {
																	void connectProfile(profile);
																}
															}}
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
												</div>
											{/each}
										</div>
									</section>
								{/each}
							</div>
						{/if}
					</div>
				</div>

				<!-- Right Pane: Selected Connection Inspector -->
				<aside
					class="hidden min-h-0 flex-col border-l bg-[var(--surface-raised)] lg:flex"
					aria-label="Selected connection details"
				>
					{#if selectedProfile}
						{@const selEnv = connectionEnvironmentOption(selectedProfile.config.environment)}
						{@const selConnected = isConnected(selectedProfile)}
						<div class="min-h-0 flex-1 overflow-y-auto p-5">
							<div class="flex items-start gap-3">
								<DatabaseIcon
									driver={selectedProfile.config.driver || CONNECTION_DEFAULTS.provider}
									framed
									frameClass="h-11 w-11 rounded-xl"
									class="h-6 w-6"
								/>
								<div class="min-w-0 flex-1">
									<h2 class="truncate text-[15px] font-bold tracking-[-0.015em]">
										{selectedProfile.config.name || 'Unnamed profile'}
									</h2>
									<p class="text-muted-foreground mt-0.5 text-[12px]">
										{providerName(selectedProfile)}
									</p>
								</div>
							</div>

							<div class="mt-3 flex flex-wrap items-center gap-1.5">
								{#if selConnected}
									<span
										class="border-success-border bg-success-soft text-success-foreground inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] font-semibold"
									>
										<span class="bg-success h-1.5 w-1.5 rounded-full"></span>
										Connected
									</span>
								{/if}
								{#if selEnv.value !== 'unclassified'}
									<span
										class="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] font-semibold {selEnv.toneClass}"
									>
										<span class="h-1.5 w-1.5 rounded-full {selEnv.dotClass}"></span>
										{selEnv.label}
									</span>
								{/if}
								{#if selectedProfile.config.accessMode === 'read-only'}
									<span
										class="text-muted-foreground inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] font-medium"
									>
										<Lock class="h-3 w-3" />
										Read only
									</span>
								{/if}
							</div>

							<div class="mt-4 flex items-center gap-2">
								<button
									type="button"
									class="rt-primary-button inline-flex h-9 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
									onclick={() =>
										connectingId === selectedProfile.id
											? cancelProfileConnection()
											: selConnected
												? goto('/workspace')
												: connectProfile(selectedProfile)}
									disabled={(connectingId !== null && connectingId !== selectedProfile.id) ||
										cancellingConnection}
								>
									{#if connectingId === selectedProfile.id}
										<Loader2 class="h-3.5 w-3.5 animate-spin" />
										Connecting ({connectionElapsedSeconds}s)
									{:else if selConnected}
										Open workspace
										<ArrowRight class="h-3.5 w-3.5" />
									{:else}
										Connect
										<ArrowRight class="h-3.5 w-3.5" />
									{/if}
								</button>
								<button
									type="button"
									class="rt-secondary-button inline-flex h-9 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-semibold"
									onclick={() => editProfile(selectedProfile)}
									disabled={connectingId !== null}
								>
									<Pencil class="h-3.5 w-3.5" />
									Edit
								</button>
							</div>

							<dl class="mt-5 divide-y border-t text-[12px]">
								<div class="flex items-start justify-between gap-3 py-2.5">
									<dt class="text-muted-foreground flex shrink-0 items-center gap-1.5">
										<Server class="h-3.5 w-3.5 opacity-75" />
										Endpoint
									</dt>
									<dd class="truncate text-right font-mono text-[11.5px]">
										{profileEndpoint(selectedProfile)}
									</dd>
								</div>
								{#if selectedProfile.config.user}
									<div class="flex items-start justify-between gap-3 py-2.5">
										<dt class="text-muted-foreground shrink-0">Username</dt>
										<dd class="truncate text-right font-mono text-[11.5px]">
											{selectedProfile.config.user}
										</dd>
									</div>
								{/if}
								<div class="flex items-start justify-between gap-3 py-2.5">
									<dt class="text-muted-foreground flex shrink-0 items-center gap-1.5">
										<Network class="h-3.5 w-3.5 opacity-75" />
										SSH tunnel
									</dt>
									<dd class="truncate text-right font-mono text-[11.5px]">
										{#if selectedProfile.config.sshEnabled}
											{selectedProfile.config.sshUser}@{selectedProfile.config
												.sshHost}:{selectedProfile.config.sshPort || CONNECTION_DEFAULTS.sshPort}
										{:else}
											Direct
										{/if}
									</dd>
								</div>
								<div class="flex items-start justify-between gap-3 py-2.5">
									<dt class="text-muted-foreground shrink-0">TLS mode</dt>
									<dd class="font-mono text-[11.5px]">
										{selectedProfile.config.sslMode || 'disable'}
									</dd>
								</div>
								<div class="flex items-start justify-between gap-3 py-2.5">
									<dt class="text-muted-foreground flex shrink-0 items-center gap-1.5">
										<KeyRound class="h-3.5 w-3.5 opacity-75" />
										Credentials
									</dt>
									<dd class="text-right text-[11.5px]">
										{selectedProfile.hasPassword ? 'Stored in OS keychain' : 'No stored password'}
									</dd>
								</div>
								{#if selectedProfile.config.tags?.length}
									<div class="py-2.5">
										<dt class="text-muted-foreground mb-1.5">Tags</dt>
										<dd class="flex flex-wrap gap-1">
											{#each selectedProfile.config.tags as tag (tag)}
												<span
													class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10.5px]"
												>
													{tag}
												</span>
											{/each}
										</dd>
									</div>
								{/if}
							</dl>
						</div>

						<div
							class="text-muted-foreground flex h-9 shrink-0 items-center justify-between border-t bg-[var(--surface-sunken)] px-4 font-mono text-[10.5px]"
						>
							<span>↑↓ Navigate · ↵ Connect</span>
							<span>/ Search · E Edit</span>
						</div>
					{:else}
						<div
							class="text-muted-foreground flex flex-1 items-center justify-center p-6 text-[12px]"
						>
							Select a connection to inspect its details.
						</div>
					{/if}
				</aside>
			</div>
		{/if}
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
