<script lang="ts">
	import { db } from '$lib/bindings/models';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import {
		APPLICATION,
		CONNECTION_DEFAULTS,
		DATABASE_PROVIDERS,
		connectionEnvironmentOption,
		type ProviderId
	} from '$lib/config/application';
	import { AlertCircle, Link2, Loader2, Network, Pencil, Plus, Waypoints, X } from 'lucide-svelte';

	interface Props {
		profiles: db.SavedConnection[];
		loading: boolean;
		connectingId: string | null;
		connectionElapsedSeconds: number;
		cancellingConnection: boolean;
		statusMessage: string;
		statusLevel: 'info' | 'error' | 'success';
		onDismissMessage: () => void;
		onNewConnection: (driver?: ProviderId | null, showUrlImport?: boolean) => void;
		onEditProfile: (profile: db.SavedConnection) => void;
		onConnectProfile: (profile: db.SavedConnection) => void;
		onCancelConnect: () => void;
		onOpenMCP: () => void;
	}

	let {
		profiles,
		loading,
		connectingId,
		connectionElapsedSeconds,
		cancellingConnection,
		statusMessage,
		statusLevel,
		onDismissMessage,
		onNewConnection,
		onEditProfile,
		onConnectProfile,
		onCancelConnect,
		onOpenMCP
	}: Props = $props();

	const isMac =
		typeof navigator !== 'undefined' &&
		/mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent);

	const recentProfiles = $derived(profiles.slice(0, 6));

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
</script>

