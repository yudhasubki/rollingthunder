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
		connectionEnvironmentOption,
		providerOption
	} from '$lib/config/application';
	import {
		BACKEND_RESTART_MESSAGE,
		hasBackendMethod,
		isBackendVersionMismatch
	} from '$lib/wails/backendCompatibility';
	import {
		ArrowLeft,
		AlertCircle,
		Check,
		Database,
		Loader2,
		Network,
		Pencil,
		Plus,
		Search,
		ShieldCheck,
		TableProperties,
		TerminalSquare,
		Workflow,
		X
	} from 'lucide-svelte';

	let profiles = $state<db.SavedConnection[]>([]);
	let searchQuery = $state('');
	let loadingProfiles = $state(false);
	let connectingId = $state<string | null>(null);
	let message = $state('');
	let messageLevel = $state<'info' | 'error' | 'success'>('info');
	let managerOpen = $state(false);
	let managerInitialId = $state<string | null>(null);
	let managerStartNew = $state(false);
	let diagnosticsOpen = $state(false);
	let connectionAttemptID = $state<string | null>(null);
	let connectionElapsedSeconds = $state(0);
	let cancellingConnection = $state(false);
	let stopConnectionElapsedTimer: (() => void) | null = null;

	const filteredProfiles = $derived(
		searchQuery.trim()
			? profiles.filter((profile) => {
					const config = profile.config;
					return `${config.name} ${config.driver || CONNECTION_DEFAULTS.provider} ${config.environment || ''} ${config.host} ${config.db} ${config.user} ${config.sshEnabled ? `ssh ${config.sshHost || ''} ${config.sshUser || ''}` : ''}`
						.toLowerCase()
						.includes(searchQuery.trim().toLowerCase());
				})
			: profiles
	);

	onMount(() => {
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
			profile.hasPassword ? 'Password secured by OS' : 'No stored password',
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
		message = `Connecting to ${profileEndpoint(profile)}. Automatic timeout after ${CONNECTION_TIMEOUT_SECONDS} seconds.`;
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

<div class="rt-connection-shell grid h-screen grid-cols-[minmax(400px,0.9fr)_minmax(560px,1.1fr)]">
	<section
		class="relative flex min-w-0 flex-col overflow-hidden border-r bg-[var(--surface-sunken)] p-8"
	>
		{#if connectionStore.connections.length > 0}
			<button
				type="button"
				class="rt-toolbar-button border-border absolute top-8 right-8 z-10 h-8 gap-1.5 px-2.5 text-[11px] font-semibold"
				onclick={() => goto('/workspace')}
			>
				<ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
				Workspace
			</button>
		{/if}

		<div class="relative my-auto max-w-[430px] py-10">
			<img
				src="/logo.png"
				alt={APPLICATION.name}
				width="96"
				height="96"
				fetchpriority="high"
				class="rt-brand-logo h-24 w-24"
			/>
			<div class="mt-5 text-[15px] font-bold tracking-[-0.02em]">{APPLICATION.name}</div>
			<h1 class="mt-6 text-[28px] leading-[1.18] font-bold tracking-[-0.035em]">
				Move through your databases without losing context.
			</h1>
			<p class="text-muted-foreground mt-4 max-w-sm text-[12px] leading-relaxed">
				Explore objects, inspect data, and run dialect-aware SQL across PostgreSQL, MySQL, MariaDB,
				SQL Server, Oracle, and SQLite from one desktop workspace.
			</p>

			<div class="mt-8 space-y-4">
				<div class="flex items-center gap-3">
					<span class="flex h-8 w-8 items-center justify-center rounded-lg border">
						<Workflow class="text-muted-foreground h-3.5 w-3.5" aria-hidden="true" />
					</span>
					<div>
						<div class="text-[12px] font-bold">Map the schema</div>
						<div class="text-muted-foreground mt-0.5 text-[11px]">
							See tables and foreign-key relationships together.
						</div>
					</div>
				</div>
				<div class="flex items-center gap-3">
					<span class="flex h-8 w-8 items-center justify-center rounded-lg border">
						<TableProperties class="text-muted-foreground h-3.5 w-3.5" aria-hidden="true" />
					</span>
					<div>
						<div class="text-[12px] font-bold">Inspect and edit data</div>
						<div class="text-muted-foreground mt-0.5 text-[11px]">
							Structure, rows, indexes, and DDL in one table view.
						</div>
					</div>
				</div>
				<div class="flex items-center gap-3">
					<span class="flex h-8 w-8 items-center justify-center rounded-lg border">
						<TerminalSquare class="text-muted-foreground h-3.5 w-3.5" aria-hidden="true" />
					</span>
					<div>
						<div class="text-[12px] font-bold">Connect privately over SSH</div>
						<div class="text-muted-foreground mt-0.5 text-[11px]">
							Strict host verification, OS keychain secrets, and SSH config import.
						</div>
					</div>
				</div>
			</div>
		</div>

		<footer
			class="text-muted-foreground relative flex items-center justify-between gap-3 text-[11px]"
		>
			<span class="flex items-center gap-2">
				<ShieldCheck class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				Connection profiles are stored locally on this device.
			</span>
			<button
				type="button"
				class="hover:text-foreground focus-visible:ring-ring shrink-0 rounded-sm underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				onclick={() => (diagnosticsOpen = true)}
			>
				Privacy & diagnostics
			</button>
		</footer>
	</section>

	<main
		id="main-content"
		tabindex="-1"
		class="flex min-w-0 flex-col overflow-hidden bg-[var(--surface-raised)]"
	>
		<div class="mx-auto flex h-full w-full max-w-[760px] flex-col px-8 py-8">
			<header class="flex shrink-0 items-end justify-between">
				<div>
					<h2 class="text-[20px] font-bold tracking-[-0.025em]">Choose a profile</h2>
					<p class="text-muted-foreground mt-1 text-[12px]">
						Connect to a saved database or add a new one.
					</p>
				</div>
				<span class="text-muted-foreground text-[11px]">
					{profiles.length}
					{profiles.length === 1 ? 'profile' : 'profiles'}
				</span>
			</header>

			<div class="mt-6 flex shrink-0 items-center gap-2">
				<div class="relative min-w-0 flex-1">
					<Search
						class="text-muted-foreground pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2"
						aria-hidden="true"
					/>
					<input
						type="search"
						aria-label="Filter connection profiles"
						class="rt-input h-9 w-full pr-3 pl-9 text-[12px]"
						placeholder="Filter by name, provider, host, SSH host, database, or user"
						bind:value={searchQuery}
					/>
				</div>
				<button
					type="button"
					class="rt-primary-button inline-flex h-9 shrink-0 items-center gap-2 rounded-md px-3.5 text-[12px] font-bold"
					onclick={openNewProfile}
				>
					<Plus class="h-3.5 w-3.5" aria-hidden="true" />
					Add connection
				</button>
			</div>

			{#if message}
				<div
					role="status"
					aria-live="polite"
					class="mt-3 flex shrink-0 items-center gap-2 text-[11px] {messageLevel === 'error'
						? 'text-danger-foreground'
						: 'text-muted-foreground'}"
				>
					{#if connectingId}
						<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
					{:else if messageLevel === 'error'}
						<AlertCircle class="h-3.5 w-3.5" aria-hidden="true" />
					{:else}
						<Check class="h-3.5 w-3.5" aria-hidden="true" />
					{/if}
					{message}
					{#if connectingId}
						<span class="font-mono text-[10px] tabular-nums">
							{connectionElapsedSeconds}s / {CONNECTION_TIMEOUT_SECONDS}s
						</span>
					{/if}
				</div>
			{/if}

			<div class="mt-5 min-h-0 flex-1 overflow-auto pr-1">
				{#if loadingProfiles}
					<div
						class="text-muted-foreground flex h-full items-center justify-center gap-2 text-[10px]"
					>
						<Loader2 class="h-4 w-4 animate-spin" />
						Loading connection profiles
					</div>
				{:else if filteredProfiles.length === 0}
					<div class="flex h-full min-h-64 items-center justify-center">
						<div class="text-muted-foreground max-w-xs text-center">
							<span class="mx-auto flex h-11 w-11 items-center justify-center rounded-xl border">
								<Database class="h-5 w-5" />
							</span>
							<h3 class="text-foreground mt-3 text-[11px] font-bold">
								{searchQuery ? 'No profiles match that filter' : 'No connections yet'}
							</h3>
							<p class="mt-1 text-[9px] leading-relaxed">
								{searchQuery
									? 'Try a different name, host, database, or user.'
									: 'Add your first database profile to open the workspace.'}
							</p>
							{#if !searchQuery}
								<button
									type="button"
									class="rt-primary-button mt-4 inline-flex h-8 items-center gap-2 rounded-md px-3 text-[9px] font-bold"
									onclick={openNewProfile}
								>
									<Plus class="h-3 w-3" />
									Add connection
								</button>
							{/if}
						</div>
					</div>
				{:else}
					<div class="space-y-2">
						{#each filteredProfiles as profile (profile.id)}
							{@const environment = connectionEnvironmentOption(profile.config.environment)}
							<article
								class="group flex min-h-[78px] items-center gap-3 rounded-lg border px-3.5 py-3 transition-colors hover:bg-[var(--surface-hover)]"
							>
								<span
									class="text-muted-foreground flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border bg-[var(--surface-raised)]"
								>
									<Database class="h-4 w-4" />
								</span>
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<h3 class="truncate text-[13px] font-bold">
											{profile.config.name || 'Unnamed profile'}
										</h3>
										{#if isConnected(profile)}
											<span
												class="text-success-foreground flex items-center gap-1 text-[10px] font-semibold"
											>
												<span class="bg-success h-1.5 w-1.5 rounded-full" aria-hidden="true"></span>
												Connected
											</span>
										{/if}
										<span
											class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px] font-semibold"
										>
											{providerName(profile)}
										</span>
										{#if profile.config.sshEnabled}
											<span
												class="border-info-border bg-info-soft text-info-foreground inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-semibold"
												title="Routed through SSH tunnel {profile.config.sshHost || ''}:{profile
													.config.sshPort || CONNECTION_DEFAULTS.sshPort}"
											>
												<Network class="h-3 w-3" aria-hidden="true" />
												SSH
											</span>
										{/if}
										<span
											class="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-semibold {environment.toneClass}"
											title={environment.description}
										>
											<span
												class="h-1.5 w-1.5 rounded-full {environment.dotClass}"
												aria-hidden="true"
											></span>
											{environment.label}
										</span>
									</div>
									<p class="text-muted-foreground mt-1 truncate font-mono text-[11px]">
										{profileEndpoint(profile)}
									</p>
									<p class="text-muted-foreground mt-1 text-[11px]">
										{profileSecurity(profile)}
									</p>
								</div>
								<div class="flex shrink-0 items-center gap-1">
									<button
										type="button"
										class="rt-toolbar-button h-8 w-8 opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
										onclick={() => editProfile(profile)}
										disabled={connectingId !== null}
										title="Edit profile"
										aria-label="Edit {profile.config.name || profile.config.db}"
									>
										<Pencil class="h-3.5 w-3.5" aria-hidden="true" />
									</button>
									<button
										type="button"
										class="rt-toolbar-button h-8 gap-1.5 px-3 text-[11px] font-bold {connectingId ===
										profile.id
											? 'border-danger-border bg-danger-soft text-danger-foreground hover:bg-danger-soft'
											: 'border-border'}"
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
