<script lang="ts">
	import {
		Check,
		ChevronRight,
		CircleAlert,
		KeyRound,
		Loader2,
		LockKeyhole,
		Plus,
		RefreshCw,
		Search,
		Shield,
		ShieldAlert,
		Trash2,
		UserRound,
		UsersRound,
		X
	} from 'lucide-svelte';
	import {
		ApplySecurityChange,
		GetSecurityOverview,
		PreviewSecurityChange
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { database } from '$lib/bindings/models';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { createServiceError } from '$lib/errors/service';
	import { BACKEND_RESTART_MESSAGE, hasBackendMethod } from '$lib/wails/backendCompatibility';
	import { addConsoleLog, updateStatus } from '$lib/stores/status.svelte';
	import FilterCombobox from '$lib/components/ui/FilterCombobox.svelte';
	import { providerOption } from '$lib/config/application';

	type EditorKind = 'account' | 'privilege' | 'membership' | 'drop';

	let connectionId = $state('');
	let overview = $state<database.SecurityOverview | null>(null);
	let selectedKey = $state('');
	let search = $state('');
	let loading = $state(false);
	let error = $state('');
	let initialized = false;

	let editorOpen = $state(false);
	let editorKind = $state<EditorKind>('account');
	let editorAction = $state('create_principal');
	let principalName = $state('');
	let principalHost = $state('%');
	let principalKind = $state('user');
	let principalScope = $state('database');
	let password = $state('');
	let canLogin = $state(true);
	let superuser = $state(false);
	let createDb = $state(false);
	let createRole = $state(false);
	let inherit = $state(true);
	let replication = $state(false);
	let bypassRls = $state(false);
	let locked = $state(false);
	let principalLogin = $state('');

	let grantee = $state('');
	let granteeHost = $state('');
	let role = $state('');
	let roleHost = $state('');
	let roleScope = $state('');
	let objectType = $state('table');
	let grantSchema = $state('');
	let grantObject = $state('');
	let privilege = $state('SELECT');
	let grantable = $state(false);

	let changePreview = $state<database.SecurityChangePreview | null>(null);
	let previewRequest = $state<database.SecurityChangeRequest | null>(null);
	let previewing = $state(false);
	let applying = $state(false);
	let reviewed = $state(false);
	let destructiveConfirmation = $state('');
	let editorError = $state('');

	const connections = $derived(connectionStore.connections);
	const connectionOptions = $derived(
		connections.map((item) => ({
			value: item.id,
			label: `${item.name || item.database} · ${providerOption(item.driver).name} · ${item.database}`
		}))
	);
	const selectedPrincipal = $derived(
		overview?.principals.find((principal) => principalKey(principal) === selectedKey) ?? null
	);
	const filteredPrincipals = $derived(
		(overview?.principals ?? []).filter((principal) => {
			const term = search.trim().toLowerCase();
			if (!term) return true;
			return `${principal.name} ${principal.host ?? ''} ${principal.kind} ${principal.scope ?? ''}`
				.toLowerCase()
				.includes(term);
		})
	);
	const canApply = $derived(
		Boolean(
			changePreview &&
				previewRequest &&
				reviewed &&
				(!changePreview.destructive || destructiveConfirmation === confirmationValue()) &&
				!applying
		)
	);
	const isPostgres = $derived(overview?.engine === 'postgres');
	const isOracle = $derived(overview?.engine === 'oracle');
	const isSQLServer = $derived(overview?.engine === 'sqlserver');
	const usesAccountHost = $derived(overview?.engine === 'mysql');
	const principalKindOptions = $derived(
		isSQLServer
			? [
					{ value: 'login', label: 'Server login' },
					{ value: 'user', label: 'Database user' },
					{ value: 'role', label: 'Server / database role' }
				]
			: [
					{ value: 'user', label: 'User / login' },
					{ value: 'role', label: 'Role' }
				]
	);
	const loginOptions = $derived([
		{ value: '', label: 'Contained user / no mapped login' },
		...(overview?.principals ?? [])
			.filter((principal) => principal.kind === 'login')
			.map((principal) => ({ value: principal.name, label: principal.name }))
	]);
	const objectTypeOptions = $derived(
		isSQLServer
			? selectedPrincipal?.scope === 'server'
				? [{ value: 'server', label: 'Server' }]
				: [
						{ value: 'database', label: 'Database' },
						{ value: 'schema', label: 'Schema' },
						{ value: 'table', label: 'Table' },
						{ value: 'view', label: 'View' },
						{ value: 'procedure', label: 'Procedure' },
						{ value: 'function', label: 'Function' }
					]
			: isOracle
				? [
						{ value: 'system', label: 'System' },
						{ value: 'table', label: 'Table' },
						{ value: 'view', label: 'View' },
						{ value: 'materialized view', label: 'Materialized view' },
						{ value: 'sequence', label: 'Sequence' },
						{ value: 'procedure', label: 'Procedure' },
						{ value: 'function', label: 'Function' },
						{ value: 'package', label: 'Package' },
						{ value: 'type', label: 'Type' },
						{ value: 'directory', label: 'Directory' }
					]
				: isPostgres
					? [
							{ value: 'database', label: 'Database' },
							{ value: 'schema', label: 'Schema' },
							{ value: 'table', label: 'Table' },
							{ value: 'all_tables_in_schema', label: 'All tables in schema' },
							{ value: 'sequence', label: 'Sequence' }
						]
					: [
							{ value: 'global', label: 'Global' },
							{ value: 'database', label: 'Database' },
							{ value: 'table', label: 'Table' }
						]
	);
	const privilegeOptions = $derived(
		isSQLServer
			? objectType === 'server'
				? [
						'CONNECT SQL',
						'ALTER ANY LOGIN',
						'ALTER ANY SERVER ROLE',
						'CONTROL SERVER',
						'VIEW ANY DATABASE',
						'VIEW SERVER STATE',
						'VIEW SERVER PERFORMANCE STATE'
					]
				: objectType === 'database'
					? [
							'CONNECT',
							'CONTROL',
							'CREATE TABLE',
							'CREATE VIEW',
							'CREATE PROCEDURE',
							'CREATE FUNCTION',
							'ALTER ANY USER',
							'ALTER ANY ROLE',
							'ALTER ANY SCHEMA',
							'BACKUP DATABASE',
							'BACKUP LOG',
							'VIEW DATABASE STATE',
							'VIEW DEFINITION'
						]
					: objectType === 'schema'
						? [
								'SELECT',
								'INSERT',
								'UPDATE',
								'DELETE',
								'EXECUTE',
								'ALTER',
								'CONTROL',
								'REFERENCES',
								'VIEW DEFINITION'
							]
						: objectType === 'procedure'
							? ['EXECUTE', 'CONTROL', 'VIEW DEFINITION']
							: objectType === 'function'
								? ['SELECT', 'EXECUTE', 'REFERENCES', 'CONTROL', 'VIEW DEFINITION']
								: [
										'SELECT',
										'INSERT',
										'UPDATE',
										'DELETE',
										'REFERENCES',
										'ALTER',
										'CONTROL',
										'VIEW DEFINITION'
									]
			: isOracle
				? objectType === 'system'
					? [
							'ALTER SYSTEM',
							'ALTER USER',
							'CREATE ANY INDEX',
							'CREATE PROCEDURE',
							'CREATE ROLE',
							'CREATE SEQUENCE',
							'CREATE SESSION',
							'CREATE TABLE',
							'CREATE TRIGGER',
							'CREATE TYPE',
							'CREATE USER',
							'CREATE VIEW',
							'DELETE ANY TABLE',
							'DROP USER',
							'EXECUTE ANY PROCEDURE',
							'GRANT ANY ROLE',
							'INSERT ANY TABLE',
							'SELECT ANY DICTIONARY',
							'SELECT ANY TABLE',
							'UPDATE ANY TABLE'
						]
					: objectType === 'table'
						? [
								'SELECT',
								'READ',
								'INSERT',
								'UPDATE',
								'DELETE',
								'ALTER',
								'FLASHBACK',
								'INDEX',
								'REFERENCES'
							]
						: objectType === 'view'
							? ['SELECT', 'READ', 'INSERT', 'UPDATE', 'DELETE']
							: objectType === 'materialized view'
								? ['SELECT', 'READ']
								: objectType === 'sequence'
									? ['SELECT', 'ALTER']
									: objectType === 'type'
										? ['EXECUTE', 'DEBUG', 'UNDER']
										: objectType === 'directory'
											? ['READ', 'WRITE', 'EXECUTE']
											: ['EXECUTE', 'DEBUG']
				: isPostgres
					? objectType === 'database'
						? ['CONNECT', 'CREATE', 'TEMPORARY']
						: objectType === 'schema'
							? ['USAGE', 'CREATE']
							: objectType === 'sequence'
								? ['USAGE', 'SELECT', 'UPDATE', 'ALL']
								: [
										'SELECT',
										'INSERT',
										'UPDATE',
										'DELETE',
										'TRUNCATE',
										'REFERENCES',
										'TRIGGER',
										'ALL'
									]
					: [
							'SELECT',
							'INSERT',
							'UPDATE',
							'DELETE',
							'CREATE',
							'DROP',
							'ALTER',
							'INDEX',
							'REFERENCES',
							'EXECUTE',
							'CREATE VIEW',
							'SHOW VIEW',
							'TRIGGER',
							'EVENT',
							'CREATE ROUTINE',
							'ALTER ROUTINE',
							'PROCESS',
							'ALL'
						]
	);
	const needsGrantSchema = $derived(
		isSQLServer
			? ['schema', 'table', 'view', 'procedure', 'function'].includes(objectType)
			: isOracle
				? objectType !== 'system' && objectType !== 'directory'
				: objectType !== 'global' && objectType !== 'database'
	);
	const needsGrantObject = $derived(
		isSQLServer
			? ['table', 'view', 'procedure', 'function'].includes(objectType)
			: isOracle
				? objectType !== 'system'
				: objectType === 'database' || objectType === 'table' || objectType === 'sequence'
	);
	const privilegeSelectOptions = $derived(
		privilegeOptions.map((item) => ({ value: item, label: item }))
	);
	const roleOptions = $derived(
		(overview?.principals ?? [])
			.filter(
				(principal) =>
					principal.kind === 'role' &&
					principal.name !== grantee &&
					(!isSQLServer || principal.scope === (selectedPrincipal?.scope ?? 'database'))
			)
			.map((principal) => ({
				value: principal.name,
				label: principal.scope ? `${principal.name} · ${principal.scope}` : principal.name
			}))
	);

	$effect(() => {
		if (initialized || connections.length === 0) return;
		initialized = true;
		connectionId = (connectionStore.activeConnection ?? connections[0]).id;
		void loadOverview();
	});

	function principalKey(principal: database.DatabasePrincipal): string {
		return `${principal.name}\u0000${principal.host ?? ''}\u0000${principal.kind}\u0000${principal.scope ?? ''}`;
	}

	function principalLookupContext(principal: database.DatabasePrincipal): string {
		return principal.scope || principal.host || '';
	}

	async function loadOverview(preferredName = '', preferredContext = ''): Promise<void> {
		if (!connectionId) return;
		loading = true;
		error = '';
		try {
			let response = await GetSecurityOverview(connectionId, preferredName, preferredContext);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not load database security');
			}
			let loaded = response.data ?? null;
			if (loaded?.supported && !preferredName && loaded.principals.length > 0) {
				const existing = loaded.principals.find(
					(principal) => principalKey(principal) === selectedKey
				);
				const first = existing ?? loaded.principals[0];
				response = await GetSecurityOverview(
					connectionId,
					first.name,
					principalLookupContext(first)
				);
				if (response.errors?.length) {
					throw createServiceError(response.errors[0], 'Could not load grants');
				}
				loaded = response.data ?? loaded;
				selectedKey = principalKey(first);
			} else if (preferredName && loaded) {
				const selected =
					loaded.principals.find(
						(principal) =>
							principal.name === preferredName &&
							principalLookupContext(principal) === preferredContext
					) ?? loaded.principals.find((principal) => principalKey(principal) === selectedKey);
				if (selected) selectedKey = principalKey(selected);
			}
			overview = loaded;
		} catch (loadError: any) {
			error = loadError?.message ?? 'Could not load database security.';
			overview = null;
		} finally {
			loading = false;
		}
	}

	async function selectPrincipal(principal: database.DatabasePrincipal): Promise<void> {
		selectedKey = principalKey(principal);
		await loadOverview(principal.name, principalLookupContext(principal));
	}

	function resetPreview(): void {
		changePreview = null;
		previewRequest = null;
		reviewed = false;
		destructiveConfirmation = '';
		editorError = '';
	}

	function openAccountEditor(
		action: 'create_principal' | 'alter_principal',
		principal?: database.DatabasePrincipal | null
	): void {
		editorOpen = true;
		editorKind = 'account';
		editorAction = action;
		principalName = principal?.name ?? '';
		principalHost = principal?.host ?? '%';
		principalKind = principal?.kind ?? 'user';
		principalScope = principal?.scope ?? (principal?.kind === 'login' ? 'server' : 'database');
		password = '';
		canLogin = principal?.canLogin ?? true;
		superuser = principal?.superuser ?? false;
		createDb = principal?.createDb ?? false;
		createRole = principal?.createRole ?? false;
		inherit = principal?.inherit ?? true;
		replication = principal?.replication ?? false;
		bypassRls = principal?.bypassRls ?? false;
		locked = principal?.locked ?? false;
		principalLogin = principal?.login ?? '';
		resetPreview();
	}

	function openDropEditor(): void {
		if (!selectedPrincipal) return;
		openAccountEditor('alter_principal', selectedPrincipal);
		editorKind = 'drop';
		editorAction = 'drop_principal';
	}

	function openPrivilegeEditor(
		action: 'grant_privilege' | 'revoke_privilege' = 'grant_privilege',
		existing?: database.DatabaseGrant
	): void {
		if (!selectedPrincipal) return;
		editorOpen = true;
		editorKind = 'privilege';
		editorAction = action;
		grantee = selectedPrincipal.name;
		granteeHost = selectedPrincipal.host ?? '';
		objectType =
			existing?.objectType && existing.objectType !== 'statement'
				? existing.objectType
				: isSQLServer && selectedPrincipal.scope === 'server'
					? 'server'
					: isPostgres || isOracle
						? 'table'
						: 'database';
		grantSchema = existing?.schema ?? '';
		grantObject = existing?.object ?? '';
		privilege =
			existing?.privilege && existing.privilege !== 'GRANT' ? existing.privilege : 'SELECT';
		grantable = existing?.grantable ?? false;
		resetPreview();
	}

	function openMembershipEditor(
		action: 'grant_role' | 'revoke_role' = 'grant_role',
		existing?: database.DatabaseGrant
	): void {
		if (!selectedPrincipal) return;
		editorOpen = true;
		editorKind = 'membership';
		editorAction = action;
		grantee = selectedPrincipal.name;
		granteeHost = selectedPrincipal.host ?? '';
		role = existing?.role ?? '';
		roleHost = '';
		roleScope =
			(overview?.principals ?? []).find(
				(principal) =>
					principal.kind === 'role' &&
					principal.name === role &&
					(!isSQLServer || principal.scope === selectedPrincipal.scope)
			)?.scope ?? '';
		grantable = existing?.grantable ?? false;
		resetPreview();
	}

	function closeEditor(): void {
		if (applying) return;
		editorOpen = false;
		password = '';
		resetPreview();
	}

	function buildRequest(): database.SecurityChangeRequest {
		return new database.SecurityChangeRequest({
			action: editorAction,
			principal: new database.PrincipalOptions({
				name: principalName.trim(),
				host: principalHost.trim(),
				kind: principalKind,
				scope: principalScope,
				password,
				canLogin,
				superuser,
				createDb,
				createRole,
				inherit,
				replication,
				bypassRls,
				locked,
				login: principalLogin.trim()
			}),
			grant: new database.GrantOptions({
				grantee: grantee.trim(),
				granteeHost: granteeHost.trim(),
				role: role.trim(),
				roleHost: roleHost.trim(),
				objectType: editorKind === 'membership' && isSQLServer ? roleScope : objectType,
				schema: grantSchema.trim(),
				object: grantObject.trim(),
				privilege,
				grantable
			})
		});
	}

	async function previewChange(): Promise<void> {
		if (!hasBackendMethod('PreviewSecurityChange')) {
			editorError = BACKEND_RESTART_MESSAGE;
			return;
		}
		previewing = true;
		resetPreview();
		try {
			const request = buildRequest();
			const response = await PreviewSecurityChange(connectionId, request);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not preview security change');
			}
			changePreview = response.data ?? null;
			previewRequest = request;
			if (!changePreview) throw new Error('Security preview returned no data.');
		} catch (previewError: any) {
			editorError = previewError?.message ?? 'Could not preview security change.';
		} finally {
			previewing = false;
		}
	}

	function confirmationValue(): string {
		if (editorKind === 'privilege' || editorKind === 'membership') return grantee;
		return principalName;
	}

	async function applyChange(): Promise<void> {
		if (!changePreview || !previewRequest || !canApply) return;
		applying = true;
		editorError = '';
		try {
			const response = await ApplySecurityChange(
				connectionId,
				new database.ApplySecurityChangeRequest({
					change: previewRequest,
					fingerprint: changePreview.fingerprint
				})
			);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Security change failed');
			}
			const summary = changePreview.summary;
			updateStatus(summary, 'success');
			addConsoleLog(`Security change applied: ${summary}`, 'success');
			const reloadName =
				editorAction === 'drop_principal' ? '' : editorKind === 'account' ? principalName : grantee;
			const reloadContext = isSQLServer
				? editorKind === 'account'
					? principalScope
					: (selectedPrincipal?.scope ?? '')
				: editorKind === 'account'
					? principalHost
					: granteeHost;
			closeEditor();
			await loadOverview(reloadName, reloadContext);
		} catch (applyError: any) {
			editorError = applyError?.message ?? 'Security change failed.';
			updateStatus(editorError, 'error');
		} finally {
			applying = false;
		}
	}

	function objectLabel(grant: database.DatabaseGrant): string {
		if (grant.statement) return grant.statement;
		if (grant.objectType === 'role') return grant.role || grant.object;
		const qualified = [grant.schema, grant.object].filter(Boolean).join('.');
		return qualified || grant.objectType;
	}
