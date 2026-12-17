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
		ArrowLeft,
		Check,
		Database,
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

	function profileEndpoint(profile: db.SavedConnection): string {
		if ((profile.config.driver || CONNECTION_DEFAULTS.provider) === 'sqlite') {
			return profile.config.db;
		}
		return `${profile.config.host}:${profile.config.port} / ${profile.config.db}`;
	}

	function providerName(profile: db.SavedConnection): string {
		if (profile.config.driver === 'mariadb') return 'MySQL / MariaDB';
		return providerOption(profile.config.driver).name;
	}

	function profileSecurity(profile: db.SavedConnection): string {
		if ((profile.config.driver || CONNECTION_DEFAULTS.provider) === 'sqlite') {
			return 'Local file · WAL · foreign keys on';
		}
		const parts = [
			profile.config.user || 'No username',
			profile.hasPassword ? 'Password secured' : 'No stored password',
			`TLS ${profile.config.sslMode || CONNECTION_DEFAULTS.sslMode}`
		];
		if (profile.config.sshEnabled) {
			parts.push(
				`SSH ${profile.config.sshHost || 'bastion'}:${profile.config.sshPort || CONNECTION_DEFAULTS.sshPort}`
			);
		}
		return parts.join(' · ');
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

<div class="rt-connection-shell flex h-screen w-full overflow-hidden">
	<aside
		class="flex w-[248px] shrink-0 flex-col border-r bg-[var(--sidebar)]"
		aria-label="Connection filters"
	>
		<div class="flex h-14 items-center gap-2.5 border-b px-4">
			<img
				src="/logo.png"
				alt={APPLICATION.name}
				width="28"
				height="28"
				fetchpriority="high"
				class="rt-brand-logo h-7 w-7 shrink-0"
			/>
			<div class="min-w-0">
				<div class="truncate text-[13px] font-bold tracking-[-0.015em]">{APPLICATION.name}</div>
				<div class="text-muted-foreground text-[11px]">Database studio</div>
			</div>
		</div>

		<nav class="flex-1 overflow-auto p-3" aria-label="Environment filters">
			<div class="text-muted-foreground mb-1.5 px-2.5 text-[11px] font-semibold">Environments</div>
			<div class="space-y-0.5">
				<button
					type="button"
					class="relative flex h-9 w-full items-center justify-between rounded-md px-2.5 text-[12px] font-medium transition-colors {environmentFilter ===
					'all'
						? 'bg-[var(--sidebar-accent)] font-semibold text-[var(--sidebar-accent-foreground)]'
						: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
					onclick={() => (environmentFilter = 'all')}
					aria-pressed={environmentFilter === 'all'}
				>
					{#if environmentFilter === 'all'}
						<span
							class="bg-primary absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r"
							aria-hidden="true"
						></span>
					{/if}
					<span>All profiles</span>
					<span class="font-mono text-[11px] tabular-nums">{environmentCounts.all}</span>
				</button>

				{#each CONNECTION_ENVIRONMENTS as env (env.value)}
					<button
						type="button"
						class="relative flex h-9 w-full items-center justify-between rounded-md px-2.5 text-[12px] font-medium transition-colors {environmentFilter ===
						env.value
							? 'bg-[var(--sidebar-accent)] font-semibold text-[var(--sidebar-accent-foreground)]'
							: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
						onclick={() => (environmentFilter = env.value)}
						aria-pressed={environmentFilter === env.value}
					>
						{#if environmentFilter === env.value}
							<span
								class="bg-primary absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r"
								aria-hidden="true"
							></span>
						{/if}
						<span class="flex items-center gap-2">
							<span class="h-2 w-2 rounded-full {env.dotClass}" aria-hidden="true"></span>
							<span>{env.label}</span>
						</span>
						<span class="font-mono text-[11px] tabular-nums"
							>{environmentCounts[env.value] || 0}</span
						>
					</button>
				{/each}
			</div>

			{#if connectionStore.connections.length > 0}
				<div class="mt-5 border-t pt-4">
					<button
						type="button"
						class="rt-toolbar-button border-border h-9 w-full justify-start gap-2 px-2.5 text-[12px] font-semibold"
						onclick={() => goto('/workspace')}
					>
						<ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
						Return to workspace ({connectionStore.connections.length})
					</button>
				</div>
			{/if}
		</nav>

		<footer class="space-y-2.5 border-t p-3">
			<div
				class="grid grid-cols-3 gap-1 rounded-md border bg-[var(--surface-sunken)] p-1"
				role="group"
				aria-label="Appearance"
			>
				<button
					type="button"
					class="flex h-7 items-center justify-center gap-1 rounded text-[11px] font-medium transition-colors {theme ===
					'light'
						? 'text-foreground bg-[var(--surface-raised)] font-semibold shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => setTheme('light')}
					aria-pressed={theme === 'light'}
				>
					<Sun class="h-3.5 w-3.5" aria-hidden="true" />
					Light
				</button>
				<button
					type="button"
					class="flex h-7 items-center justify-center gap-1 rounded text-[11px] font-medium transition-colors {theme ===
					'dark'
						? 'text-foreground bg-[var(--surface-raised)] font-semibold shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => setTheme('dark')}
					aria-pressed={theme === 'dark'}
				>
					<Moon class="h-3.5 w-3.5" aria-hidden="true" />
					Dark
				</button>
				<button
					type="button"
					class="flex h-7 items-center justify-center gap-1 rounded text-[11px] font-medium transition-colors {theme ===
					'system'
						? 'text-foreground bg-[var(--surface-raised)] font-semibold shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => setTheme('system')}
					aria-pressed={theme === 'system'}
				>
					<Monitor class="h-3.5 w-3.5" aria-hidden="true" />
					Auto
				</button>
			</div>

			<button
				type="button"
				class="text-muted-foreground hover:text-foreground flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-[11px] font-medium transition-colors hover:bg-[var(--surface-hover)]"
				onclick={() => (diagnosticsOpen = true)}
			>
				<ShieldCheck class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				<span>Local storage & diagnostics</span>
			</button>
		</footer>
	</aside>

	<main
		id="main-content"
		tabindex="-1"
		class="flex min-w-0 flex-1 flex-col overflow-hidden bg-[var(--background)]"
	>
		<header
			class="flex h-14 shrink-0 items-center justify-between gap-4 border-b bg-[var(--surface-raised)] px-6"
		>
			<div class="flex min-w-0 items-baseline gap-2.5">
				<h1 class="text-[16px] font-bold tracking-[-0.02em]">Connections</h1>
				<span class="text-muted-foreground font-mono text-[12px] tabular-nums">
					{filteredProfiles.length}
					{filteredProfiles.length === 1 ? 'profile' : 'profiles'}
				</span>
			</div>

			<div class="flex items-center gap-2.5">
				<div class="relative w-[290px]">
					<Search
						class="text-muted-foreground pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2"
						aria-hidden="true"
					/>
					<input
						type="search"
						aria-label="Filter connection profiles"
						class="rt-input h-9 w-full pr-3 pl-9 text-[12px]"
						placeholder="Filter by name, host, SSH, or database"
						bind:value={searchQuery}
					/>
				</div>
				<button
					type="button"
					class="rt-primary-button inline-flex h-9 shrink-0 items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold"
					onclick={openNewProfile}
				>
					<Plus class="h-4 w-4" aria-hidden="true" />
					New connection
				</button>
			</div>
		</header>

		{#if message}
			<div
				role="status"
				aria-live="polite"
				class="flex shrink-0 items-center gap-2 border-b px-6 py-2.5 text-[12px] font-medium {messageLevel ===
				'error'
					? 'border-danger-border bg-danger-soft text-danger-foreground'
					: messageLevel === 'success'
						? 'border-success-border bg-success-soft text-success-foreground'
						: 'text-muted-foreground bg-[var(--surface-sunken)]'}"
			>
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
		{/if}

		<div class="min-h-0 flex-1 overflow-auto p-6">
			{#if loadingProfiles}
				<div
					class="text-muted-foreground flex h-full items-center justify-center gap-2 text-[13px]"
				>
					<Loader2 class="h-4 w-4 animate-spin" aria-hidden="true" />
					Loading saved connection profiles
				</div>
			{:else if filteredProfiles.length === 0}
				<div class="flex h-full min-h-64 items-center justify-center">
					<div class="max-w-sm rounded-lg border bg-[var(--surface-raised)] p-6 text-center">
						<Database class="text-muted-foreground mx-auto h-6 w-6" aria-hidden="true" />
						<h2 class="text-foreground mt-3 text-[14px] font-bold">
							{searchQuery || environmentFilter !== 'all'
								? 'No matching connection profiles'
								: 'No saved connections yet'}
						</h2>
						<p class="text-muted-foreground mt-1.5 text-[12px] leading-relaxed">
							{searchQuery || environmentFilter !== 'all'
								? 'Clear the filter or switch environments to view other saved profiles.'
								: 'Create a database profile with direct TCP, TLS, or SSH tunnel forwarding.'}
						</p>
						<div class="mt-4 flex items-center justify-center gap-2">
							{#if searchQuery || environmentFilter !== 'all'}
								<button
									type="button"
									class="rt-toolbar-button border-border h-9 px-3 text-[12px] font-semibold"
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
								class="rt-primary-button inline-flex h-9 items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold"
								onclick={openNewProfile}
							>
								<Plus class="h-3.5 w-3.5" aria-hidden="true" />
								New connection
							</button>
						</div>
					</div>
				</div>
			{:else}
				<div class="mx-auto max-w-[920px] space-y-2">
					{#each filteredProfiles as profile (profile.id)}
						{@const environment = connectionEnvironmentOption(profile.config.environment)}
						<article
							class="group flex items-center gap-3.5 rounded-md border bg-[var(--surface-raised)] px-4 py-3.5 transition-colors hover:border-[var(--input)] hover:bg-[var(--surface-hover)]"
						>
							<DatabaseIcon
								driver={profile.config.driver || CONNECTION_DEFAULTS.provider}
								framed
								frameClass="h-9 w-9 rounded-md"
								class="h-5 w-5"
							/>
							<div class="min-w-0 flex-1">
								<div class="flex flex-wrap items-center gap-2">
									<h2 class="truncate text-[14px] font-bold tracking-[-0.01em]">
										{profile.config.name || 'Unnamed profile'}
									</h2>
									{#if isConnected(profile)}
										<span
											class="border-success-border bg-success-soft text-success-foreground inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-semibold"
										>
											<span class="bg-success h-1.5 w-1.5 rounded-full" aria-hidden="true"></span>
											Connected
										</span>
									{/if}
									<span
										class="bg-muted text-muted-foreground rounded px-2 py-0.5 text-[11px] font-semibold"
									>
										{providerName(profile)}
									</span>
									{#if profile.config.sshEnabled}
										<span
											class="border-info-border bg-info-soft text-info-foreground inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-semibold"
											title="Routed through SSH tunnel {profile.config.sshHost || ''}:{profile
												.config.sshPort || CONNECTION_DEFAULTS.sshPort}"
										>
											<Network class="h-3 w-3" aria-hidden="true" />
											SSH
										</span>
									{/if}
									{#if profile.config.accessMode === 'read-only'}
										<span
											class="text-muted-foreground inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-medium"
										>
											<Lock class="h-3 w-3" aria-hidden="true" />
											Read only
										</span>
									{/if}
									<span
										class="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[11px] font-semibold {environment.toneClass}"
										title={environment.description}
									>
										<span class="h-1.5 w-1.5 rounded-full {environment.dotClass}" aria-hidden="true"
										></span>
										{environment.label}
									</span>
								</div>
								<p class="text-foreground/85 mt-1.5 truncate font-mono text-[12px]">
									{profileEndpoint(profile)}
								</p>
								<p class="text-muted-foreground mt-0.5 truncate text-[11px]">
									{profileSecurity(profile)}
								</p>
							</div>

							<div class="flex shrink-0 items-center gap-2">
								<button
									type="button"
									class="rt-toolbar-button border-border h-9 gap-1.5 px-3 text-[12px] font-medium"
									onclick={() => editProfile(profile)}
									disabled={connectingId !== null}
									title="Edit profile"
									aria-label="Edit {profile.config.name || profile.config.db}"
								>
									<Pencil class="h-3.5 w-3.5" aria-hidden="true" />
									Edit
								</button>
								<button
									type="button"
									class="h-9 min-w-[92px] gap-1.5 rounded-md px-3.5 text-[12px] font-semibold {connectingId ===
									profile.id
										? 'border-danger-border bg-danger-soft text-danger-foreground inline-flex items-center justify-center border'
										: 'rt-primary-button inline-flex items-center justify-center'}"
									onclick={() =>
										connectingId === profile.id
											? cancelProfileConnection()
											: connectProfile(profile)}
									disabled={(connectingId !== null && connectingId !== profile.id) ||
										cancellingConnection}
								>
									{#if connectingId === profile.id}
										{#if cancellingConnection}
											<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
											Cancelling
										{:else}
											<X class="h-3.5 w-3.5" aria-hidden="true" />
											Cancel · {connectionElapsedSeconds}s
										{/if}
									{:else}
										Connect
									{/if}
								</button>
							</div>
						</article>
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
</div>
