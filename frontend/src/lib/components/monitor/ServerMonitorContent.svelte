<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import {
		Activity,
		AlertCircle,
		Clock3,
		Database,
		Loader2,
		Pause,
		Play,
		Radio,
		RefreshCw,
		Send,
		Server,
		Square,
		Terminal,
		Trash2,
		Users
	} from 'lucide-svelte';
	import {
		GetServerTelemetry,
		PollRedisPubSub,
		PublishRedisMessage,
		StartRedisPubSub,
		StopRedisPubSub
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import type { database } from '$lib/bindings/models';
	import type { Tab } from '$lib/models/Tab';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { createServiceError } from '$lib/errors/service';
	import { addConsoleLog } from '$lib/stores/status.svelte';
	import LiveMetricChart, { type MetricPoint } from '$lib/components/ui/LiveMetricChart.svelte';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';

	interface Props {
		tab: Tab;
		active?: boolean;
		onOpenDatabaseTools?: () => void;
	}

	let { tab, active = true, onOpenDatabaseTools }: Props = $props();

	const MAX_POINTS = 60;

	let telemetry = $state<database.ServerTelemetry | null>(null);
	let loading = $state(false);
	let refreshing = $state(false);
	let error = $state('');
	let intervalSeconds = $state<number>(2);
	let activeSection = $state<'overview' | 'pubsub' | 'slowlog' | 'clients' | 'info'>(
		tab.monitorSection || 'overview'
	);

	$effect(() => {
		if (tab.monitorSection) {
			activeSection = tab.monitorSection;
		}
	});

	// Rolling time-series history
	let opsSeries = $state<MetricPoint[]>([]);
	let memSeries = $state<MetricPoint[]>([]);
	let clientsSeries = $state<MetricPoint[]>([]);
	let hitRateSeries = $state<MetricPoint[]>([]);
	let activeSessionsSeries = $state<MetricPoint[]>([]);
	let waitingSessionsSeries = $state<MetricPoint[]>([]);
	let latencySeries = $state<MetricPoint[]>([]);

	// Filters for tables
	let slowlogFilter = $state('');
	let clientFilter = $state('');
	let infoSection = $state('server');
	let infoFilter = $state('');

	// Pub/Sub Workbench state (Redis/Valkey)
	let subChannel = $state('*');
	let subPattern = $state(true);
	let pubsubSessionId = $state<string | null>(null);
	let pubsubActive = $state(false);
	let pubsubPaused = $state(false);
	let pubsubLastId = $state(0);
	let pubsubMessages = $state<database.RedisPubSubMessage[]>([]);
	let pubsubError = $state('');
	let pubChannel = $state('events:demo');
	let pubPayload = $state('{"event":"ping"}');
	let pubStatus = $state('');
	let publishing = $state(false);

	const connection = $derived(
		connectionStore.connections.find((c) => c.id === tab.connectionId) ??
			connectionStore.activeConnection
	);
	const isRedis = $derived(
		(connection?.driver || telemetry?.engine || '').toLowerCase() === 'redis'
	);
	const writeBlocked = $derived(Boolean(connection?.readOnly && !connection?.writeUnlocked));

	const infoSectionNames = $derived(
		telemetry?.infoSections ? Object.keys(telemetry.infoSections).sort() : []
	);
	const filteredInfoEntries = $derived.by(() => {
		const map = telemetry?.infoSections?.[infoSection];
		if (!map) return [];
		const q = infoFilter.trim().toLowerCase();
		return Object.entries(map)
			.filter(([k, v]) => !q || `${k} ${v}`.toLowerCase().includes(q))
			.sort((a, b) => a[0].localeCompare(b[0]));
	});

	const filteredSlowlog = $derived.by(() => {
		const list = telemetry?.slowlog ?? [];
		const q = slowlogFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((item) =>
			`${item.command} ${item.clientAddr} ${item.clientName}`.toLowerCase().includes(q)
		);
	});

	const filteredClients = $derived.by(() => {
		const list = telemetry?.clients ?? [];
		const q = clientFilter.trim().toLowerCase();
		if (!q) return list;
		return list.filter((item) =>
			`${item.id} ${item.addr} ${item.name} ${item.cmd} ${item.flags}`.toLowerCase().includes(q)
		);
	});

	function formatBytes(bytes: number): string {
		if (!bytes || bytes <= 0) return '0 B';
		const units = ['B', 'KB', 'MB', 'GB', 'TB'];
		let v = bytes;
		let idx = 0;
		while (v >= 1024 && idx < units.length - 1) {
			v /= 1024;
			idx++;
		}
		return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[idx]}`;
	}

	function formatUptime(seconds: number): string {
		if (!seconds || seconds <= 0) return '0s';
		const days = Math.floor(seconds / 86400);
		const hrs = Math.floor((seconds % 86400) / 3600);
		const mins = Math.floor((seconds % 3600) / 60);
		if (days > 0) return `${days}d ${hrs}h`;
		if (hrs > 0) return `${hrs}h ${mins}m`;
		return `${mins}m ${seconds % 60}s`;
	}

	function timeTickLabel(iso: string): string {
		const d = iso ? new Date(iso) : new Date();
		return d.toLocaleTimeString([], {
			hour12: false,
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
	}

	function appendPoint(list: MetricPoint[], point: MetricPoint): MetricPoint[] {
		const next = [...list, point];
		return next.length > MAX_POINTS ? next.slice(next.length - MAX_POINTS) : next;
	}

	function clearHistory() {
		opsSeries = [];
		memSeries = [];
		clientsSeries = [];
		hitRateSeries = [];
		activeSessionsSeries = [];
		waitingSessionsSeries = [];
		latencySeries = [];
	}

	async function fetchTelemetry(silent = false) {
		const connId = tab.connectionId || connection?.id;
		if (!connId || refreshing) return;
		refreshing = true;
		if (!silent && !telemetry) loading = true;
		try {
			const res = await GetServerTelemetry(connId);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not fetch server telemetry');
			}
			const snap = res.data;
			if (!snap) return;
			telemetry = snap;
			error = '';

			const label = timeTickLabel(snap.capturedAt);
			opsSeries = appendPoint(opsSeries, { label, value: snap.opsPerSec || 0 });
			memSeries = appendPoint(memSeries, {
				label,
				value: Math.round(((snap.usedMemoryBytes || 0) / (1024 * 1024)) * 100) / 100
			});
			clientsSeries = appendPoint(clientsSeries, { label, value: snap.connectedClients || 0 });
			hitRateSeries = appendPoint(hitRateSeries, { label, value: snap.hitRatePercent || 0 });
			activeSessionsSeries = appendPoint(activeSessionsSeries, {
				label,
				value: snap.activeSessions || 0
			});
			waitingSessionsSeries = appendPoint(waitingSessionsSeries, {
				label,
				value: snap.waitingSessions || 0
			});
			latencySeries = appendPoint(latencySeries, { label, value: snap.latencyMs || 0 });

			if (snap.infoSections && !snap.infoSections[infoSection]) {
				const firstSec = Object.keys(snap.infoSections)[0];
				if (firstSec) infoSection = firstSec;
			}
		} catch (e: any) {
			error = e?.message || 'Could not fetch server telemetry';
		} finally {
			loading = false;
			refreshing = false;
		}
	}

	// Telemetry polling effect
	$effect(() => {
		const connId = tab.connectionId;
		if (!connId) return;
		untrack(() => {
			void fetchTelemetry();
		});
	});

	$effect(() => {
		const secs = intervalSeconds;
		if (!active || secs <= 0) return;
		const timer = globalThis.setInterval(() => {
			if (typeof document !== 'undefined' && document.hidden) return;
			untrack(() => {
				void fetchTelemetry(true);
			});
		}, secs * 1000);
		return () => globalThis.clearInterval(timer);
	});

	// Pub/Sub polling effect
	$effect(() => {
		const sid = pubsubSessionId;
		if (!active || !sid || !pubsubActive) return;
		const timer = globalThis.setInterval(async () => {
			if (typeof document !== 'undefined' && document.hidden) return;
			try {
				const res = await PollRedisPubSub(sid, pubsubLastId);
				if (res.data) {
					pubsubActive = res.data.active;
					if (res.data.error) pubsubError = res.data.error;
					if (res.data.lastId > pubsubLastId) pubsubLastId = res.data.lastId;
					if (!pubsubPaused && res.data.messages?.length) {
						pubsubMessages = [...res.data.messages.reverse(), ...pubsubMessages].slice(0, 300);
					}
				}
			} catch {
				// Ignore transient poll errors while stopping
			}
		}, 600);
		return () => globalThis.clearInterval(timer);
	});

	async function startSubscription() {
		const connId = tab.connectionId || connection?.id;
		if (!connId || !subChannel.trim()) return;
		pubsubError = '';
		try {
			if (pubsubSessionId) {
				await StopRedisPubSub(pubsubSessionId);
				pubsubSessionId = null;
			}
			const res = await StartRedisPubSub(connId, subChannel.trim(), subPattern);
			if (res.errors?.length || !res.data) {
				throw createServiceError(res.errors?.[0], 'Failed to subscribe');
			}
			pubsubSessionId = res.data;
			pubsubActive = true;
			pubsubLastId = 0;
			addConsoleLog(
				`Subscribed to ${subPattern ? 'pattern' : 'channel'} "${subChannel.trim()}"`,
				'info'
			);
		} catch (e: any) {
			pubsubError = e?.message || 'Could not start subscription';
		}
	}

	async function stopSubscription() {
		if (!pubsubSessionId) return;
		const sid = pubsubSessionId;
		pubsubSessionId = null;
		pubsubActive = false;
		await StopRedisPubSub(sid).catch(() => {});
	}

	async function publishNow() {
		const connId = tab.connectionId || connection?.id;
		if (!connId || !pubChannel.trim() || publishing) return;
		publishing = true;
		pubStatus = '';
		pubsubError = '';
		try {
			const res = await PublishRedisMessage(connId, pubChannel.trim(), pubPayload);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Failed to publish message');
			}
			const count = res.data ?? 0;
			pubStatus = `Published to ${count} subscriber${count === 1 ? '' : 's'}`;
		} catch (e: any) {
			pubsubError = e?.message || 'Failed to publish message';
		} finally {
			publishing = false;
		}
	}

	onDestroy(() => {
		if (pubsubSessionId) {
			void StopRedisPubSub(pubsubSessionId).catch(() => {});
		}
	});
</script>

<div class="flex h-full min-h-0 flex-col bg-[var(--background)]">
	<!-- Top Monitor Header -->
	<div
		class="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b bg-[var(--surface-raised)] px-5 py-2.5"
	>
		<div class="flex min-w-0 items-center gap-2.5">
			<DatabaseIcon
				driver={connection?.driver || telemetry?.engine || 'postgres'}
				class="h-5 w-5 shrink-0"
			/>
			<div class="min-w-0">
				<div class="flex items-center gap-2">
					<h2 class="truncate text-[13.5px] font-bold tracking-[-0.015em]">
						{connection?.name || telemetry?.displayName || 'Server monitor'}
					</h2>
					{#if telemetry?.version}
						<span
							class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10.5px]"
						>
							{telemetry.displayName}
							{telemetry.version}
						</span>
					{/if}
					{#if telemetry?.role}
						<span
							class="border-info-border bg-info-soft text-info-foreground rounded border px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase"
						>
							{telemetry.role}
						</span>
					{/if}
					{#if telemetry?.uptimeSeconds}
						<span
							class="text-muted-foreground hidden items-center gap-1 font-mono text-[11px] sm:inline-flex"
						>
							<Clock3 class="h-3 w-3" />
							Up {formatUptime(telemetry.uptimeSeconds)}
						</span>
					{/if}
				</div>
				<div class="text-muted-foreground mt-0.5 flex items-center gap-2 font-mono text-[11px]">
					<span
						class="inline-flex items-center rounded px-1.5 py-0.5 text-[10.5px] leading-none font-semibold {intervalSeconds >
						0
							? 'bg-success-soft text-success-foreground'
							: 'bg-muted text-muted-foreground'}"
					>
						{intervalSeconds > 0 ? `Live · ${intervalSeconds}s` : 'Paused'}
					</span>
					{#if telemetry}
						<span class="opacity-45">·</span>
						<span>Ping {telemetry.latencyMs.toFixed(1)} ms</span>
						<span class="opacity-45">·</span>
						<span>{opsSeries.length} samples</span>
					{/if}
				</div>
			</div>
		</div>

		<div class="flex items-center gap-1.5">
			<div
				class="flex items-center gap-0.5 rounded-md border bg-[var(--surface-sunken)] p-0.5"
				role="group"
				aria-label="Monitor refresh interval"
			>
				{#each [{ value: 2, label: '2s' }, { value: 5, label: '5s' }, { value: 10, label: '10s' }, { value: 0, label: 'Pause' }] as opt (opt.value)}
					<button
						type="button"
						class="h-7 cursor-pointer rounded px-2 text-[11px] font-medium transition-colors {intervalSeconds ===
						opt.value
							? 'text-foreground bg-[var(--surface-raised)] font-semibold'
							: 'text-muted-foreground hover:text-foreground'}"
						aria-pressed={intervalSeconds === opt.value}
						onclick={() => (intervalSeconds = opt.value)}
					>
						{opt.label}
					</button>
				{/each}
			</div>

			<button
				type="button"
				class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-2.5 text-[11.5px] font-medium"
				onclick={() => fetchTelemetry()}
				disabled={refreshing}
				title="Refresh now"
			>
				<RefreshCw class="h-3.5 w-3.5 {refreshing ? 'animate-spin' : ''}" />
				Refresh
			</button>

			<button
				type="button"
				class="rt-toolbar-button h-8 w-8 cursor-pointer"
				onclick={clearHistory}
				title="Clear chart history"
				aria-label="Clear chart history"
			>
				<Trash2 class="h-3.5 w-3.5" />
			</button>
		</div>
	</div>

	{#if error}
		<div
			role="alert"
			class="border-danger-border bg-danger-soft text-danger-foreground flex shrink-0 items-center gap-2 border-b px-5 py-2 text-[12px]"
		>
			<AlertCircle class="h-4 w-4 shrink-0" />
			<span>{error}</span>
		</div>
	{/if}

	<div class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
		{#if loading && !telemetry}
			<div class="text-muted-foreground flex h-64 items-center justify-center gap-2 text-[13px]">
				<Loader2 class="h-4 w-4 animate-spin" />
				Collecting live server metrics…
			</div>
		{:else if telemetry}
			<!-- Live Time-Series Charts (2x2 Grid) -->
			{#if isRedis}
				<section
					class="grid grid-cols-1 gap-3 xl:grid-cols-2"
					aria-label="Live Redis telemetry charts"
				>
					<LiveMetricChart
						title="Throughput (Ops / sec)"
						valueLabel={`${Math.round(telemetry.opsPerSec).toLocaleString()} ops/s`}
						subtitle={`Ping ${telemetry.latencyMs.toFixed(1)} ms`}
						points={opsSeries}
						unit="ops/s"
						tone="primary"
					/>
					<LiveMetricChart
						title="Used Memory"
						valueLabel={formatBytes(telemetry.usedMemoryBytes)}
						subtitle={telemetry.maxMemoryBytes > 0
							? `Max ${formatBytes(telemetry.maxMemoryBytes)}`
							: `Peak ${formatBytes(telemetry.peakMemoryBytes)}`}
						points={memSeries}
						unit="MB"
						tone="info"
					/>
					<LiveMetricChart
						title="Connected Clients"
						valueLabel={telemetry.connectedClients.toLocaleString()}
						subtitle={telemetry.blockedClients > 0
							? `${telemetry.blockedClients} blocked`
							: '0 blocked'}
						points={clientsSeries}
						unit="clients"
						tone="warning"
					/>
					<LiveMetricChart
						title="Cache Hit Ratio"
						valueLabel={telemetry.hasHitRate ? `${telemetry.hitRatePercent.toFixed(1)}%` : 'N/A'}
						subtitle={`${telemetry.keyspaceHits.toLocaleString()} hits · ${telemetry.keyspaceMisses.toLocaleString()} misses`}
						points={hitRateSeries}
						unit="%"
						tone="success"
						fixedMin={0}
						fixedMax={100}
					/>
				</section>
			{:else}
				<section
					class="grid grid-cols-1 gap-3 xl:grid-cols-2"
					aria-label="Live server telemetry charts"
				>
					<LiveMetricChart
						title="Active Sessions"
						valueLabel={telemetry.activeSessions.toLocaleString()}
						subtitle={`${telemetry.idleSessions} idle`}
						points={activeSessionsSeries}
						unit="active"
						tone="primary"
					/>
					<LiveMetricChart
						title="Total Connections"
						valueLabel={telemetry.totalSessions.toLocaleString()}
						subtitle={telemetry.displayName}
						points={clientsSeries}
						unit="sessions"
						tone="info"
					/>
					<LiveMetricChart
						title="Waiting / Blocked"
						valueLabel={telemetry.waitingSessions.toLocaleString()}
						subtitle="Lock or I/O waits"
						points={waitingSessionsSeries}
						unit="waiting"
						tone="warning"
					/>
					<LiveMetricChart
						title="Ping Latency"
						valueLabel={`${telemetry.latencyMs.toFixed(2)} ms`}
						subtitle="Round-trip health probe"
						points={latencySeries}
						unit="ms"
						tone="success"
					/>
				</section>
			{/if}

			<!-- Redis Deep Operational Workbench -->
			{#if isRedis}
				<div class="mt-5">
					<div class="flex flex-wrap items-center justify-between gap-2 border-b pb-2">
						<div
							class="flex flex-wrap items-center gap-1"
							role="tablist"
							aria-label="Redis monitor views"
						>
							{#each [{ id: 'overview', label: 'Overview & Keyspace', icon: Database, count: telemetry.keyspaces?.length ?? 0 }, { id: 'pubsub', label: 'Pub/Sub', icon: Radio, count: pubsubMessages.length }, { id: 'slowlog', label: 'Slowlog', icon: Clock3, count: telemetry.slowlog?.length ?? 0 }, { id: 'clients', label: 'Clients', icon: Users, count: telemetry.clients?.length ?? 0 }, { id: 'info', label: 'INFO Explorer', icon: Terminal, count: infoSectionNames.length }] as sec (sec.id)}
								<button
									type="button"
									role="tab"
									aria-selected={activeSection === sec.id}
									class="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-[12px] font-medium transition-colors {activeSection ===
									sec.id
										? 'text-foreground border-[var(--brand-border)] bg-[var(--brand-soft)] font-semibold'
										: 'text-muted-foreground hover:text-foreground border-transparent hover:bg-[var(--surface-hover)]'}"
									onclick={() => (activeSection = sec.id as typeof activeSection)}
								>
									<sec.icon class="h-3.5 w-3.5" />
									<span>{sec.label}</span>
									{#if sec.count > 0}
										<span
											class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums"
										>
											{sec.count}
										</span>
									{/if}
								</button>
							{/each}
						</div>
					</div>

					{#if activeSection === 'overview'}
						<div class="mt-4 space-y-4">
							<div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
								<div class="rounded-lg border bg-[var(--surface-raised)] p-3.5">
									<div class="text-muted-foreground text-[11px] font-medium">Total keys</div>
									<div class="mt-1 font-mono text-[18px] font-bold tabular-nums">
										{telemetry.totalKeys.toLocaleString()}
									</div>
								</div>
								<div class="rounded-lg border bg-[var(--surface-raised)] p-3.5">
									<div class="text-muted-foreground text-[11px] font-medium">Expired keys</div>
									<div class="mt-1 font-mono text-[18px] font-bold tabular-nums">
										{telemetry.expiredKeys.toLocaleString()}
									</div>
								</div>
								<div class="rounded-lg border bg-[var(--surface-raised)] p-3.5">
									<div class="text-muted-foreground text-[11px] font-medium">Evicted keys</div>
									<div
										class="mt-1 font-mono text-[18px] font-bold tabular-nums {telemetry.evictedKeys >
										0
											? 'text-warning-foreground'
											: ''}"
									>
										{telemetry.evictedKeys.toLocaleString()}
									</div>
								</div>
								<div class="rounded-lg border bg-[var(--surface-raised)] p-3.5">
									<div class="text-muted-foreground text-[11px] font-medium">Memory frag ratio</div>
									<div class="mt-1 font-mono text-[18px] font-bold tabular-nums">
										{telemetry.memoryFragRatio > 0 ? telemetry.memoryFragRatio.toFixed(2) : 'N/A'}
									</div>
								</div>
							</div>

							<section class="overflow-hidden rounded-lg border bg-[var(--surface-raised)]">
								<div class="flex h-10 items-center justify-between border-b px-3.5">
									<div class="flex items-center gap-2">
										<Database class="text-muted-foreground h-3.5 w-3.5" />
										<h3 class="text-[12px] font-semibold">Keyspace breakdown</h3>
									</div>
									<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
										{telemetry.keyspaces?.length ?? 0} active DBs
									</span>
								</div>
								<div class="overflow-x-auto">
									<table class="w-full text-left text-[12px]">
										<thead class="bg-[var(--surface-sunken)]">
											<tr class="border-b">
												<th class="h-8 px-3.5 text-[11px] font-semibold">Database</th>
												<th class="h-8 px-3.5 text-[11px] font-semibold">Keys</th>
												<th class="h-8 px-3.5 text-[11px] font-semibold">With TTL</th>
												<th class="h-8 px-3.5 text-[11px] font-semibold">Avg TTL</th>
												<th class="h-8 w-[34%] px-3.5 text-[11px] font-semibold">Share</th>
											</tr>
										</thead>
										<tbody>
											{#each telemetry.keyspaces || [] as ks (ks.db)}
												{@const pct =
													telemetry.totalKeys > 0
														? Math.round((ks.keys / telemetry.totalKeys) * 100)
														: 0}
												<tr class="h-9 border-b last:border-b-0">
													<td class="px-3.5 font-mono font-semibold">{ks.db}</td>
													<td class="px-3.5 font-mono tabular-nums">{ks.keys.toLocaleString()}</td>
													<td class="text-muted-foreground px-3.5 font-mono tabular-nums">
														{ks.expires.toLocaleString()}
													</td>
													<td class="text-muted-foreground px-3.5 font-mono tabular-nums">
														{ks.avgTtl > 0 ? `${Math.round(ks.avgTtl / 1000)}s` : 'None'}
													</td>
													<td class="px-3.5">
														<div class="flex items-center gap-2">
															<div class="bg-muted h-1.5 flex-1 overflow-hidden rounded-full">
																<div
																	class="bg-primary h-full rounded-full"
																	style={`width: ${Math.max(2, pct)}%`}
																></div>
															</div>
															<span
																class="text-muted-foreground w-9 text-right font-mono text-[11px] tabular-nums"
															>
																{pct}%
															</span>
														</div>
													</td>
												</tr>
											{:else}
												<tr>
													<td
														colspan="5"
														class="text-muted-foreground h-20 text-center text-[12px]"
													>
														No populated keyspaces reported by INFO keyspace.
													</td>
												</tr>
											{/each}
										</tbody>
									</table>
								</div>
							</section>
						</div>
					{:else if activeSection === 'pubsub'}
						<div class="mt-4 grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,1fr)_340px]">
							<!-- Live Subscriber Feed -->
							<section
								class="flex flex-col overflow-hidden rounded-lg border bg-[var(--surface-raised)]"
							>
								<div class="flex flex-wrap items-center gap-2 border-b px-3.5 py-2.5">
									<input
										type="text"
										aria-label="Pub/Sub channel or pattern"
										class="rt-input h-8 min-w-[180px] flex-1 font-mono text-[12px]"
										placeholder="Channel or pattern (e.g. events:*)"
										bind:value={subChannel}
										disabled={pubsubActive}
									/>
									<label
										class="text-muted-foreground flex cursor-pointer items-center gap-1.5 text-[11.5px]"
									>
										<input type="checkbox" bind:checked={subPattern} disabled={pubsubActive} />
										Pattern
									</label>
									{#if pubsubActive}
										<button
											type="button"
											class="border-danger-border bg-danger-soft text-danger-foreground inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[12px] font-semibold"
											onclick={stopSubscription}
										>
											<Square class="h-3 w-3" />
											Stop
										</button>
									{:else}
										<button
											type="button"
											class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
											onclick={startSubscription}
										>
											<Radio class="h-3.5 w-3.5" />
											Subscribe
										</button>
									{/if}
									<button
										type="button"
										class="rt-toolbar-button h-8 w-8 cursor-pointer"
										onclick={() => (pubsubPaused = !pubsubPaused)}
										title={pubsubPaused ? 'Resume feed' : 'Pause feed'}
										aria-label={pubsubPaused ? 'Resume feed' : 'Pause feed'}
									>
										{#if pubsubPaused}
											<Play class="h-3.5 w-3.5" />
										{:else}
											<Pause class="h-3.5 w-3.5" />
										{/if}
									</button>
									<button
										type="button"
										class="rt-toolbar-button h-8 w-8 cursor-pointer"
										onclick={() => (pubsubMessages = [])}
										title="Clear messages"
										aria-label="Clear messages"
									>
										<Trash2 class="h-3.5 w-3.5" />
									</button>
								</div>

								{#if pubsubError}
									<div
										class="bg-danger-soft text-danger-foreground border-b px-3.5 py-2 text-[11.5px]"
									>
										{pubsubError}
									</div>
								{/if}

								<div class="max-h-[340px] min-h-[220px] divide-y overflow-y-auto">
									{#each pubsubMessages as msg (msg.id)}
										<div class="px-3.5 py-2.5 text-[12px]">
											<div class="flex items-center justify-between gap-2">
												<span
													class="bg-info-soft text-info-foreground rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold"
												>
													{msg.channel}
												</span>
												<span class="text-muted-foreground font-mono text-[10.5px] tabular-nums">
													{timeTickLabel(msg.timestamp)}
												</span>
											</div>
											<pre
												class="mt-1.5 overflow-x-auto font-mono text-[11.5px] break-all whitespace-pre-wrap">{msg.payload}</pre>
										</div>
									{:else}
										<div
											class="text-muted-foreground flex h-52 flex-col items-center justify-center gap-1 text-[12px]"
										>
											<Radio class="h-5 w-5 opacity-45" />
											<span>
												{pubsubActive
													? `Listening on "${subChannel}"…`
													: 'Click Subscribe to monitor live Redis Pub/Sub channels.'}
											</span>
										</div>
									{/each}
								</div>
							</section>

							<!-- Publisher Composer -->
							<section class="flex flex-col rounded-lg border bg-[var(--surface-raised)] p-4">
								<h3 class="text-[12.5px] font-semibold">Publish message</h3>
								<p class="text-muted-foreground mt-0.5 text-[11.5px]">
									Send a message to any channel on this Redis server.
								</p>
								<div class="mt-3 space-y-2.5">
									<div>
										<label
											for="rt-pub-channel"
											class="text-muted-foreground mb-1 block text-[11px] font-medium"
										>
											Channel
										</label>
										<input
											id="rt-pub-channel"
											type="text"
											class="rt-input h-8 w-full font-mono text-[12px]"
											bind:value={pubChannel}
											disabled={writeBlocked}
										/>
									</div>
									<div>
										<label
											for="rt-pub-payload"
											class="text-muted-foreground mb-1 block text-[11px] font-medium"
										>
											Payload
										</label>
										<textarea
											id="rt-pub-payload"
											rows="5"
											class="rt-input w-full p-2 font-mono text-[12px]"
											bind:value={pubPayload}
											disabled={writeBlocked}
										></textarea>
									</div>
									<button
										type="button"
										class="rt-primary-button inline-flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 rounded-md text-[12px] font-semibold"
										onclick={publishNow}
										disabled={writeBlocked || publishing || !pubChannel.trim()}
									>
										<Send class="h-3.5 w-3.5" />
										{publishing ? 'Publishing…' : 'Publish'}
									</button>
									{#if pubStatus}
										<p class="text-success-foreground text-[11.5px] font-medium">{pubStatus}</p>
									{/if}
									{#if writeBlocked}
										<p class="text-muted-foreground text-[11px]">
											Unlock writes on this connection to publish messages.
										</p>
									{/if}
								</div>
							</section>
						</div>
					{:else if activeSection === 'slowlog'}
						<section class="mt-4 overflow-hidden rounded-lg border bg-[var(--surface-raised)]">
							<div class="flex h-10 items-center justify-between gap-3 border-b px-3.5">
								<h3 class="text-[12px] font-semibold">Slowlog entries</h3>
								<input
									type="search"
									aria-label="Filter slowlog"
									class="rt-input h-7 w-52 px-2.5 text-[11.5px]"
									placeholder="Filter commands…"
									bind:value={slowlogFilter}
								/>
							</div>
							<div class="overflow-x-auto">
								<table class="w-full text-left text-[12px]">
									<thead class="bg-[var(--surface-sunken)]">
										<tr class="border-b">
											<th class="h-8 px-3.5 text-[11px] font-semibold">ID</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Time</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Duration</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Command</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Client</th>
										</tr>
									</thead>
									<tbody>
										{#each filteredSlowlog as entry (entry.id)}
											<tr class="h-9 border-b last:border-b-0">
												<td class="text-muted-foreground px-3.5 font-mono tabular-nums"
													>{entry.id}</td
												>
												<td class="text-muted-foreground px-3.5 font-mono text-[11px] tabular-nums">
													{timeTickLabel(entry.timestamp)}
												</td>
												<td class="px-3.5 font-mono font-semibold tabular-nums">
													{(entry.durationMicros / 1000).toFixed(2)} ms
												</td>
												<td
													class="max-w-[420px] truncate px-3.5 font-mono text-[11.5px]"
													title={entry.command}
												>
													{entry.command}
												</td>
												<td class="text-muted-foreground px-3.5 font-mono text-[11px]">
													{entry.clientName || entry.clientAddr || '-'}
												</td>
											</tr>
										{:else}
											<tr>
												<td colspan="5" class="text-muted-foreground h-20 text-center text-[12px]">
													No slowlog entries recorded.
												</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						</section>
					{:else if activeSection === 'clients'}
						<section class="mt-4 overflow-hidden rounded-lg border bg-[var(--surface-raised)]">
							<div class="flex h-10 items-center justify-between gap-3 border-b px-3.5">
								<h3 class="text-[12px] font-semibold">Connected clients</h3>
								<input
									type="search"
									aria-label="Filter connected clients"
									class="rt-input h-7 w-52 px-2.5 text-[11.5px]"
									placeholder="Filter addr, name, cmd…"
									bind:value={clientFilter}
								/>
							</div>
							<div class="overflow-x-auto">
								<table class="w-full text-left text-[12px]">
									<thead class="bg-[var(--surface-sunken)]">
										<tr class="border-b">
											<th class="h-8 px-3.5 text-[11px] font-semibold">ID</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Address</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Name</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">DB</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Age / Idle</th>
											<th class="h-8 px-3.5 text-[11px] font-semibold">Last command</th>
										</tr>
									</thead>
									<tbody>
										{#each filteredClients as c (c.id)}
											<tr class="h-9 border-b last:border-b-0">
												<td class="text-muted-foreground px-3.5 font-mono tabular-nums">{c.id}</td>
												<td class="px-3.5 font-mono text-[11.5px]">{c.addr}</td>
												<td class="px-3.5 font-mono text-[11.5px]">{c.name || '-'}</td>
												<td class="px-3.5 font-mono text-[11.5px]">db{c.db || '0'}</td>
												<td class="text-muted-foreground px-3.5 font-mono text-[11px] tabular-nums">
													{c.ageSeconds}s / {c.idleSeconds}s
												</td>
												<td class="px-3.5 font-mono text-[11.5px] font-medium">{c.cmd || '-'}</td>
											</tr>
										{:else}
											<tr>
												<td colspan="6" class="text-muted-foreground h-20 text-center text-[12px]">
													No client connections returned.
												</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						</section>
					{:else if activeSection === 'info'}
						<section class="mt-4 overflow-hidden rounded-lg border bg-[var(--surface-raised)]">
							<div class="flex flex-wrap items-center justify-between gap-2 border-b px-3.5 py-2">
								<div class="flex flex-wrap items-center gap-1">
									{#each infoSectionNames as secName (secName)}
										<button
											type="button"
											class="h-6 cursor-pointer rounded px-2 font-mono text-[11px] transition-colors {infoSection ===
											secName
												? 'text-foreground bg-[var(--brand-soft)] font-semibold'
												: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
											onclick={() => (infoSection = secName)}
										>
											{secName}
										</button>
									{/each}
								</div>
								<input
									type="search"
									aria-label="Filter INFO keys"
									class="rt-input h-7 w-48 px-2.5 text-[11.5px]"
									placeholder="Filter INFO keys…"
									bind:value={infoFilter}
								/>
							</div>
							<div class="max-h-[340px] overflow-y-auto">
								<table class="w-full text-left text-[12px]">
									<tbody class="divide-y">
										{#each filteredInfoEntries as [k, v] (k)}
											<tr class="h-8">
												<td class="text-muted-foreground w-[40%] px-3.5 font-mono text-[11.5px]"
													>{k}</td
												>
												<td class="px-3.5 font-mono text-[11.5px] break-all">{v}</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						</section>
					{/if}
				</div>
			{:else}
				<!-- Non-Redis Summary Cards & Activity Shortcut -->
				<div class="mt-5 grid grid-cols-1 gap-3 md:grid-cols-3">
					{#each telemetry.metrics || [] as metric (metric.label)}
						<div class="rounded-lg border bg-[var(--surface-raised)] p-4">
							<div class="text-muted-foreground text-[11px] font-semibold">{metric.label}</div>
							<div class="mt-1 font-mono text-[18px] font-bold">{metric.value}</div>
							{#if metric.hint}
								<div class="text-muted-foreground mt-0.5 text-[11.5px]">{metric.hint}</div>
							{/if}
						</div>
					{/each}
				</div>

				{#if onOpenDatabaseTools}
					<div
						class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-[var(--surface-raised)] px-4 py-3"
					>
						<div class="flex items-center gap-2.5">
							<Server class="text-muted-foreground h-4 w-4" />
							<div>
								<div class="text-[12.5px] font-semibold">
									Need to inspect or terminate individual sessions?
								</div>
								<div class="text-muted-foreground text-[11.5px]">
									Open Database Tools to view live SQL queries, locks, and session controls.
								</div>
							</div>
						</div>
						<button
							type="button"
							class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-semibold"
							onclick={onOpenDatabaseTools}
						>
							<Activity class="h-3.5 w-3.5" />
							Open session manager
						</button>
					</div>
				{/if}
			{/if}
		{/if}
	</div>
</div>
