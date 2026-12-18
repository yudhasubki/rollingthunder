<script lang="ts">
	import { onDestroy } from 'svelte';
	import {
		Waypoints,
		Check,
		CheckCircle2,
		Copy,
		FileText,
		Plus,
		RefreshCw,
		ShieldAlert,
		ShieldCheck,
		SlidersHorizontal,
		Trash2,
		X,
		XCircle
	} from 'lucide-svelte';
	import { focusTrap } from '$lib/actions/focusTrap';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import FilterCombobox from '$lib/components/ui/FilterCombobox.svelte';
	import {
		ClearMCPAuditLogs,
		DeleteMCPClient,
		GetMCPGovernanceState,
		GetSavedConnections,
		ResolveMCPApproval,
		SaveMCPClient,
		SetMCPConnectionPolicy
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { db, mcpstore } from '$lib/bindings/models';
	import { connectionEnvironmentOption } from '$lib/config/application';
	import { createServiceError } from '$lib/errors/service';
	import { updateStatus } from '$lib/stores/status.svelte';

	interface Props {
		open: boolean;
		onClose: () => void;
		onPendingCountChange?: (count: number) => void;
	}

	let { open, onClose, onPendingCountChange }: Props = $props();

	type TabKey = 'approvals' | 'policies' | 'clients' | 'audit';
	let activeTab = $state<TabKey>('clients');
	let loading = $state(false);
	let busyId = $state<string | null>(null);
	let errorMessage = $state('');

	let stateData = $state<db.MCPGovernanceState | null>(null);
	let savedProfiles = $state<db.SavedConnection[]>([]);
	let selectedClientForSnippet = $state('default');
	let newClientId = $state('');
	let newClientName = $state('');
	let copiedSnippet = $state(false);
	let auditSearch = $state('');
	let approvalNotes = $state<Record<string, string>>({});
	let pollTimer: ReturnType<typeof setInterval> | null = null;
	let initializedForOpen = false;

	const POLICY_OPTIONS = [
		{ value: 'denied', label: 'Denied' },
		{ value: 'read-only', label: 'Read only' },
		{ value: 'approval-for-writes', label: 'Approval for writes' },
		{ value: 'read-write', label: 'Read & write' }
	];

	const QUICK_CLIENT_PRESETS = [
		{ id: 'claude-code', name: 'Claude Code' },
		{ id: 'cursor', name: 'Cursor' },
		{ id: 'antigravity', name: 'Antigravity' },
		{ id: 'windsurf', name: 'Windsurf' }
	];

	const clients = $derived(stateData?.clients ?? []);
	const policies = $derived(stateData?.policies ?? []);
	const approvals = $derived(stateData?.approvals ?? []);
	const pendingApprovals = $derived(approvals.filter((a) => a.status === 'pending'));
	const decidedApprovals = $derived(approvals.filter((a) => a.status !== 'pending'));
	const pendingCount = $derived(pendingApprovals.length);
	const auditLogs = $derived.by(() => {
		const logs = stateData?.auditLogs ?? [];
		const q = auditSearch.trim().toLowerCase();
		if (!q) return logs;
		return logs.filter((entry) =>
			`${entry.clientId} ${entry.profileName} ${entry.toolName} ${entry.statement} ${entry.outcome} ${entry.errorMessage}`
				.toLowerCase()
				.includes(q)
		);
	});

	const mcpConfigSnippet = $derived.by(() => {
		const cmd = stateData?.binaryPath || 'rollingthunder';
		const clientId = selectedClientForSnippet || 'default';
		return JSON.stringify(
			{
				mcpServers: {
					rollingthunder: {
						command: cmd,
						args: ['mcp', '--client-id', clientId]
					}
				}
			},
			null,
			2
		);
	});

	function policyForProfile(profile: db.SavedConnection): { policy: string; maxRows: number } {
		const existing = policies.find((p) => p.profileId === profile.id);
		if (existing) {
			return { policy: existing.policy || 'read-only', maxRows: existing.maxRows || 200 };
		}
		return { policy: 'read-only', maxRows: 200 };
	}

	async function loadState(silent = false) {
		if (!silent) loading = true;
		errorMessage = '';
		try {
			const [govRes, profilesRes] = await Promise.all([
				GetMCPGovernanceState(),
				GetSavedConnections()
			]);
			if (govRes.errors?.length) {
				throw createServiceError(govRes.errors[0], 'Could not load MCP governance state');
			}
			stateData = govRes.data || null;
			savedProfiles = profilesRes.data || [];
			onPendingCountChange?.(stateData?.pendingCount ?? 0);

			if (!initializedForOpen) {
				initializedForOpen = true;
				if ((stateData?.pendingCount ?? 0) > 0) {
					activeTab = 'approvals';
				}
				if (
					stateData?.clients?.length &&
					!stateData.clients.some((c) => c.id === selectedClientForSnippet)
				) {
					selectedClientForSnippet = stateData.clients[0].id;
				}
			}
		} catch (err: any) {
			if (!silent) errorMessage = err?.message || 'Failed to load MCP governance state';
		} finally {
			if (!silent) loading = false;
		}
	}

	function stopPolling() {
		if (pollTimer) {
			clearInterval(pollTimer);
			pollTimer = null;
		}
	}

	$effect(() => {
		if (open) {
			void loadState(false);
			stopPolling();
			pollTimer = setInterval(() => {
				void loadState(true);
			}, 2500);
		} else {
			stopPolling();
			initializedForOpen = false;
		}
	});

	onDestroy(() => {
		stopPolling();
	});

	async function addClient(idRaw?: string, nameRaw?: string) {
		const id = (idRaw ?? newClientId)
			.trim()
			.toLowerCase()
			.replace(/[^a-z0-9_-]/g, '-');
		const name = (nameRaw ?? newClientName).trim() || id;
		if (!id) {
			errorMessage = 'Enter a client ID (for example cursor or claude-code).';
			return;
		}
		busyId = `client:${id}`;
		errorMessage = '';
		try {
			const res = await SaveMCPClient(
				new mcpstore.Client({
					id,
					name,
					enabled: true,
					defaultPolicy: 'read-only'
				})
			);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not save MCP client');
			}
			selectedClientForSnippet = id;
			if (!idRaw) {
				newClientId = '';
				newClientName = '';
			}
			await loadState(true);
			updateStatus(`Registered MCP client "${name}"`, 'success');
		} catch (err: any) {
			errorMessage = err?.message || 'Could not save MCP client';
		} finally {
			busyId = null;
		}
	}

	async function updateClient(client: mcpstore.Client, patch: Partial<mcpstore.Client>) {
		busyId = `client:${client.id}`;
		errorMessage = '';
		try {
			const res = await SaveMCPClient(
				new mcpstore.Client({
					...client,
					...patch
				})
			);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not update MCP client');
			}
			await loadState(true);
		} catch (err: any) {
			errorMessage = err?.message || 'Could not update MCP client';
		} finally {
			busyId = null;
		}
	}

	async function removeClient(id: string) {
		busyId = `client:${id}`;
		errorMessage = '';
		try {
			const res = await DeleteMCPClient(id);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not remove MCP client');
			}
			await loadState(true);
		} catch (err: any) {
			errorMessage = err?.message || 'Could not remove MCP client';
		} finally {
			busyId = null;
		}
	}

	async function saveConnectionPolicy(profileId: string, policy: string, maxRows: number) {
		busyId = `policy:${profileId}`;
		errorMessage = '';
		try {
			const res = await SetMCPConnectionPolicy(profileId, policy, maxRows);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not save connection policy');
			}
			await loadState(true);
			updateStatus('Updated MCP connection policy', 'success');
		} catch (err: any) {
			errorMessage = err?.message || 'Could not save connection policy';
		} finally {
			busyId = null;
		}
	}

	async function applyPolicyPreset(preset: 'analyst' | 'staging-safe' | 'strict-prod') {
		if (savedProfiles.length === 0) return;
		busyId = `preset:${preset}`;
		errorMessage = '';
		const labels: Record<typeof preset, string> = {
			analyst: 'Read-Only Analyst',
			'staging-safe': 'Staging Safe Write',
			'strict-prod': 'Strict Production'
		};
		try {
			for (const profile of savedProfiles) {
				const isProd = (profile.config.environment || '').toLowerCase() === 'production';
				let policy = 'read-only';
				let maxRows = 200;
				if (preset === 'staging-safe') {
					policy = isProd ? 'read-only' : 'approval-for-writes';
					maxRows = isProd ? 200 : 500;
				} else if (preset === 'strict-prod') {
					policy = isProd ? 'denied' : 'read-only';
					maxRows = isProd ? 100 : 200;
				}
				const res = await SetMCPConnectionPolicy(profile.id, policy, maxRows);
				if (res.errors?.length) {
					throw createServiceError(res.errors[0], 'Could not apply policy preset');
				}
			}
			await loadState(true);
			updateStatus(
				`Applied "${labels[preset]}" preset to ${savedProfiles.length} ${savedProfiles.length === 1 ? 'profile' : 'profiles'}`,
				'success'
			);
		} catch (err: any) {
			errorMessage = err?.message || 'Could not apply policy preset';
		} finally {
			busyId = null;
		}
	}

	async function decideApproval(id: string, approve: boolean) {
		busyId = `approval:${id}`;
		errorMessage = '';
		try {
			const note = approvalNotes[id] || '';
			const res = await ResolveMCPApproval(id, approve, note);
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not resolve approval');
			}
			await loadState(true);
			updateStatus(approve ? 'Approved AI write request' : 'Rejected AI write request', 'info');
		} catch (err: any) {
			errorMessage = err?.message || 'Could not resolve approval';
		} finally {
			busyId = null;
		}
	}

	async function clearLogs() {
		busyId = 'clear-audit';
		errorMessage = '';
		try {
			const res = await ClearMCPAuditLogs();
			if (res.errors?.length) {
				throw createServiceError(res.errors[0], 'Could not clear audit logs');
			}
			await loadState(true);
			updateStatus('Cleared MCP audit trail', 'info');
		} catch (err: any) {
			errorMessage = err?.message || 'Could not clear audit logs';
		} finally {
			busyId = null;
		}
	}

	async function copySnippet() {
		try {
			await navigator.clipboard.writeText(mcpConfigSnippet);
			copiedSnippet = true;
			setTimeout(() => (copiedSnippet = false), 1500);
			updateStatus('Copied MCP server config JSON', 'success');
		} catch {
			errorMessage = 'Could not copy to clipboard';
		}
	}

	function formatTime(iso?: string): string {
		if (!iso) return 'Never';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return iso;
		return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
	}

	function outcomeTone(outcome: string): string {
		switch (outcome) {
			case 'allowed':
			case 'approved':
				return 'border-success-border bg-success-soft text-success-foreground';
			case 'denied':
			case 'rejected':
				return 'border-warning-border bg-warning-soft text-warning-foreground';
			case 'error':
				return 'border-danger-border bg-danger-soft text-danger-foreground';
			default:
				return 'border-border bg-muted text-muted-foreground';
		}
	}

	function handleKeydown(event: KeyboardEvent) {
		if (open && event.key === 'Escape') {
			onClose();
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
	<div
		class="bg-overlay/50 fixed inset-0 z-50 flex items-center justify-center p-4"
		role="dialog"
		aria-modal="true"
		aria-label="AI MCP Governance"
		use:focusTrap={{ active: open }}
	>
		<div
			class="flex h-[min(700px,88vh)] w-full max-w-[960px] flex-col overflow-hidden rounded-xl border bg-[var(--surface-raised)] shadow-xl"
		>
			<!-- Header -->
			<div class="flex h-12 shrink-0 items-center justify-between gap-3 border-b px-4">
				<div class="flex min-w-0 items-center gap-2.5">
					<Waypoints class="text-primary h-4 w-4 shrink-0" />
					<h2 class="truncate text-[13px] font-semibold">AI MCP Governance</h2>
					<span
						class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10.5px]"
					>
						stdio · 8 engines
					</span>
				</div>
				<div class="flex items-center gap-1.5">
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={() => void loadState(false)}
						disabled={loading}
						title="Refresh MCP state"
						aria-label="Refresh MCP state"
					>
						<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
					</button>
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer"
						onclick={onClose}
						title="Close (Esc)"
						aria-label="Close AI MCP Governance"
					>
						<X class="h-4 w-4" />
					</button>
				</div>
			</div>

			<!-- Navigation Tabs -->
			<div class="flex h-10 shrink-0 items-center gap-1 border-b bg-[var(--surface-sunken)] px-4">
				<button
					type="button"
					class="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors {activeTab ===
					'clients'
						? 'text-foreground bg-[var(--surface-raised)] shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => (activeTab = 'clients')}
				>
					<Waypoints class="h-3.5 w-3.5" />
					Clients & Setup
					<span class="font-mono text-[10.5px] opacity-75">{clients.length}</span>
				</button>
				<button
					type="button"
					class="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors {activeTab ===
					'policies'
						? 'text-foreground bg-[var(--surface-raised)] shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => (activeTab = 'policies')}
				>
					<SlidersHorizontal class="h-3.5 w-3.5" />
					Connection Policies
					<span class="font-mono text-[10.5px] opacity-75">{savedProfiles.length}</span>
				</button>
				<button
					type="button"
					class="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors {activeTab ===
					'approvals'
						? 'text-foreground bg-[var(--surface-raised)] shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => (activeTab = 'approvals')}
				>
					<ShieldAlert class="h-3.5 w-3.5" />
					Approvals
					{#if pendingCount > 0}
						<span
							class="bg-warning text-on-solid inline-flex h-4 min-w-4 items-center justify-center rounded-full px-1 font-mono text-[10px] font-semibold"
						>
							{pendingCount}
						</span>
					{/if}
				</button>
				<button
					type="button"
					class="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors {activeTab ===
					'audit'
						? 'text-foreground bg-[var(--surface-raised)] shadow-xs'
						: 'text-muted-foreground hover:text-foreground'}"
					onclick={() => (activeTab = 'audit')}
				>
					<FileText class="h-3.5 w-3.5" />
					Audit Trail
					<span class="font-mono text-[10.5px] opacity-75">{auditLogs.length}</span>
				</button>
			</div>

			{#if errorMessage}
				<div
					class="border-danger-border bg-danger-soft text-danger-foreground flex shrink-0 items-center justify-between border-b px-4 py-2 text-[12px]"
				>
					<span>{errorMessage}</span>
					<button
						type="button"
						class="cursor-pointer opacity-75 hover:opacity-100"
						onclick={() => (errorMessage = '')}
						aria-label="Dismiss error"
					>
						<X class="h-3.5 w-3.5" />
					</button>
				</div>
			{/if}

			<!-- Body -->
			<div class="min-h-0 flex-1 overflow-auto p-5">
				{#if activeTab === 'clients'}
					<div class="space-y-5">
						<section class="rounded-lg border bg-[var(--surface-sunken)] p-4">
							<div class="flex flex-wrap items-center justify-between gap-2">
								<div>
									<h3 class="text-[12px] font-semibold">MCP Server Configuration</h3>
									<p class="text-muted-foreground mt-0.5 text-[11.5px]">
										Paste this into Claude Code, Cursor, Antigravity, or Windsurf. Credentials stay
										in your OS keychain and are never exposed to the model.
									</p>
								</div>
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
									onclick={() => void copySnippet()}
								>
									{#if copiedSnippet}
										<Check class="h-3.5 w-3.5" />
										Copied JSON
									{:else}
										<Copy class="h-3.5 w-3.5" />
										Copy MCP config
									{/if}
								</button>
							</div>
							<pre
								class="rt-code-surface mt-3 overflow-x-auto rounded-md border p-3 font-mono text-[11.5px] leading-relaxed">{mcpConfigSnippet}</pre>
						</section>

						<section class="space-y-3">
							<div class="flex flex-wrap items-center justify-between gap-2">
								<h3 class="text-[12px] font-semibold">Trusted AI Clients</h3>
								<div class="flex flex-wrap items-center gap-1.5">
									{#each QUICK_CLIENT_PRESETS as preset (preset.id)}
										{#if !clients.some((c) => c.id === preset.id)}
											<button
												type="button"
												class="rt-toolbar-button h-7 cursor-pointer gap-1 px-2 text-[11px] font-medium"
												onclick={() => void addClient(preset.id, preset.name)}
												disabled={busyId !== null}
											>
												<Plus class="h-3 w-3" />
												{preset.name}
											</button>
										{/if}
									{/each}
								</div>
							</div>

							<div class="flex gap-2">
								<input
									type="text"
									class="rt-input h-8 w-44 px-2.5 font-mono text-[12px]"
									placeholder="client-id (e.g. cursor)"
									bind:value={newClientId}
								/>
								<input
									type="text"
									class="rt-input h-8 flex-1 px-2.5 text-[12px]"
									placeholder="Display name (optional)"
									bind:value={newClientName}
									onkeydown={(e) => e.key === 'Enter' && void addClient()}
								/>
								<button
									type="button"
									class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-semibold"
									onclick={() => void addClient()}
									disabled={busyId !== null || !newClientId.trim()}
								>
									<Plus class="h-3.5 w-3.5" />
									Add client
								</button>
							</div>

							<div class="overflow-hidden rounded-lg border">
								<table class="w-full table-fixed">
									<thead class="bg-[var(--surface-sunken)]">
										<tr class="border-b">
											<th class="h-8 w-[24%] px-3 text-left text-[11px] font-semibold">Client</th>
											<th class="h-8 w-[28%] px-3 text-left text-[11px] font-semibold"
												>Default policy</th
											>
											<th class="h-8 w-[18%] px-3 text-left text-[11px] font-semibold">Last seen</th
											>
											<th class="h-8 px-3 text-right text-[11px] font-semibold">Actions</th>
										</tr>
									</thead>
									<tbody>
										{#each clients as client (client.id)}
											<tr
												class="h-11 border-b last:border-b-0 {selectedClientForSnippet === client.id
													? 'bg-[var(--surface-hover)]'
													: ''}"
											>
												<td class="px-3">
													<button
														type="button"
														class="flex min-w-0 cursor-pointer flex-col text-left"
														onclick={() => (selectedClientForSnippet = client.id)}
													>
														<span class="truncate text-[12px] font-semibold">{client.name}</span>
														<span class="text-muted-foreground truncate font-mono text-[10.5px]"
															>--client-id {client.id}</span
														>
													</button>
												</td>
												<td class="px-3">
													<FilterCombobox
														options={POLICY_OPTIONS}
														value={client.defaultPolicy || 'read-only'}
														onChange={(value) =>
															void updateClient(client, { defaultPolicy: value })}
														searchable={false}
														disabled={busyId !== null}
														triggerClass="h-7 px-2 text-[11.5px]"
													/>
												</td>
												<td class="text-muted-foreground px-3 font-mono text-[11px]">
													{formatTime(client.lastSeenAt)}
												</td>
												<td class="px-3 text-right">
													<div class="inline-flex items-center gap-1.5">
														<button
															type="button"
															class="h-7 cursor-pointer rounded-md border px-2 text-[11px] font-semibold transition-colors {client.enabled
																? 'border-success-border bg-success-soft text-success-foreground'
																: 'border-border bg-muted text-muted-foreground'}"
															onclick={() =>
																void updateClient(client, { enabled: !client.enabled })}
															disabled={busyId !== null}
														>
															{client.enabled ? 'Enabled' : 'Disabled'}
														</button>
														<button
															type="button"
															class="rt-toolbar-button text-danger-foreground hover:bg-danger-soft h-7 w-7 cursor-pointer"
															onclick={() => void removeClient(client.id)}
															disabled={busyId !== null}
															title={`Remove ${client.name}`}
															aria-label={`Remove ${client.name}`}
														>
															<Trash2 class="h-3.5 w-3.5" />
														</button>
													</div>
												</td>
											</tr>
										{:else}
											<tr>
												<td colspan="4" class="text-muted-foreground h-20 text-center text-[12px]">
													No clients registered yet. Pick a preset above or run <code
														class="font-mono">rollingthunder mcp</code
													>.
												</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						</section>
					</div>
				{:else if activeTab === 'policies'}
					<div class="space-y-3">
						<div class="flex flex-wrap items-center justify-between gap-2">
							<p class="text-muted-foreground text-[12px]">
								Control which saved connections AI clients can inspect or mutate. Production
								profiles default to <strong class="text-foreground">Read only</strong>.
							</p>
							{#if savedProfiles.length > 0}
								<div class="flex flex-wrap items-center gap-1.5">
									<span class="text-muted-foreground text-[11px] font-medium">Presets:</span>
									<button
										type="button"
										class="rt-secondary-button h-7 cursor-pointer px-2.5 text-[11px] font-medium disabled:opacity-50"
										onclick={() => void applyPolicyPreset('analyst')}
										disabled={busyId !== null}
										title="Set every connection to Read only (200 rows)"
									>
										Read-Only Analyst
									</button>
									<button
										type="button"
										class="rt-secondary-button h-7 cursor-pointer px-2.5 text-[11px] font-medium disabled:opacity-50"
										onclick={() => void applyPolicyPreset('staging-safe')}
										disabled={busyId !== null}
										title="Production Read only; Staging and Dev Require write approval"
									>
										Staging Safe Write
									</button>
									<button
										type="button"
										class="rt-secondary-button h-7 cursor-pointer px-2.5 text-[11px] font-medium disabled:opacity-50"
										onclick={() => void applyPolicyPreset('strict-prod')}
										disabled={busyId !== null}
										title="Deny Production completely; other environments Read only"
									>
										Strict Production
									</button>
								</div>
							{/if}
						</div>
						<div class="overflow-hidden rounded-lg border">
							<table class="w-full table-fixed">
								<thead class="bg-[var(--surface-sunken)]">
									<tr class="border-b">
										<th class="h-8 w-[38%] px-3.5 text-left text-[11px] font-semibold"
											>Connection profile</th
										>
										<th class="h-8 w-[18%] px-3 text-left text-[11px] font-semibold">Environment</th
										>
										<th class="h-8 w-[28%] px-3 text-left text-[11px] font-semibold">MCP Policy</th>
										<th class="h-8 px-3 text-left text-[11px] font-semibold">Row cap</th>
									</tr>
								</thead>
								<tbody>
									{#each savedProfiles as profile (profile.id)}
										{@const env = connectionEnvironmentOption(profile.config.environment)}
										{@const pol = policyForProfile(profile)}
										<tr class="h-12 border-b last:border-b-0">
											<td class="px-3.5">
												<div class="flex min-w-0 items-center gap-2.5">
													<DatabaseIcon driver={profile.config.driver} class="h-4 w-4 shrink-0" />
													<div class="min-w-0">
														<div class="truncate text-[12px] font-semibold">
															{profile.config.name || profile.config.db}
														</div>
														<div class="text-muted-foreground truncate font-mono text-[10.5px]">
															{profile.config.driver} · {profile.config.db || profile.config.host}
														</div>
													</div>
												</div>
											</td>
											<td class="px-3">
												<span
													class="inline-flex h-5 items-center rounded border px-1.5 text-[10.5px] font-medium {env.toneClass}"
												>
													{env.label}
												</span>
											</td>
											<td class="px-3">
												<FilterCombobox
													options={POLICY_OPTIONS}
													value={pol.policy}
													onChange={(value) =>
														void saveConnectionPolicy(profile.id, value, pol.maxRows)}
													searchable={false}
													disabled={busyId !== null}
													triggerClass="h-7 px-2 text-[11.5px]"
												/>
											</td>
											<td class="px-3">
												<input
													type="number"
													min="10"
													max="1000"
													step="50"
													class="rt-input h-7 w-20 px-2 font-mono text-[11.5px]"
													value={pol.maxRows}
													onchange={(e) =>
														void saveConnectionPolicy(
															profile.id,
															pol.policy,
															Number(e.currentTarget.value) || 200
														)}
													disabled={busyId !== null}
												/>
											</td>
										</tr>
									{:else}
										<tr>
											<td colspan="4" class="text-muted-foreground h-24 text-center text-[12px]">
												No saved database profiles yet.
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{:else if activeTab === 'approvals'}
					<div class="space-y-4">
						{#if pendingApprovals.length === 0}
							<div
								class="flex flex-col items-center justify-center rounded-lg border border-dashed py-10 text-center"
							>
								<ShieldCheck class="text-muted-foreground mb-2 h-6 w-6 opacity-60" />
								<p class="text-[12.5px] font-semibold">No pending write approvals</p>
								<p class="text-muted-foreground mt-1 max-w-md text-[11.5px]">
									When an AI client sends a write query to a connection with the <strong
										>Approval for writes</strong
									> policy, it pauses here until you approve or reject it.
								</p>
							</div>
						{:else}
							<div class="space-y-3">
								{#each pendingApprovals as req (req.id)}
									<div class="border-warning-border bg-warning-soft/35 rounded-lg border p-4">
										<div class="flex flex-wrap items-center justify-between gap-2">
											<div class="flex items-center gap-2">
												<DatabaseIcon driver={req.driver} class="h-4 w-4 shrink-0" />
												<span class="text-[12.5px] font-semibold">{req.profileName}</span>
												<span
													class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[10.5px]"
												>
													client: {req.clientId}
												</span>
											</div>
											<span class="text-muted-foreground font-mono text-[11px]">
												{formatTime(req.createdAt)}
											</span>
										</div>
										{#if req.reason}
											<p class="text-foreground/90 mt-2 text-[12px]">Reason: {req.reason}</p>
										{/if}
										<pre
											class="rt-code-surface mt-2.5 overflow-x-auto rounded-md border p-3 font-mono text-[11.5px] whitespace-pre-wrap">{req.statement}</pre>
										<div class="mt-3 flex flex-wrap items-center justify-between gap-2">
											<input
												type="text"
												class="rt-input h-8 min-w-[220px] flex-1 px-2.5 text-[12px]"
												placeholder="Optional reviewer note…"
												value={approvalNotes[req.id] || ''}
												oninput={(e) => (approvalNotes[req.id] = e.currentTarget.value)}
											/>
											<div class="flex items-center gap-2">
												<button
													type="button"
													class="border-danger-border bg-danger-soft text-danger-foreground inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[12px] font-semibold"
													onclick={() => void decideApproval(req.id, false)}
													disabled={busyId !== null}
												>
													<XCircle class="h-3.5 w-3.5" />
													Reject
												</button>
												<button
													type="button"
													class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold"
													onclick={() => void decideApproval(req.id, true)}
													disabled={busyId !== null}
												>
													<CheckCircle2 class="h-3.5 w-3.5" />
													Approve & Run
												</button>
											</div>
										</div>
									</div>
								{/each}
							</div>
						{/if}

						{#if decidedApprovals.length > 0}
							<div class="space-y-2 pt-2">
								<h3 class="text-muted-foreground text-[11px] font-semibold">Recent decisions</h3>
								<div class="overflow-hidden rounded-lg border">
									<table class="w-full table-fixed">
										<thead class="bg-[var(--surface-sunken)]">
											<tr class="border-b">
												<th class="h-8 w-[18%] px-3 text-left text-[11px] font-semibold">Time</th>
												<th class="h-8 w-[20%] px-3 text-left text-[11px] font-semibold">Profile</th
												>
												<th class="h-8 px-3 text-left text-[11px] font-semibold">Statement</th>
												<th class="h-8 w-[16%] px-3 text-right text-[11px] font-semibold">Status</th
												>
											</tr>
										</thead>
										<tbody>
											{#each decidedApprovals.slice(0, 15) as item (item.id)}
												<tr class="h-9 border-b last:border-b-0">
													<td class="text-muted-foreground px-3 font-mono text-[11px]">
														{formatTime(item.decidedAt || item.createdAt)}
													</td>
													<td class="truncate px-3 text-[11.5px] font-medium">{item.profileName}</td
													>
													<td class="truncate px-3 font-mono text-[11px]" title={item.statement}>
														{item.statement}
													</td>
													<td class="px-3 text-right">
														<span
															class="inline-flex h-5 items-center rounded border px-1.5 font-mono text-[10.5px] font-medium {outcomeTone(
																item.status
															)}"
														>
															{item.status}
														</span>
													</td>
												</tr>
											{/each}
										</tbody>
									</table>
								</div>
							</div>
						{/if}
					</div>
				{:else}
					<div class="space-y-3">
						<div class="flex items-center justify-between gap-2">
							<input
								type="text"
								class="rt-input h-8 max-w-xs flex-1 px-2.5 text-[12px]"
								placeholder="Filter by client, profile, tool, or query…"
								bind:value={auditSearch}
							/>
							{#if (stateData?.auditLogs?.length ?? 0) > 0}
								<button
									type="button"
									class="rt-toolbar-button text-danger-foreground hover:bg-danger-soft h-8 cursor-pointer gap-1.5 px-2.5 text-[11.5px] font-medium"
									onclick={() => void clearLogs()}
									disabled={busyId !== null}
								>
									<Trash2 class="h-3.5 w-3.5" />
									Clear audit trail
								</button>
							{/if}
						</div>

						<div class="overflow-hidden rounded-lg border">
							<table class="w-full table-fixed">
								<thead class="bg-[var(--surface-sunken)]">
									<tr class="border-b">
										<th class="h-8 w-[12%] px-3 text-left text-[11px] font-semibold">Time</th>
										<th class="h-8 w-[13%] px-3 text-left text-[11px] font-semibold">Client</th>
										<th class="h-8 w-[16%] px-3 text-left text-[11px] font-semibold">Profile</th>
										<th class="h-8 w-[14%] px-3 text-left text-[11px] font-semibold">Tool</th>
										<th class="h-8 px-3 text-left text-[11px] font-semibold">Statement / Detail</th>
										<th class="h-8 w-[12%] px-3 text-right text-[11px] font-semibold">Outcome</th>
									</tr>
								</thead>
								<tbody>
									{#each auditLogs as entry (entry.id)}
										<tr class="h-9 border-b last:border-b-0 hover:bg-[var(--surface-hover)]">
											<td class="text-muted-foreground px-3 font-mono text-[10.5px]">
												{formatTime(entry.timestamp)}
											</td>
											<td class="truncate px-3 font-mono text-[11px]">{entry.clientId}</td>
											<td class="truncate px-3 text-[11.5px]">{entry.profileName || '-'}</td>
											<td class="truncate px-3 font-mono text-[11px]">{entry.toolName}</td>
											<td
												class="text-muted-foreground truncate px-3 font-mono text-[11px]"
												title={entry.errorMessage || entry.statement}
											>
												{entry.errorMessage || entry.statement || `${entry.rowCount} items`}
											</td>
											<td class="px-3 text-right">
												<span
													class="inline-flex h-5 items-center rounded border px-1.5 font-mono text-[10.5px] font-medium {outcomeTone(
														entry.outcome
													)}"
												>
													{entry.outcome}
												</span>
											</td>
										</tr>
									{:else}
										<tr>
											<td colspan="6" class="text-muted-foreground h-24 text-center text-[12px]">
												No MCP tool calls recorded yet.
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					</div>
				{/if}
			</div>
		</div>
	</div>
{/if}