<div class="flex min-h-0 flex-1 flex-col overflow-y-auto bg-[var(--background)]">
	<div class="mx-auto flex w-full max-w-[660px] flex-1 flex-col justify-center px-8 py-12">
		<div>
			<h1 class="text-foreground text-[22px] font-extrabold tracking-[-0.03em]">
				{APPLICATION.name}
			</h1>
			<p class="text-muted-foreground mt-1 text-[13px] leading-relaxed">
				Multi-engine database studio for SQL, Redis, MongoDB, and DynamoDB.
			</p>
		</div>

		<div class="mt-6 flex flex-wrap items-center gap-2">
			<button
				type="button"
				class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
				onclick={() => onNewConnection(null, false)}
			>
				<Plus class="h-3.5 w-3.5" aria-hidden="true" />
				<span>New connection</span>
			</button>
			<button
				type="button"
				class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
				onclick={() => onNewConnection(null, true)}
			>
				<Link2 class="h-3.5 w-3.5" aria-hidden="true" />
				<span>Paste URL</span>
			</button>
			<button
				type="button"
				class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
				onclick={onOpenMCP}
			>
				<Waypoints class="h-3.5 w-3.5" aria-hidden="true" />
				<span>AI MCP</span>
			</button>
		</div>

		{#if statusMessage}
			<div
				role="status"
				aria-live="polite"
				class="mt-5 flex items-center gap-2 rounded-md border px-3 py-2 text-[12px] {statusLevel ===
				'error'
					? 'border-danger-border bg-danger-soft text-danger-foreground'
					: 'border-border text-muted-foreground bg-[var(--surface-sunken)]'}"
			>
				{#if connectingId}
					<Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
				{:else if statusLevel === 'error'}
					<AlertCircle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				{/if}
				<span class="min-w-0 flex-1 break-words">{statusMessage}</span>
				{#if connectingId}
					<button
						type="button"
						class="text-danger-foreground shrink-0 cursor-pointer text-[11.5px] font-semibold hover:underline"
						onclick={onCancelConnect}
						disabled={cancellingConnection}
					>
						{cancellingConnection ? 'Cancelling…' : `Cancel (${connectionElapsedSeconds}s)`}
					</button>
				{:else}
					<button
						type="button"
						class="text-muted-foreground hover:text-foreground shrink-0 cursor-pointer rounded p-0.5"
						onclick={onDismissMessage}
						aria-label="Dismiss message"
					>
						<X class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				{/if}
			</div>
		{/if}

		{#if loading && profiles.length === 0}
			<div class="text-muted-foreground mt-8 flex items-center gap-2 text-[12px]">
				<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
				<span>Loading saved connections…</span>
			</div>
		{:else if recentProfiles.length > 0}
			<section class="mt-9" aria-label="Saved connections">
				<div class="mb-2 flex items-center justify-between">
					<h2 class="text-muted-foreground text-[11.5px] font-semibold">Saved connections</h2>
					{#if profiles.length > recentProfiles.length}
						<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
							Showing {recentProfiles.length} of {profiles.length}
						</span>
					{/if}
				</div>

				<div class="divide-y border-t border-b">
					{#each recentProfiles as profile (profile.id)}
						{@const env = connectionEnvironmentOption(profile.config.environment)}
						{@const isConnecting = connectingId === profile.id}
						<div
							class="group flex items-center gap-2 transition-colors hover:bg-[var(--surface-hover)]"
						>
							<button
								type="button"
								class="flex min-w-0 flex-1 cursor-pointer items-center gap-3 py-2.5 pr-1 pl-1 text-left disabled:opacity-55"
								disabled={connectingId !== null && !isConnecting}
								onclick={() => (isConnecting ? onCancelConnect() : onConnectProfile(profile))}
							>
								<span class="flex h-5 w-5 shrink-0 items-center justify-center">
									{#if isConnecting}
										<Loader2 class="text-primary h-4 w-4 animate-spin" aria-hidden="true" />
									{:else}
										<DatabaseIcon
											driver={profile.config.driver || CONNECTION_DEFAULTS.provider}
											class="h-4 w-4"
										/>
									{/if}
								</span>

								<span class="flex min-w-0 flex-1 items-center gap-1.5">
									<span class="text-foreground truncate text-[12.5px] font-semibold">
										{profile.config.name || 'Unnamed profile'}
									</span>
									{#if env.value !== 'unclassified'}
										<span
											class="shrink-0 rounded px-1.5 py-0.5 text-[10px] leading-none font-semibold {env.toneClass}"
										>
											{shortEnvLabel(env.value, env.label)}
										</span>
									{/if}
									{#if profile.config.sshEnabled}
										<span
											class="bg-info-soft text-info-foreground inline-flex shrink-0 items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] leading-none font-semibold"
										>
											<Network class="h-2.5 w-2.5" aria-hidden="true" />
											SSH
										</span>
									{/if}
								</span>

								<span
									class="text-muted-foreground hidden max-w-[200px] shrink-0 truncate font-mono text-[11px] sm:inline"
								>
									{#if isConnecting}
										{cancellingConnection
											? 'Cancelling…'
											: `Connecting · ${connectionElapsedSeconds}s`}
									{:else}
										{profileEndpoint(profile)}
									{/if}
								</span>
							</button>

							<button
								type="button"
								class="text-muted-foreground hover:text-foreground mr-1 flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded opacity-0 transition-opacity group-hover:opacity-100 hover:bg-[var(--surface-raised)] focus-visible:opacity-100"
								onclick={() => onEditProfile(profile)}
								disabled={connectingId !== null}
								title="Edit profile"
								aria-label="Edit {profile.config.name || profile.config.db}"
							>
								<Pencil class="h-3.5 w-3.5" aria-hidden="true" />
							</button>
						</div>
					{/each}
				</div>
			</section>
		{:else}
			<section class="mt-9" aria-label="Supported database engines">
				<h2 class="text-muted-foreground mb-2.5 text-[11.5px] font-semibold">
					Start with an engine
				</h2>
				<div class="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
					{#each DATABASE_PROVIDERS as provider (provider.id)}
						<button
							type="button"
							class="hover:border-border flex h-10 cursor-pointer items-center gap-2 rounded-md border border-transparent px-2.5 text-left text-[12px] font-medium transition-colors hover:bg-[var(--surface-hover)]"
							onclick={() => onNewConnection(provider.id, false)}
						>
							<DatabaseIcon driver={provider.id} class="h-4 w-4 shrink-0" />
							<span class="truncate">{provider.name}</span>
						</button>
					{/each}
				</div>
			</section>
		{/if}

		<div
			class="text-muted-foreground mt-8 flex flex-wrap items-center gap-x-4 gap-y-1 font-mono text-[11px]"
		>
			<span>{isMac ? '⌘K' : 'Ctrl+K'} Command palette</span>
			<span>{isMac ? '⌘N' : 'Ctrl+N'} New connection</span>
		</div>
	</div>
</div>