</script>

<div class="flex min-h-0 flex-1 flex-col overflow-hidden">
	<div
		class="flex min-h-13 shrink-0 flex-wrap items-center gap-3 border-b bg-[var(--surface-sunken)] px-4 py-2"
	>
		<label class="flex min-w-0 flex-1 items-center gap-2">
			<span class="text-muted-foreground text-[11px] font-semibold">Connection</span>
			<FilterCombobox
				id="security-connection"
				class="max-w-sm min-w-0 flex-1"
				options={connectionOptions}
				value={connectionId}
				onChange={(value) => {
					connectionId = value;
					selectedKey = '';
					void loadOverview();
				}}
				searchable={connections.length > 8}
				searchPlaceholder="Find connection…"
				triggerClass="h-8 px-2.5 text-[12px]"
			/>
		</label>
		{#if overview}
			<span class="text-muted-foreground text-[11px]">
				Connected as <strong class="text-foreground font-mono"
					>{overview.currentUser || 'unknown'}</strong
				>
			</span>
		{/if}
		<button
			type="button"
			class="rt-toolbar-button h-8 w-8 cursor-pointer"
			onclick={() =>
				loadOverview(
					selectedPrincipal?.name,
					selectedPrincipal ? principalLookupContext(selectedPrincipal) : ''
				)}
			disabled={loading}
			title="Refresh security"
		>
			<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
		</button>
	</div>

	{#if error}
		<div
			class="border-danger-border bg-danger-soft text-danger-foreground m-4 mb-0 flex items-start gap-2 rounded-md border px-3 py-2 text-[12px]"
		>
			<CircleAlert class="mt-0.5 h-4 w-4 shrink-0" />
			{error}
		</div>
	{/if}

	{#if loading && !overview}
		<div class="flex flex-1 items-center justify-center">
			<Loader2 class="text-muted-foreground h-5 w-5 animate-spin" />
		</div>
	{:else if overview && !overview.supported}
		<div class="flex flex-1 items-center justify-center p-8 text-center">
			<div class="max-w-sm">
				<LockKeyhole class="text-muted-foreground mx-auto h-7 w-7" />
				<h3 class="mt-3 text-[13px] font-bold">Database principals are not available</h3>
				<p class="text-muted-foreground mt-1 text-[12px] leading-relaxed">{overview.message}</p>
			</div>
		</div>
	{:else if overview}
		<div
			class="grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(150px,0.45fr)_minmax(0,1fr)] overflow-hidden md:grid-cols-[236px_minmax(0,1fr)] md:grid-rows-1 xl:grid-cols-[276px_minmax(0,1fr)]"
		>
			<aside
				class="flex min-h-0 flex-col border-b bg-[var(--surface-sunken)] md:border-r md:border-b-0"
			>
				<div class="space-y-2 border-b p-3">
					<div class="rt-input flex h-8 items-center gap-2 px-2.5">
						<Search class="text-muted-foreground h-3.5 w-3.5" />
						<input
							class="min-w-0 flex-1 bg-transparent text-[12px] outline-none"
							bind:value={search}
							placeholder="Filter users and roles"
						/>
					</div>
					<button
						type="button"
						class="rt-primary-button flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 rounded-md text-[12px] font-semibold"
						onclick={() => openAccountEditor('create_principal')}
					>
						<Plus class="h-3.5 w-3.5" />
						New principal
					</button>
				</div>
				<div class="min-h-0 flex-1 overflow-y-auto p-2">
					{#each filteredPrincipals as principal (principalKey(principal))}
						<button
							type="button"
							class="mb-1 flex w-full cursor-pointer items-center gap-2.5 rounded-md border px-2.5 py-2 text-left {principalKey(
								principal
							) === selectedKey
								? 'border-border bg-[var(--surface-raised)]'
								: 'border-transparent hover:bg-[var(--surface-hover)]'}"
							onclick={() => selectPrincipal(principal)}
						>
							{#if principal.kind === 'role'}
								<UsersRound class="text-muted-foreground h-4 w-4 shrink-0" />
							{:else}
								<UserRound class="text-muted-foreground h-4 w-4 shrink-0" />
							{/if}
							<span class="min-w-0 flex-1">
								<span class="block truncate font-mono text-[12px] font-semibold"
									>{principal.name}</span
								>
								<span class="text-muted-foreground mt-0.5 block truncate text-[11px]">
									{principal.host ? `@${principal.host} · ` : ''}{principal.kind}{principal.scope
										? ` · ${principal.scope}`
										: ''}
								</span>
							</span>
							{#if principal.locked}
								<LockKeyhole class="text-warning-foreground h-3.5 w-3.5" />
							{/if}
							<ChevronRight class="text-muted-foreground h-3.5 w-3.5" />
						</button>
					{/each}
				</div>
			</aside>

			<section class="flex min-h-0 min-w-0 flex-col overflow-hidden">
				{#if selectedPrincipal}
					<header class="flex shrink-0 flex-wrap items-center gap-3 border-b px-4 py-3">
						<Shield class="text-muted-foreground h-5 w-5 shrink-0" />
						<div class="min-w-0 flex-1">
							<h3 class="truncate font-mono text-[13px] font-bold">
								{selectedPrincipal.name}{selectedPrincipal.host ? `@${selectedPrincipal.host}` : ''}
							</h3>
							<p class="text-muted-foreground mt-0.5 text-[11px]">
								{selectedPrincipal.kind}{selectedPrincipal.scope
									? ` · ${selectedPrincipal.scope}`
									: ''} · {selectedPrincipal.canLogin
									? 'login enabled'
									: 'no login'}{selectedPrincipal.authMethod
									? ` · ${selectedPrincipal.authMethod}`
									: ''}
							</p>
						</div>
						<button
							type="button"
							class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
							onclick={() => openMembershipEditor()}
						>
							<UsersRound class="h-3.5 w-3.5" />
							Role
						</button>
						<button
							type="button"
							class="rt-toolbar-button h-8 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
							onclick={() => openPrivilegeEditor()}
						>
							<KeyRound class="h-3.5 w-3.5" />
							Grant
						</button>
						{#if !(isSQLServer && selectedPrincipal.kind === 'role')}
							<button
								type="button"
								class="rt-toolbar-button h-8 cursor-pointer px-2.5 text-[12px] font-medium"
								onclick={() => openAccountEditor('alter_principal', selectedPrincipal)}
							>
								Edit
							</button>
						{/if}
						<button
							type="button"
							class="rt-toolbar-button hover:text-destructive h-8 w-8 cursor-pointer"
							onclick={openDropEditor}
							title="Drop principal"
						>
							<Trash2 class="h-3.5 w-3.5" />
						</button>
					</header>

					<div class="min-h-0 flex-1 overflow-y-auto p-4">
						<div class="mb-4 flex flex-wrap gap-1.5">
							{#if selectedPrincipal.superuser}
								<span
									class="border-danger-border bg-danger-soft text-danger-foreground rounded border px-2 py-0.5 font-mono text-[11px] font-semibold"
									>SUPERUSER</span
								>
							{/if}
							{#if selectedPrincipal.createDb}
								<span class="bg-muted rounded px-2 py-0.5 font-mono text-[11px] font-medium"
									>CREATEDB</span
								>
							{/if}
							{#if selectedPrincipal.createRole}
								<span class="bg-muted rounded px-2 py-0.5 font-mono text-[11px] font-medium"
									>CREATEROLE</span
								>
							{/if}
							{#if selectedPrincipal.replication}
								<span class="bg-muted rounded px-2 py-0.5 font-mono text-[11px] font-medium"
									>REPLICATION</span
								>
							{/if}
							{#if selectedPrincipal.bypassRls}
								<span class="bg-muted rounded px-2 py-0.5 font-mono text-[11px] font-medium"
									>BYPASSRLS</span
								>
							{/if}
							{#if !selectedPrincipal.superuser && !selectedPrincipal.createDb && !selectedPrincipal.createRole && !selectedPrincipal.replication && !selectedPrincipal.bypassRls}
								<span class="text-muted-foreground text-[11px]">No elevated role attributes</span>
							{/if}
						</div>

						<div class="mb-2 flex items-center justify-between">
							<div>
								<h4 class="text-[12px] font-semibold">Effective grants shown by the engine</h4>
								<p class="text-muted-foreground mt-0.5 text-[11px] tabular-nums">
									{overview.grants.length} grant{overview.grants.length === 1 ? '' : 's'}
								</p>
							</div>
						</div>
						{#if overview.grants.length === 0}
							<div class="rounded-md border border-dashed p-8 text-center">
								<KeyRound class="text-muted-foreground mx-auto h-5 w-5" />
								<p class="mt-2 text-[12px] font-semibold">No direct grants found</p>
							</div>
						{:else}
							<div class="overflow-hidden rounded-md border">
								{#each overview.grants as grant, index}
									<div class="flex items-center gap-3 px-3.5 py-2.5 {index > 0 ? 'border-t' : ''}">
										<KeyRound class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
										<span class="min-w-0 flex-1">
											<span class="block truncate font-mono text-[12px]">
												{grant.statement ||
													`${grant.state === 'deny' ? 'DENY ' : ''}${grant.privilege} · ${objectLabel(grant)}`}
											</span>
											{#if !grant.statement}
												<span class="text-muted-foreground mt-0.5 block text-[11px]">
													{grant.objectType}{grant.grantable ? ' · grant option' : ''}
												</span>
											{/if}
										</span>
										{#if !grant.statement}
											<button
												type="button"
												class="rt-toolbar-button h-7 cursor-pointer px-2.5 text-[11px] font-medium"
												onclick={() =>
													grant.objectType === 'role'
														? openMembershipEditor('revoke_role', grant)
														: openPrivilegeEditor('revoke_privilege', grant)}
											>
												Revoke
											</button>
										{/if}
									</div>
								{/each}
							</div>
						{/if}
					</div>
				{:else}
					<div class="flex flex-1 items-center justify-center text-center">
						<div>
							<Shield class="text-muted-foreground mx-auto h-6 w-6" />
							<p class="mt-2 text-[12px] font-semibold">Select a user or role</p>
						</div>
					</div>
				{/if}
			</section>
		</div>
	{/if}
</div>

{#if editorOpen}
	<div class="bg-overlay/35 absolute inset-0 z-20 flex justify-end">
		<button
			type="button"
			class="absolute inset-0 cursor-default"
			onclick={closeEditor}
			aria-label="Close security editor"
		></button>
		<aside
			class="relative flex h-full w-full max-w-[440px] flex-col border-l bg-[var(--surface-raised)] shadow-2xl"
		>
			<header class="flex h-14 shrink-0 items-center gap-3 border-b px-4">
				{#if editorKind === 'account'}
					<UserRound class="text-primary h-4 w-4 shrink-0" />
				{:else if editorKind === 'drop'}
					<ShieldAlert class="text-danger-foreground h-4 w-4 shrink-0" />
				{:else}
					<KeyRound class="text-primary h-4 w-4 shrink-0" />
				{/if}
				<div class="min-w-0 flex-1">
					<h3 class="text-[13px] font-bold capitalize">
						{editorAction.replaceAll('_', ' ')}
					</h3>
					<p class="text-muted-foreground mt-0.5 text-[11px]">
						SQL preview and explicit review are required
					</p>
				</div>
				<button
					type="button"
					class="rt-toolbar-button h-8 w-8 cursor-pointer"
					onclick={closeEditor}
				>
					<X class="h-4 w-4" />
				</button>
			</header>

			<div class="min-h-0 flex-1 overflow-y-auto p-4">
				{#if editorError}
					<div
						class="border-danger-border bg-danger-soft text-danger-foreground mb-3 rounded-md border px-3 py-2 text-[12px]"
					>
						{editorError}
					</div>
				{/if}

				{#if editorKind === 'account' || editorKind === 'drop'}
					<div class="grid grid-cols-2 gap-3">
						<label class="col-span-2">
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Name</span>
							<input
								class="rt-input h-9 w-full px-2.5 text-[12px]"
								bind:value={principalName}
								disabled={editorAction !== 'create_principal'}
								oninput={resetPreview}
							/>
						</label>
						{#if usesAccountHost}
							<label>
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Host</span>
								<input
									class="rt-input h-9 w-full px-2.5 text-[12px]"
									bind:value={principalHost}
									disabled={editorAction !== 'create_principal'}
									oninput={resetPreview}
								/>
							</label>
						{/if}
						<label
							class={!usesAccountHost && !(isSQLServer && principalKind === 'role')
								? 'col-span-2'
								: ''}
						>
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Kind</span>
							<FilterCombobox
								id="security-principal-kind"
								options={principalKindOptions}
								value={principalKind}
								onChange={(value) => {
									principalKind = value;
									principalScope = value === 'login' ? 'server' : 'database';
									if (value !== 'user') principalLogin = '';
									resetPreview();
								}}
								disabled={editorAction !== 'create_principal'}
								searchable={false}
								triggerClass="h-9 px-2.5 text-[12px]"
							/>
						</label>
						{#if isSQLServer && principalKind === 'role'}
							<label>
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold"
									>Role scope</span
								>
								<FilterCombobox
									id="security-principal-scope"
									options={[
										{ value: 'database', label: 'Database' },
										{ value: 'server', label: 'Server' }
									]}
									value={principalScope}
									onChange={(value) => {
										principalScope = value;
										resetPreview();
									}}
									disabled={editorAction !== 'create_principal'}
									searchable={false}
									triggerClass="h-9 px-2.5 text-[12px]"
								/>
							</label>
						{/if}
						{#if editorKind !== 'drop' && isSQLServer && principalKind === 'user'}
							<label class="col-span-2">
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">
									Mapped server login
								</span>
								<FilterCombobox
									id="security-principal-login"
									options={loginOptions}
									value={principalLogin}
									onChange={(value) => {
										principalLogin = value;
										if (value) password = '';
										resetPreview();
									}}
									searchable={loginOptions.length > 8}
									searchPlaceholder="Find login…"
									triggerClass="h-9 px-2.5 text-[12px]"
								/>
								<p class="text-muted-foreground mt-1 text-[11px] leading-relaxed">
									Leave empty for a contained user with a password, or a user without login when the
									password is also empty.
								</p>
							</label>
						{/if}
						{#if editorKind !== 'drop' && (principalKind === 'login' || (principalKind === 'user' && (!isSQLServer || !principalLogin)))}
							<label class="col-span-2">
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">
									Password {editorAction === 'alter_principal' ? '(leave blank to keep)' : ''}
								</span>
								<input
									type="password"
									class="rt-input h-9 w-full px-2.5 text-[12px]"
									bind:value={password}
									oninput={resetPreview}
									autocomplete="new-password"
								/>
							</label>
						{/if}
					</div>

					{#if editorKind === 'drop'}
						<div
							class="border-danger-border bg-danger-soft text-danger-foreground mt-4 rounded-md border p-3"
						>
							<p class="text-[12px] font-semibold">This removes the account and its grants.</p>
							<p class="mt-1 text-[11px] opacity-90">
								{isPostgres
									? 'Owned PostgreSQL objects must be reassigned before the role can be dropped.'
									: isOracle
										? 'Oracle refuses to drop a user that still owns objects; this workflow never adds CASCADE automatically.'
										: 'Review owned objects and active grants before removing this account.'}
							</p>
						</div>
					{:else if isPostgres}
						<div class="mt-4 grid grid-cols-2 gap-2">
							{#each [['Can login', 'canLogin'], ['Superuser', 'superuser'], ['Create database', 'createDb'], ['Create roles', 'createRole'], ['Inherit grants', 'inherit'], ['Replication', 'replication'], ['Bypass RLS', 'bypassRls']] as option}
								<label
									class="flex cursor-pointer items-center gap-2 rounded-md border p-2.5 text-[12px]"
								>
									<input
										type="checkbox"
										class="accent-primary"
										checked={option[1] === 'canLogin'
											? canLogin
											: option[1] === 'superuser'
												? superuser
												: option[1] === 'createDb'
													? createDb
													: option[1] === 'createRole'
														? createRole
														: option[1] === 'inherit'
															? inherit
															: option[1] === 'replication'
																? replication
																: bypassRls}
										onchange={(event) => {
											const value = event.currentTarget.checked;
											if (option[1] === 'canLogin') canLogin = value;
											else if (option[1] === 'superuser') superuser = value;
											else if (option[1] === 'createDb') createDb = value;
											else if (option[1] === 'createRole') createRole = value;
											else if (option[1] === 'inherit') inherit = value;
											else if (option[1] === 'replication') replication = value;
											else bypassRls = value;
											resetPreview();
										}}
									/>
									{option[0]}
								</label>
							{/each}
						</div>
					{:else if principalKind !== 'role'}
						<label
							class="mt-4 flex cursor-pointer items-center gap-2 rounded-md border p-3 text-[12px]"
						>
							<input
								type="checkbox"
								class="accent-primary"
								bind:checked={locked}
								onchange={() => {
									canLogin = !locked;
									resetPreview();
								}}
							/>
							{isSQLServer && principalKind === 'user'
								? 'Deny database connection'
								: 'Lock this account'}
						</label>
					{/if}
				{:else if editorKind === 'privilege'}
					<div class="grid grid-cols-2 gap-3">
						<label class="col-span-2">
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Grantee</span
							>
							<input class="rt-input h-9 w-full px-2.5 text-[12px]" bind:value={grantee} disabled />
						</label>
						<label>
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Scope</span>
							<FilterCombobox
								id="security-object-type"
								options={objectTypeOptions}
								value={objectType}
								onChange={(value) => {
									objectType = value;
									if (!privilegeOptions.includes(privilege)) {
										privilege = privilegeOptions[0];
									}
									resetPreview();
								}}
								searchable={false}
								triggerClass="h-9 px-2.5 text-[12px]"
							/>
						</label>
						<label>
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold"
								>Privilege</span
							>
							<FilterCombobox
								id="security-privilege"
								options={privilegeSelectOptions}
								value={privilege}
								onChange={(value) => {
									privilege = value;
									resetPreview();
								}}
								searchable={privilegeSelectOptions.length > 8}
								searchPlaceholder="Find privilege…"
								triggerClass="h-9 px-2.5 text-[12px]"
							/>
						</label>
						{#if needsGrantSchema}
							<label>
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">
									{isOracle ? 'Schema' : 'Schema / database'}
								</span>
								<input
									class="rt-input h-9 w-full px-2.5 text-[12px]"
									bind:value={grantSchema}
									oninput={resetPreview}
								/>
							</label>
						{/if}
						{#if needsGrantObject}
							<label class={objectType === 'database' ? 'col-span-2' : ''}>
								<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">
									{objectType === 'database'
										? 'Database'
										: objectType === 'directory'
											? 'Directory'
											: 'Object'}
								</span>
								<input
									class="rt-input h-9 w-full px-2.5 text-[12px]"
									bind:value={grantObject}
									oninput={resetPreview}
								/>
							</label>
						{/if}
						{#if editorAction === 'grant_privilege'}
							<label
								class="col-span-2 flex cursor-pointer items-center gap-2 rounded-md border p-3 text-[12px]"
							>
								<input
									type="checkbox"
									class="accent-primary"
									bind:checked={grantable}
									onchange={resetPreview}
								/>
								Allow this principal to grant the privilege to others
							</label>
						{/if}
					</div>
				{:else if editorKind === 'membership'}
					<div class="space-y-3">
						<label class="block">
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Grantee</span
							>
							<input class="rt-input h-9 w-full px-2.5 text-[12px]" bind:value={grantee} disabled />
						</label>
						<label class="block">
							<span class="text-muted-foreground mb-1 block text-[11px] font-semibold">Role</span>
							<FilterCombobox
								id="security-role"
								options={roleOptions}
								value={role}
								onChange={(value) => {
									role = value;
									roleScope =
										(overview?.principals ?? []).find(
											(principal) => principal.kind === 'role' && principal.name === value
										)?.scope ?? '';
									resetPreview();
								}}
								placeholder="Choose a role"
								searchable={roleOptions.length > 8}
								searchPlaceholder="Find role…"
								emptyText="No roles available"
								triggerClass="h-9 px-2.5 text-[12px]"
							/>
						</label>
						{#if editorAction === 'grant_role' && !isSQLServer}
							<label
								class="flex cursor-pointer items-center gap-2 rounded-md border p-3 text-[12px]"
							>
								<input
									type="checkbox"
									class="accent-primary"
									bind:checked={grantable}
									onchange={resetPreview}
								/>
								Allow administering this role membership
							</label>
						{/if}
					</div>
				{/if}

				{#if changePreview}
					<div class="mt-4 overflow-hidden rounded-md border">
						<div class="flex items-center justify-between border-b px-3 py-2">
							<span class="text-[12px] font-semibold">Reviewed SQL</span>
							{#if changePreview.destructive}
								<span class="text-danger-foreground font-mono text-[11px] font-semibold"
									>DESTRUCTIVE</span
								>
							{/if}
						</div>
						<pre
							class="rt-code-surface overflow-x-auto p-3 font-mono text-[12px] leading-relaxed whitespace-pre-wrap">{changePreview.sql}</pre>
					</div>
					{#each changePreview.warnings as warning}
						<p class="text-warning-foreground mt-2 text-[11px] leading-relaxed">
							{warning}
						</p>
					{/each}
				{/if}
			</div>

			<footer class="shrink-0 space-y-2.5 border-t p-4">
				{#if changePreview}
					<label class="flex cursor-pointer items-center gap-2 text-[12px]">
						<input type="checkbox" class="accent-primary" bind:checked={reviewed} />
						I reviewed the SQL and resulting access
					</label>
					{#if changePreview.destructive}
						<label class="block">
							<span class="text-muted-foreground mb-1 block text-[11px]">
								Type <strong class="font-mono">{confirmationValue()}</strong> to confirm
							</span>
							<input
								class="rt-input h-8 w-full px-2.5 font-mono text-[12px]"
								bind:value={destructiveConfirmation}
							/>
						</label>
					{/if}
				{/if}
				<div class="flex gap-2">
					<button
						type="button"
						class="rt-toolbar-button h-9 flex-1 cursor-pointer text-[12px] font-medium"
						onclick={closeEditor}
					>
						Cancel
					</button>
					{#if changePreview}
						<button
							type="button"
							class="rt-primary-button h-9 flex-1 cursor-pointer rounded-md text-[12px] font-semibold"
							onclick={applyChange}
							disabled={!canApply}
						>
							{#if applying}<Loader2 class="mr-2 inline h-3.5 w-3.5 animate-spin" />{/if}
							Apply change
						</button>
					{:else}
						<button
							type="button"
							class="rt-primary-button h-9 flex-1 cursor-pointer rounded-md text-[12px] font-semibold"
							onclick={previewChange}
							disabled={previewing}
						>
							{#if previewing}<Loader2 class="mr-2 inline h-3.5 w-3.5 animate-spin" />{/if}
							Review SQL
						</button>
					{/if}
				</div>
			</footer>
		</aside>
	</div>
{/if}
