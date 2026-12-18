<script lang="ts">
	import { db } from '$lib/bindings/models';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import { CONNECTION_DEFAULTS, connectionEnvironmentOption } from '$lib/config/application';
	import {
		ChevronDown,
		ChevronRight,
		Folder,
		Loader2,
		Network,
		Pencil,
		Plus,
		RefreshCw,
		Search,
		Unplug,
		X
	} from 'lucide-svelte';

	interface Props {
		profiles: db.SavedConnection[];
		loading: boolean;
		connectingId: string | null;
		connectionElapsedSeconds: number;
		cancellingConnection: boolean;
		onRefresh: () => void;
		onNewConnection: () => void;
		onEditProfile: (profile: db.SavedConnection) => void;
		onConnectProfile: (profile: db.SavedConnection) => void;
		onCancelConnect: () => void;
		onSwitchActiveConnection: (connectionId: string) => void;
	}

	let {
		profiles,
		loading,
		connectingId,
		connectionElapsedSeconds,
		cancellingConnection,
		onRefresh,
		onNewConnection,
		onEditProfile,
		onConnectProfile,
		onCancelConnect,
		onSwitchActiveConnection
	}: Props = $props();

	let searchQuery = $state('');
	let collapsedFolders = $state<Record<string, boolean>>({});

	const filteredProfiles = $derived.by(() => {
		const q = searchQuery.trim().toLowerCase();
		if (!q) return profiles;
		return profiles.filter((profile) => {
			const c = profile.config;
			return `${c.name} ${c.driver || CONNECTION_DEFAULTS.provider} ${c.environment || ''} ${c.host} ${c.db} ${c.folder || ''} ${(c.tags || []).join(' ')} ${c.sshEnabled ? `ssh ${c.sshHost || ''}` : ''}`
				.toLowerCase()
				.includes(q);
		});
	});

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

	function findSession(profile: db.SavedConnection) {
		return (
			connectionStore.connections.find(
				(connection) =>
					connection.profileId === profile.id ||
					(connection.name === profile.config.name &&
						connection.driver === (profile.config.driver || CONNECTION_DEFAULTS.provider) &&
						connection.host === profile.config.host &&
						connection.database === profile.config.db)
			) ?? null
		);
	}

	function profileEndpoint(profile: db.SavedConnection): string {
		const driver = profile.config.driver || CONNECTION_DEFAULTS.provider;
		if (driver === 'sqlite') return profile.config.db;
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

	function shortEnvLabel(value: string, fallback: string): string {
		if (value === 'production') return 'Prod';
		if (value === 'development') return 'Dev';
		return fallback;
	}

	function toggleFolder(name: string) {
		collapsedFolders = {
			...collapsedFolders,
			[name]: !collapsedFolders[name]
		};
	}

	async function handleDisconnect(connectionId: string, event: MouseEvent) {
		event.stopPropagation();
		const disconnected = await connectionStore.disconnectConnection(connectionId);
		if (disconnected) {
			tabsStore.closeConnectionTabs(connectionId);
			window.dispatchEvent(new CustomEvent('connection-switched'));
		}
	}
</script>

<aside
	class="flex h-full w-[264px] shrink-0 flex-col border-r bg-[var(--sidebar)]"
	aria-label="Connections explorer"
>
	<div class="flex h-10 shrink-0 items-center justify-between gap-2 border-b px-3">
		<div class="flex min-w-0 items-center gap-1.5">
			<span class="text-foreground truncate text-[12px] font-semibold tracking-[-0.01em]">
				Connections
			</span>
			<span
				class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums"
			>
				{profiles.length}
			</span>
		</div>
		<div class="flex items-center gap-0.5">
			<button
				type="button"
				class="rt-toolbar-button h-7 w-7 cursor-pointer"
				onclick={onNewConnection}
				title="New connection (Ctrl+N)"
				aria-label="New connection"
			>
				<Plus class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
			<button
				type="button"
				class="rt-toolbar-button h-7 w-7 cursor-pointer"
				onclick={onRefresh}
				disabled={loading}
				title="Refresh saved connections"
				aria-label="Refresh saved connections"
			>
				<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" aria-hidden="true" />
			</button>
		</div>
	</div>

	{#if profiles.length > 0}
		<div class="shrink-0 border-b px-2.5 py-2">
			<div class="relative">
				<Search
					class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
					aria-hidden="true"
				/>
				<input
					type="search"
					aria-label="Filter connections"
					class="rt-input h-7 w-full pr-2.5 pl-8 text-[11.5px]"
					placeholder="Filter connections…"
					bind:value={searchQuery}
				/>
			</div>
		</div>
	{/if}

	<div class="min-h-0 flex-1 overflow-y-auto px-1.5 py-2">
		{#if loading && profiles.length === 0}
			<div class="text-muted-foreground flex items-center justify-center gap-2 py-8 text-[12px]">
				<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
				<span>Loading profiles…</span>
			</div>
		{:else if profiles.length === 0}
			<div class="px-3 py-8 text-center">
				<p class="text-foreground text-[12px] font-semibold">No saved connections</p>
				<p class="text-muted-foreground mt-1 text-[11.5px] leading-relaxed">
					Add your first database profile to browse tables, keys, and queries here.
				</p>
				<button
					type="button"
					class="rt-secondary-button mt-3 inline-flex h-7 cursor-pointer items-center gap-1.5 px-2.5 text-[11.5px] font-semibold"
					onclick={onNewConnection}
				>
					<Plus class="h-3.5 w-3.5" aria-hidden="true" />
					<span>New connection</span>
				</button>
			</div>
		{:else if filteredProfiles.length === 0}
			<div class="px-3 py-8 text-center">
				<p class="text-muted-foreground text-[12px]">No matching connections</p>
				<button
					type="button"
					class="text-primary mt-2 cursor-pointer text-[11.5px] font-medium hover:underline"
					onclick={() => (searchQuery = '')}
				>
					Clear filter
				</button>
			</div>
		{:else}
			<div class="space-y-2.5">
				{#each groupedProfiles as group (group.name)}
					{@const collapsed = Boolean(collapsedFolders[group.name])}
					<div>
						<button
							type="button"
							class="text-muted-foreground hover:text-foreground flex h-6 w-full cursor-pointer items-center gap-1 rounded px-1.5 text-left text-[11px] font-semibold transition-colors hover:bg-[var(--surface-hover)]"
							onclick={() => toggleFolder(group.name)}
							aria-expanded={!collapsed}
						>
							{#if collapsed}
								<ChevronRight class="h-3 w-3 shrink-0 opacity-75" aria-hidden="true" />
							{:else}
								<ChevronDown class="h-3 w-3 shrink-0 opacity-75" aria-hidden="true" />
							{/if}
							<Folder class="h-3 w-3 shrink-0 opacity-70" aria-hidden="true" />
							<span class="min-w-0 flex-1 truncate">{group.name}</span>
							<span class="font-mono text-[10px] font-normal tabular-nums opacity-70">
								{group.items.length}
							</span>
						</button>

						{#if !collapsed}
							<div class="mt-0.5 space-y-0.5">
								{#each group.items as profile (profile.id)}
									{@const session = findSession(profile)}
									{@const isActiveSession = Boolean(session?.isActive)}
									{@const isConnecting = connectingId === profile.id}
									{@const env = connectionEnvironmentOption(profile.config.environment)}
									<div
										class="group relative flex items-center rounded-md transition-colors {isActiveSession
											? 'bg-[var(--brand-soft)]'
											: 'hover:bg-[var(--surface-hover)]'}"
									>
										<button
											type="button"
											class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 py-1.5 pr-1 pl-2 text-left disabled:opacity-55"
											disabled={connectingId !== null && !isConnecting}
											onclick={() => {
												if (isConnecting) {
													onCancelConnect();
												} else if (session) {
													onSwitchActiveConnection(session.id);
												} else {
													onConnectProfile(profile);
												}
											}}
											title={session
												? `Switch to ${profile.config.name || profile.config.db}`
												: `Connect to ${profile.config.name || profile.config.db}`}
										>
											<span class="flex h-4.5 w-4.5 shrink-0 items-center justify-center">
												{#if isConnecting}
													<Loader2
														class="text-primary h-3.5 w-3.5 animate-spin"
														aria-hidden="true"
													/>
												{:else}
													<DatabaseIcon
														driver={profile.config.driver || CONNECTION_DEFAULTS.provider}
														class="h-4 w-4"
													/>
												{/if}
											</span>

											<span class="min-w-0 flex-1">
												<span class="flex items-center gap-1.5">
													<span
														class="truncate text-[12px] {isActiveSession
															? 'text-foreground font-semibold'
															: 'text-foreground font-medium'}"
													>
														{profile.config.name || 'Unnamed profile'}
													</span>
													{#if session}
														<span
															class="bg-success-soft text-success-foreground shrink-0 rounded px-1 py-0.5 text-[10px] leading-none font-semibold"
														>
															Live
														</span>
													{/if}
												</span>
												<span class="mt-0.5 flex items-center gap-1.5">
													{#if env.value !== 'unclassified'}
														<span
															class="shrink-0 rounded px-1 py-0.5 text-[10px] leading-none font-semibold {env.toneClass}"
														>
															{shortEnvLabel(env.value, env.label)}
														</span>
													{/if}
													{#if profile.config.sshEnabled}
														<span
															class="bg-info-soft text-info-foreground inline-flex shrink-0 items-center gap-0.5 rounded px-1 py-0.5 text-[10px] leading-none font-semibold"
															title={`SSH via ${profile.config.sshHost || 'tunnel'}`}
														>
															<Network class="h-2.5 w-2.5" aria-hidden="true" />
															SSH
														</span>
													{/if}
													<span
														class="text-muted-foreground min-w-0 truncate font-mono text-[10.5px]"
													>
														{#if isConnecting}
															{cancellingConnection
																? 'Cancelling…'
																: `Connecting · ${connectionElapsedSeconds}s`}
														{:else}
															{profileEndpoint(profile)}
														{/if}
													</span>
												</span>
											</span>
										</button>

										<div
											class="flex shrink-0 items-center gap-0.5 pr-1 {isConnecting
												? 'opacity-100'
												: 'opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100'}"
										>
											{#if isConnecting}
												<button
													type="button"
													class="text-danger-foreground hover:bg-danger-soft flex h-6 w-6 cursor-pointer items-center justify-center rounded"
													onclick={onCancelConnect}
													disabled={cancellingConnection}
													title="Cancel connection"
													aria-label="Cancel connection"
												>
													<X class="h-3.5 w-3.5" aria-hidden="true" />
												</button>
											{:else}
												<button
													type="button"
													class="text-muted-foreground hover:text-foreground flex h-6 w-6 cursor-pointer items-center justify-center rounded hover:bg-[var(--surface-raised)]"
													onclick={() => onEditProfile(profile)}
													disabled={connectingId !== null}
													title="Edit profile"
													aria-label="Edit {profile.config.name || profile.config.db}"
												>
													<Pencil class="h-3 w-3" aria-hidden="true" />
												</button>
												{#if session}
													<button
														type="button"
														class="text-muted-foreground hover:bg-danger-soft hover:text-danger-foreground flex h-6 w-6 cursor-pointer items-center justify-center rounded"
														onclick={(e) => void handleDisconnect(session.id, e)}
														title="Disconnect"
														aria-label="Disconnect {profile.config.name || profile.config.db}"
													>
														<Unplug class="h-3 w-3" aria-hidden="true" />
													</button>
												{/if}
											{/if}
										</div>
									</div>
								{/each}
							</div>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
	</div>
</aside>
