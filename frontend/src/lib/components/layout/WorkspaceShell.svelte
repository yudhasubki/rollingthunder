<script lang="ts">
	import AppHeader from '$lib/components/layout/AppHeader.svelte';
	import ActivityRail, { type RailPanel } from '$lib/components/layout/ActivityRail.svelte';
	import AppSidebar from '$lib/components/layout/AppSidebar.svelte';
	import ConnectionsSidebar from '$lib/components/layout/ConnectionsSidebar.svelte';
	import WelcomeCanvas from '$lib/components/layout/WelcomeCanvas.svelte';
	import AppStatusBar from '$lib/components/layout/AppStatusBar.svelte';
	import BrandWordmark from '$lib/components/ui/BrandWordmark.svelte';
	import ConnectionManagerModal from '$lib/components/ConnectionManagerModal.svelte';
	import CommandPalette from '$lib/components/CommandPalette.svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import { mcpStatusStore } from '$lib/stores/mcpStatus.svelte';
	import { getSchemaInfo, getSchemas } from '$lib/stores/schema.svelte';
	import {
		hasChanges,
		discardStagedChanges,
		getCreateTableSubmit,
		getStagedChanges
	} from '$lib/stores/staged.svelte';
	import {
		updateStatus,
		addConsoleLog,
		updateDatabaseInfo,
		getConsoleLogs,
		getShowConsole,
		toggleConsole,
		clearConsoleLogs
	} from '$lib/stores/status.svelte';
	import {
		ApplyTableChanges,
		ConnectSavedConnection,
		GetCollectionStructures,
		GetDatabaseInfo,
		GetSavedConnections
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { database, db } from '$lib/bindings/models';
	import { getEngineUIProfile } from '$lib/database/engineProfile';
	import { createServiceError } from '$lib/errors/service';
	import {
		CONNECTION_TIMEOUT_SECONDS,
		cancelConnectionAttempt,
		createConnectionAttemptID,
		startConnectionElapsedTimer
	} from '$lib/connection/attempt';
	import {
		BACKEND_RESTART_MESSAGE,
		hasBackendMethod,
		isBackendVersionMismatch
	} from '$lib/wails/backendCompatibility';
	import {
		describeRow,
		formatChangeValue,
		getChangedColumns,
		getOriginalRow,
		stripInternalRowFields
	} from '$lib/table/changes';
	import type { Tab } from '$lib/models/Tab';
	import { onMount, tick } from 'svelte';
	import {
		Activity,
		Save,
		RotateCcw,
		X,
		Table2,
		Code,
		ChevronUp,
		ChevronDown,
		Terminal,
		Workflow,
		CircleCheck,
		CircleAlert,
		CircleX,
		Info,
		Trash2,
		Plus,
		Pencil,
		TriangleAlert,
		ShieldCheck,
		Loader2,
		Boxes
	} from 'lucide-svelte';

	import TableContent from '$lib/components/TableContent.svelte';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';

	// Lazy-loaded heavy secondary views and dialogs (cached once loaded)
	type LazyModule<T> = Promise<{ default: T }>;
	let queryEditorMod: LazyModule<any> | null = null;
	let createTableMod: LazyModule<any> | null = null;
	let schemaDiagramMod: LazyModule<any> | null = null;
	let databaseObjectMod: LazyModule<any> | null = null;
	let serverMonitorMod: LazyModule<any> | null = null;
	let diagnosticsDialogMod: LazyModule<any> | null = null;
	let mcpDialogMod: LazyModule<any> | null = null;
	let databaseToolsMod: LazyModule<any> | null = null;
	let importDialogMod: LazyModule<any> | null = null;

	const loadQueryEditor = () =>
		(queryEditorMod ??= import('$lib/components/QueryEditorContent.svelte'));
	const loadCreateTable = () =>
		(createTableMod ??= import('$lib/components/CreateTableContent.svelte'));
	const loadSchemaDiagram = () =>
		(schemaDiagramMod ??= import('$lib/components/SchemaDiagramContent.svelte'));
	const loadDatabaseObject = () =>
		(databaseObjectMod ??= import('$lib/components/DatabaseObjectContent.svelte'));
	const loadServerMonitor = () =>
		(serverMonitorMod ??= import('$lib/components/monitor/ServerMonitorContent.svelte'));
	const loadDiagnosticsDialog = () =>
		(diagnosticsDialogMod ??= import('$lib/components/DiagnosticsDialog.svelte'));
	const loadMCPDialog = () =>
		(mcpDialogMod ??= import('$lib/components/MCPGovernanceDialog.svelte'));
	const loadDatabaseTools = () =>
		(databaseToolsMod ??= import('$lib/components/DatabaseToolsDialog.svelte'));
	const loadImportDialog = () =>
		(importDialogMod ??= import('$lib/components/database/ImportDataDialog.svelte'));
	import { commandDefinitions, matchesShortcut, type CommandID } from '$lib/commands/shortcuts';
	import { shortcutStore } from '$lib/stores/shortcuts.svelte';
	import { focusTrap } from '$lib/actions/focusTrap';
	import {
		APPLICATION,
		APPLICATION_EVENTS,
		CONNECTION_DEFAULTS,
		type ProviderId
	} from '$lib/config/application';

	const tabs = $derived(tabsStore.tabs);
	const allTabs = $derived(tabsStore.allTabs);
	const activeTabId = $derived(tabsStore.activeTabId);
	const activeTab = $derived(tabsStore.activeTab);
	const activeConnectionId = $derived(connectionStore.activeConnection?.id ?? null);
	const activeEngineProfile = $derived(
		getEngineUIProfile(connectionStore.activeConnection?.driver)
	);
	const activeCreateTableSubmit = $derived(getCreateTableSubmit(activeTabId));
	const hasUnsavedChanges = $derived(
		hasChanges(activeTabId) ||
			(activeTab?.kind === 'createTable' && activeCreateTableSubmit !== null)
	);
	const showChangeActions = $derived(
		activeTab?.kind === 'table' || activeTab?.kind === 'createTable'
	);
	const canApplyChanges = $derived(showChangeActions && hasUnsavedChanges);
	const activeStagedChanges = $derived(activeTabId ? getStagedChanges(activeTabId) : null);
	const activeStagedCount = $derived(
		activeStagedChanges
			? activeStagedChanges.data.added.length +
					activeStagedChanges.data.updated.length +
					activeStagedChanges.data.deleted.length
			: 0
	);
	const consoleLogs = $derived(getConsoleLogs());
	const showConsole = $derived(getShowConsole());
	const latestConsoleLog = $derived(consoleLogs[0] ?? null);
	const consoleErrorCount = $derived(consoleLogs.filter((log) => log.level === 'error').length);
	const consoleWarningCount = $derived(consoleLogs.filter((log) => log.level === 'warn').length);

	// Saved connection profiles for unified shell sidebar & welcome canvas
	let savedProfiles = $state<db.SavedConnection[]>([]);
	let loadingProfiles = $state(false);
	let connectingProfileId = $state<string | null>(null);
	let connectionAttemptID = $state<string | null>(null);
	let connectionElapsedSeconds = $state(0);
	let cancellingConnection = $state(false);
	let stopConnectionElapsedTimer: (() => void) | null = null;
	let welcomeMessage = $state('');
	let welcomeMessageLevel = $state<'info' | 'error' | 'success'>('info');

	let connectionManagerOpen = $state(false);
	let connectionManagerStartNew = $state(false);
	let connectionManagerProfileId = $state<string | null>(null);
	let connectionManagerInitialDriver = $state<ProviderId | null>(null);
	let connectionManagerShowUrlImport = $state(false);

	const paletteTables = $derived.by(() => {
		if (!activeConnectionId) return [];
		const info = getSchemaInfo(activeConnectionId);
		const entries: { schema: string; name: string }[] = [];
		for (const [schema, detail] of Object.entries(info)) {
			for (const name of detail.tables || []) {
				entries.push({ schema, name });
			}
		}
		return entries;
	});

	let commandPaletteOpen = $state(false);
	let diagnosticsOpen = $state(false);
	let mcpGovernanceOpen = $state(false);
	let databaseToolsOpen = $state(false);
	let databaseToolsInitialTool = $state<'schema' | 'data' | 'backup' | 'security' | 'activity'>(
		'schema'
	);
	let sidebarPanel = $state<RailPanel>('connections');
	let sidebarVisible = $state(true);
	let previousConnectionId: string | null = null;
	let importDialogOpen = $state(false);
	let tabStripElement = $state<HTMLDivElement | null>(null);
	let reviewOpen = $state(false);
	let reviewTab = $state<Tab | null>(null);
	let reviewPrimaryKeys = $state<string[]>([]);
	let reviewLoading = $state(false);
	let applyingChanges = $state(false);
	let reviewError = $state('');
	let reviewErrorHint = $state('');
	let reviewRequestVersion = 0;
	let discardTarget = $state<Tab | null>(null);
	let discardClosesTab = $state(false);
	const reviewChanges = $derived(reviewTab ? getStagedChanges(reviewTab.id) : null);
	const reviewChangeCount = $derived(
		reviewChanges
			? reviewChanges.data.added.length +
					reviewChanges.data.updated.length +
					reviewChanges.data.deleted.length
			: 0
	);
	const discardChangesSnapshot = $derived(
		discardTarget ? getStagedChanges(discardTarget.id) : null
	);
	const discardChangeCount = $derived(
		discardChangesSnapshot
			? discardChangesSnapshot.data.added.length +
					discardChangesSnapshot.data.updated.length +
					discardChangesSnapshot.data.deleted.length
			: 0
	);

	// Automatically switch sidebar between Connections tree and Data explorer on session transitions
	$effect(() => {
		const currentId = activeConnectionId;
		if (currentId && !previousConnectionId) {
			sidebarPanel = 'data';
			sidebarVisible = true;
		} else if (!currentId && previousConnectionId) {
			sidebarPanel = 'connections';
			sidebarVisible = true;
		}
		previousConnectionId = currentId;
	});

	async function loadSavedProfiles() {
		if (!hasBackendMethod('GetSavedConnections')) return;
		loadingProfiles = true;
		try {
			const response = await GetSavedConnections();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not load saved connections');
			}
			savedProfiles = response.data || [];
		} catch (error: any) {
			welcomeMessage = isBackendVersionMismatch(error)
				? BACKEND_RESTART_MESSAGE
				: error?.message || 'Could not load saved connections';
			welcomeMessageLevel = 'error';
		} finally {
			loadingProfiles = false;
		}
	}

	function profileEndpointLabel(profile: db.SavedConnection): string {
		const driver = profile.config.driver || CONNECTION_DEFAULTS.provider;
		if (driver === 'sqlite') return profile.config.db;
		if (driver === 'redis') {
			return `${profile.config.host}:${profile.config.port || '6379'} / db ${profile.config.db || '0'}`;
		}
		return `${profile.config.host}:${profile.config.port} / ${profile.config.db}`;
	}

	async function connectSavedProfile(profile: db.SavedConnection) {
		if (connectingProfileId !== null) return;
		const attemptID = createConnectionAttemptID();
		connectingProfileId = profile.id;
		connectionAttemptID = attemptID;
		connectionElapsedSeconds = 0;
		cancellingConnection = false;
		stopConnectionElapsedTimer?.();
		stopConnectionElapsedTimer = startConnectionElapsedTimer((seconds) => {
			connectionElapsedSeconds = seconds;
		});
		const label = profile.config.name || profileEndpointLabel(profile);
		welcomeMessage = `Connecting to ${label} (timeout ${CONNECTION_TIMEOUT_SECONDS}s)…`;
		welcomeMessageLevel = 'info';
		updateStatus(`Connecting to ${label}…`, 'info');

		try {
			const response = await ConnectSavedConnection(profile.id, attemptID);
			if (response.errors?.length || !response.data?.connected) {
				throw createServiceError(response.errors?.[0], 'Connection failed');
			}
			await connectionStore.refreshConnections();
			sidebarPanel = 'data';
			sidebarVisible = true;
			welcomeMessage = '';
			updateStatus(`Connected to ${label}`, 'success');
			addConsoleLog(`Connected to ${label}`, 'success');
		} catch (error: any) {
			const detail = error?.message || 'Could not connect to the database';
			welcomeMessage = detail;
			welcomeMessageLevel =
				error?.code === 'CONNECTION_CANCELLED' || detail.toLowerCase().includes('cancelled')
					? 'info'
					: 'error';
			updateStatus(detail, welcomeMessageLevel === 'error' ? 'error' : 'info');
			if (welcomeMessageLevel === 'error') {
				addConsoleLog(detail, 'error');
			}
		} finally {
			if (connectionAttemptID === attemptID) {
				connectionAttemptID = null;
				stopConnectionElapsedTimer?.();
				stopConnectionElapsedTimer = null;
			}
			cancellingConnection = false;
			connectingProfileId = null;
		}
	}

	async function cancelProfileConnection() {
		if (!connectionAttemptID || cancellingConnection) return;
		cancellingConnection = true;
		welcomeMessage = 'Cancelling connection attempt…';
		welcomeMessageLevel = 'info';

		try {
			await cancelConnectionAttempt(connectionAttemptID);
		} catch (error: any) {
			cancellingConnection = false;
			welcomeMessage = error?.message || 'Could not cancel connection attempt';
			welcomeMessageLevel = 'error';
		}
	}

	async function handleSwitchActiveConnection(connectionId: string) {
		const switched = await connectionStore.switchToConnection(connectionId);
		if (switched) {
			sidebarPanel = 'data';
			sidebarVisible = true;
			window.dispatchEvent(new CustomEvent('connection-switched'));
		}
	}

	function openNewConnectionModal(driver: ProviderId | null = null, showUrlImport = false) {
		connectionManagerProfileId = null;
		connectionManagerStartNew = true;
		connectionManagerInitialDriver = driver;
		connectionManagerShowUrlImport = showUrlImport;
		connectionManagerOpen = true;
	}

	function openEditConnectionModal(profile: db.SavedConnection) {
		connectionManagerProfileId = profile.id;
		connectionManagerStartNew = false;
		connectionManagerInitialDriver = null;
		connectionManagerShowUrlImport = false;
		connectionManagerOpen = true;
	}

	$effect(() => {
		const activeId = activeTabId;
		const strip = tabStripElement;
		if (!activeId || !strip) return;

		let cancelled = false;
		void tick().then(() => {
			if (cancelled || tabsStore.activeTabId !== activeId) return;

			const activeTrigger = Array.from(strip.querySelectorAll<HTMLElement>('[role="tab"]')).find(
				(trigger) => trigger.dataset.value === activeId
			);

			activeTrigger?.scrollIntoView({
				behavior: 'smooth',
				block: 'nearest',
				inline: 'nearest'
			});
		});

		return () => {
			cancelled = true;
		};
	});

	$effect(() => {
		if (!tabsStore.activeTabId && tabsStore.tabs.length > 0) {
			tabsStore.setActive(tabsStore.tabs[0].id);
		}
	});

	$effect(() => {
		const connectionId = activeConnectionId;
		if (!connectionId) return;

		let cancelled = false;
		void GetDatabaseInfo(connectionId).then((res) => {
			if (cancelled) return;
			if (res.errors?.length > 0) {
				updateStatus(res.errors[0].detail, 'error');
				return;
			}
			updateDatabaseInfo(res.data);
			updateStatus('', 'info');
		});

		return () => {
			cancelled = true;
		};
	});

	onMount(() => {
		if (!hasBackendMethod('GetDiagnosticsSettings')) {
			welcomeMessage = BACKEND_RESTART_MESSAGE;
			welcomeMessageLevel = 'error';
		} else {
			void Promise.all([loadSavedProfiles(), connectionStore.refreshConnections()]);
		}

		const handleOpenConnectionManager = (event: Event) => {
			const detail = (
				event as CustomEvent<{
					startNew?: boolean;
					profileId?: string | null;
					driver?: ProviderId | null;
					showUrlImport?: boolean;
				}>
			).detail;
			connectionManagerStartNew = Boolean(detail?.startNew);
			connectionManagerProfileId = detail?.profileId ?? null;
			connectionManagerInitialDriver = detail?.driver ?? null;
			connectionManagerShowUrlImport = Boolean(detail?.showUrlImport);
			connectionManagerOpen = true;
		};
		const handleOpenImportData = () => {
			if (!activeConnectionId) {
				updateStatus('Connect a database before importing data', 'warn');
				return;
			}
			importDialogOpen = true;
		};
		const handleOpenDiagnostics = () => {
			diagnosticsOpen = true;
		};
		const handleOpenMCPGovernance = () => {
			mcpGovernanceOpen = true;
		};
		const handleOpenDatabaseTools = (event: Event) => {
			const detail = (
				event as CustomEvent<{ tool?: 'schema' | 'data' | 'backup' | 'security' | 'activity' }>
			).detail;
			databaseToolsInitialTool = detail?.tool || 'schema';
			databaseToolsOpen = true;
		};

		// Keyboard shortcuts
		function handleKeydown(e: KeyboardEvent) {
			const paletteShortcut = shortcutStore.get('commandPalette');
			const isDefaultPaletteKey =
				paletteShortcut === 'Mod+K' &&
				(e.ctrlKey || e.metaKey) &&
				!e.altKey &&
				!e.shiftKey &&
				e.code === 'KeyK';
			if (matchesShortcut(e, paletteShortcut) || isDefaultPaletteKey) {
				e.preventDefault();
				e.stopPropagation();
				if (e.repeat) return;
				commandPaletteOpen = !commandPaletteOpen;
				return;
			}
			if (commandPaletteOpen) return;
			if (e.repeat) return;
			for (const command of commandDefinitions) {
				if (!matchesShortcut(e, shortcutStore.get(command.id))) continue;
				e.preventDefault();
				executeWorkspaceCommand(command.id);
				return;
			}

			const isMac = navigator.platform.toUpperCase().indexOf('MAC') >= 0;
			const modifier = isMac ? e.metaKey : e.ctrlKey;

			if (modifier && e.key === 's') {
				e.preventDefault();
				if (canApplyChanges) {
					void requestApplyChanges();
				}
			}

			if (modifier && e.key === 'w') {
				e.preventDefault();
				if (activeTabId) {
					requestCloseTab(activeTabId);
				}
			}

			if (e.key === 'Escape') {
				if (reviewOpen && !applyingChanges) {
					closeReview();
				} else if (discardTarget) {
					discardTarget = null;
				}
			}
		}

		document.addEventListener('keydown', handleKeydown, { capture: true });
		window.addEventListener('open-connection-manager', handleOpenConnectionManager);
		window.addEventListener('open-import-data', handleOpenImportData);
		window.addEventListener('open-diagnostics', handleOpenDiagnostics);
		window.addEventListener('open-mcp-governance', handleOpenMCPGovernance);
		window.addEventListener('open-database-tools', handleOpenDatabaseTools);

		return () => {
			stopConnectionElapsedTimer?.();
			if (connectionAttemptID) {
				void cancelConnectionAttempt(connectionAttemptID).catch(() => {});
			}
			document.removeEventListener('keydown', handleKeydown, { capture: true });
			window.removeEventListener('open-connection-manager', handleOpenConnectionManager);
			window.removeEventListener('open-import-data', handleOpenImportData);
			window.removeEventListener('open-diagnostics', handleOpenDiagnostics);
			window.removeEventListener('open-mcp-governance', handleOpenMCPGovernance);
			window.removeEventListener('open-database-tools', handleOpenDatabaseTools);
		};
	});

	function cycleTab(direction: 1 | -1): void {
		if (tabs.length < 2) return;
		const currentIndex = tabs.findIndex((tab) => tab.id === activeTabId);
		const nextIndex = (Math.max(currentIndex, 0) + direction + tabs.length) % tabs.length;
		tabsStore.setActive(tabs[nextIndex].id);
	}

	function dispatchQueryCommand(command: CommandID): void {
		if (activeTab?.kind !== 'query') {
			updateStatus('Open a query tab to use this command', 'warn');
			return;
		}
		window.dispatchEvent(
			new CustomEvent(APPLICATION_EVENTS.queryCommand, {
				detail: { tabId: activeTab.id, command }
			})
		);
	}

	function executeWorkspaceCommand(command: CommandID): void {
		switch (command) {
			case 'commandPalette':
				commandPaletteOpen = true;
				break;
			case 'newQuery':
				if (activeConnectionId) {
					tabsStore.newQueryTab(activeConnectionId);
				} else {
					openNewConnectionModal();
				}
				break;
			case 'runQuery':
			case 'formatQuery':
			case 'explainQuery':
			case 'saveQuery':
				dispatchQueryCommand(command);
				break;
			case 'importData':
				if (activeConnectionId) importDialogOpen = true;
				break;
			case 'databaseTools':
				if (activeConnectionId) databaseToolsOpen = true;
				break;
			case 'schemaDiagram':
				if (activeConnectionId) {
					const targetSchema = activeTab?.schema || getSchemas(activeConnectionId)[0] || 'public';
					tabsStore.newSchemaDiagramTab(activeConnectionId, targetSchema);
				}
				break;
			case 'checkUpdates':
				window.dispatchEvent(new CustomEvent('check-for-updates'));
				break;
			case 'nextTab':
				cycleTab(1);
				break;
			case 'previousTab':
				cycleTab(-1);
				break;
			case 'toggleConsole':
				toggleConsole();
				break;
			case 'toggleSidebar':
				sidebarVisible = !sidebarVisible;
				break;
			case 'manageConnections':
				connectionManagerStartNew = false;
				connectionManagerProfileId = null;
				connectionManagerInitialDriver = null;
				connectionManagerShowUrlImport = false;
				connectionManagerOpen = true;
				break;
		}
	}

	function handleTableClick(schema: string, table: string) {
		const connectionId = activeConnectionId;
		if (!connectionId) {
			updateStatus('No active connection', 'error');
			return;
		}

		const existingTab = tabsStore.findTableTab(connectionId, schema, table);
		if (existingTab) {
			tabsStore.setActive(existingTab.id);
		} else {
			tabsStore.newTableTab(connectionId, schema, table);
		}
		updateStatus('', 'info');
	}

	async function handleImportedData(schema: string, table: string): Promise<void> {
		const connectionId = activeConnectionId;
		if (!connectionId) return;
		window.dispatchEvent(
			new CustomEvent('database-objects-changed', {
				detail: { connectionId, schema }
			})
		);
		const tabId = tabsStore.newTableTab(connectionId, schema, table);
		tabsStore.updateTab(tabId, {
			activeSubTab: 'data',
			revision: Date.now()
		});
		updateStatus(`Imported data into ${schema}.${table}`, 'success');
		addConsoleLog(`Import committed: ${schema}.${table}`, 'success');
	}

	async function requestApplyChanges() {
		const targetTab = tabsStore.activeTab;
		if (!targetTab) {
			updateStatus('No active tab', 'error');
			return;
		}

		if (targetTab.kind === 'createTable') {
			const submit = getCreateTableSubmit(targetTab.id);
			if (submit) {
				await submit();
			} else {
				updateStatus('Create table form not ready', 'error');
			}
			return;
		}

		if (targetTab.kind !== 'table') {
			updateStatus('No active table selected', 'error');
			return;
		}

		const stagedChanges = getStagedChanges(targetTab.id);
		const stagedCount =
			stagedChanges.data.added.length +
			stagedChanges.data.updated.length +
			stagedChanges.data.deleted.length;
		if (stagedCount === 0) {
			updateStatus('There are no staged row changes to review', 'info');
			return;
		}

		reviewTab = { ...targetTab };
		reviewPrimaryKeys = [];
		reviewError = '';
		reviewErrorHint = '';
		reviewLoading = true;
		reviewOpen = true;
		const requestVersion = ++reviewRequestVersion;

		try {
			const table = new database.Table({
				Schema: targetTab.schema,
				Name: targetTab.table
			});
			const response = await GetCollectionStructures(targetTab.connectionId, table);
			if (
				requestVersion !== reviewRequestVersion ||
				!reviewOpen ||
				reviewTab?.id !== targetTab.id
			) {
				return;
			}
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not prepare the change review');
			}
			reviewPrimaryKeys = (response.data || [])
				.filter((column) => column.is_primary)
				.map((column) => column.name);

			if (
				reviewPrimaryKeys.length === 0 &&
				(stagedChanges.data.updated.length > 0 || stagedChanges.data.deleted.length > 0)
			) {
				reviewError =
					'Existing rows cannot be changed safely because this table has no primary key.';
				reviewErrorHint =
					'Discard the staged updates/deletes or add a primary key. New rows can still be inserted separately.';
			}
		} catch (error: any) {
			reviewError = error?.message ?? 'Could not prepare the change review';
			reviewErrorHint = error?.hint ?? '';
		} finally {
			if (requestVersion === reviewRequestVersion) {
				reviewLoading = false;
			}
		}
	}

	function closeReview(force = false) {
		if (applyingChanges && !force) return;
		reviewRequestVersion += 1;
		reviewOpen = false;
		reviewTab = null;
		reviewPrimaryKeys = [];
		reviewLoading = false;
		reviewError = '';
		reviewErrorHint = '';
	}

	async function confirmApplyChanges() {
		const targetTab = reviewTab;
		const stagedChanges = reviewChanges;
		if (
			!targetTab ||
			targetTab.kind !== 'table' ||
			!stagedChanges ||
			reviewLoading ||
			reviewError ||
			applyingChanges
		) {
			return;
		}

		applyingChanges = true;
		reviewError = '';
		reviewErrorHint = '';
		updateStatus(`Applying ${reviewChangeCount} reviewed row changes atomically…`, 'info');

		const changes = new database.TableChangeSet({
			table: new database.Table({
				Schema: targetTab.schema,
				Name: targetTab.table
			}),
			added: stagedChanges.data.added.map(stripInternalRowFields),
			updated: stagedChanges.data.updated.map(
				(row) =>
					new database.RowUpdate({
						original: stripInternalRowFields(getOriginalRow(row)),
						values: stripInternalRowFields(row),
						changedColumns: getChangedColumns(row)
					})
			),
			deleted: stagedChanges.data.deleted.map(stripInternalRowFields)
		});

		try {
			const response = await ApplyTableChanges(targetTab.connectionId, changes);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Failed to apply reviewed changes');
			}

			const result = response.data;
			const summary = `${result?.inserted ?? 0} inserted · ${result?.updated ?? 0} updated · ${result?.deleted ?? 0} deleted`;
			discardStagedChanges(targetTab.id);
			tabsStore.updateTab(targetTab.id, { revision: Date.now() });
			updateStatus(`Changes committed: ${summary}`, 'success');
			addConsoleLog(`Committed ${targetTab.schema}.${targetTab.table}: ${summary}`, 'success');
			applyingChanges = false;
			closeReview(true);
		} catch (error: any) {
			reviewError = error?.message ?? 'Failed to apply reviewed changes';
			reviewErrorHint =
				error?.hint ?? 'Nothing was committed. Review the staged rows and try again.';
			updateStatus(reviewError, 'error');
			addConsoleLog(reviewError, 'error');
		} finally {
			applyingChanges = false;
		}
	}

	function requestDiscardChanges(tabId: string, closeAfter = false) {
		const target = tabsStore.allTabs.find((tab) => tab.id === tabId);
		if (!target) return;
		if (!hasChanges(tabId)) {
			if (closeAfter) tabsStore.closeTab(tabId);
			return;
		}
		discardTarget = target;
		discardClosesTab = closeAfter;
	}

	function confirmDiscardChanges() {
		const target = discardTarget;
		if (!target) return;
		discardStagedChanges(target.id);
		updateStatus(`Discarded ${discardChangeCount} staged changes from ${target.title}`, 'info');
		discardTarget = null;
		if (discardClosesTab) {
			tabsStore.closeTab(target.id);
		}
		discardClosesTab = false;
	}

	function discardChanges() {
		if (activeTabId) requestDiscardChanges(activeTabId);
	}

	function requestCloseTab(tabId: string) {
		requestDiscardChanges(tabId, true);
	}
</script>

<svelte:head>
	<title>
		{connectionStore.activeConnection
			? `${connectionStore.activeConnection.name || connectionStore.activeConnection.database} · ${APPLICATION.name}`
			: APPLICATION.name}
	</title>
</svelte:head>

<div class="rt-shell flex h-screen flex-col">
	<!-- Header -->
	<AppHeader onOpenCommandPalette={() => (commandPaletteOpen = true)} />
	<ConnectionManagerModal
		open={connectionManagerOpen}
		startNew={connectionManagerStartNew}
		initialProfileId={connectionManagerProfileId}
		initialDriver={connectionManagerInitialDriver}
		initialShowUrlImport={connectionManagerShowUrlImport}
		onClose={() => {
			connectionManagerOpen = false;
			connectionManagerStartNew = false;
			connectionManagerProfileId = null;
			connectionManagerInitialDriver = null;
			connectionManagerShowUrlImport = false;
			void loadSavedProfiles();
		}}
		onConnected={async () => {
			await Promise.all([connectionStore.refreshConnections(), loadSavedProfiles()]);
			sidebarPanel = 'data';
			sidebarVisible = true;
		}}
	/>
	<CommandPalette
		open={commandPaletteOpen}
		hasConnection={Boolean(activeConnectionId)}
		activeTabKind={activeTab?.kind}
		tables={paletteTables}
		onClose={() => (commandPaletteOpen = false)}
		onExecute={executeWorkspaceCommand}
		onSelectTable={handleTableClick}
	/>
	{#if diagnosticsOpen}
		{#await loadDiagnosticsDialog() then { default: DiagnosticsDialog }}
			<DiagnosticsDialog open={diagnosticsOpen} onClose={() => (diagnosticsOpen = false)} />
		{/await}
	{/if}
	{#if mcpGovernanceOpen}
		{#await loadMCPDialog() then { default: MCPGovernanceDialog }}
			<MCPGovernanceDialog
				open={mcpGovernanceOpen}
				onClose={() => {
					mcpGovernanceOpen = false;
					void mcpStatusStore.refresh();
				}}
			/>
		{/await}
	{/if}
	{#if databaseToolsOpen}
		{#await loadDatabaseTools() then { default: DatabaseToolsDialog }}
			<DatabaseToolsDialog
				open={databaseToolsOpen}
				initialTool={databaseToolsInitialTool}
				onClose={() => (databaseToolsOpen = false)}
			/>
		{/await}
	{/if}
	{#if activeConnectionId && importDialogOpen}
		{#await loadImportDialog() then { default: ImportDataDialog }}
			<ImportDataDialog
				open={importDialogOpen}
				connectionId={activeConnectionId}
				initialSchema={activeTab?.schema}
				onClose={() => (importDialogOpen = false)}
				onImported={handleImportedData}
			/>
		{/await}
	{/if}

	<!-- Main Content -->
	<div class="flex min-h-0 flex-1 overflow-hidden">
		<!-- Left 44px Activity Rail -->
		<ActivityRail
			activePanel={sidebarPanel}
			{sidebarVisible}
			onSelectPanel={(panel) => {
				if (sidebarVisible && sidebarPanel === panel) {
					sidebarVisible = false;
				} else {
					sidebarPanel = panel;
					sidebarVisible = true;
				}
			}}
			onOpenMCP={() => (mcpGovernanceOpen = true)}
			onOpenDiagnostics={() => (diagnosticsOpen = true)}
		/>

		<!-- Sidebar -->
		{#if sidebarVisible}
			{#if sidebarPanel === 'connections' || !activeConnectionId}
				<ConnectionsSidebar
					profiles={savedProfiles}
					loading={loadingProfiles}
					connectingId={connectingProfileId}
					{connectionElapsedSeconds}
					{cancellingConnection}
					onRefresh={() => void loadSavedProfiles()}
					onNewConnection={() => openNewConnectionModal()}
					onEditProfile={openEditConnectionModal}
					onConnectProfile={(profile) => void connectSavedProfile(profile)}
					onCancelConnect={() => void cancelProfileConnection()}
					onSwitchActiveConnection={(id) => void handleSwitchActiveConnection(id)}
				/>
			{:else}
				{#key activeConnectionId}
					<AppSidebar
						connectionId={activeConnectionId}
						activePanel={sidebarPanel}
						onTableClick={handleTableClick}
					/>
				{/key}
			{/if}
		{/if}

		<!-- Workspace -->
		<main
			id="main-content"
			tabindex="-1"
			class="rt-workspace flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-[var(--surface-raised)]"
		>
			{#if !activeConnectionId}
				<WelcomeCanvas
					profiles={savedProfiles}
					loading={loadingProfiles}
					connectingId={connectingProfileId}
					{connectionElapsedSeconds}
					{cancellingConnection}
					statusMessage={welcomeMessage}
					statusLevel={welcomeMessageLevel}
					onDismissMessage={() => (welcomeMessage = '')}
					onNewConnection={(driver, showUrlImport) =>
						openNewConnectionModal(driver ?? null, Boolean(showUrlImport))}
					onEditProfile={openEditConnectionModal}
					onConnectProfile={(profile) => void connectSavedProfile(profile)}
					onCancelConnect={() => void cancelProfileConnection()}
					onOpenMCP={() => (mcpGovernanceOpen = true)}
				/>
			{:else}
				<h1 class="sr-only">
					{connectionStore.activeConnection?.name ||
						connectionStore.activeConnection?.database ||
						APPLICATION.name}
				</h1>
				{#if allTabs.length > 0}
					<div class="flex min-h-0 flex-1 flex-col overflow-hidden">
						{#if tabs.length > 0}
							<div
								class="flex h-[39px] shrink-0 items-end justify-between bg-[var(--surface-sunken)] pr-2.5 pl-1"
							>
								<div
									bind:this={tabStripElement}
									class="rt-tab-strip min-w-0 flex-1 overflow-x-auto px-3"
								>
									<div
										role="tablist"
										aria-orientation="horizontal"
										class="inline-flex h-[33px] items-end gap-0.5 bg-transparent"
									>
										{#each tabs as tab (tab.id)}
											{@const isTabActive = tab.id === activeTabId}
											<div
												class="rt-doc-tab group"
												data-value={tab.id}
												data-state={isTabActive ? 'active' : 'inactive'}
											>
												<button
													type="button"
													role="tab"
													aria-selected={isTabActive}
													tabindex={isTabActive ? 0 : -1}
													data-value={tab.id}
													data-state={isTabActive ? 'active' : 'inactive'}
													class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 bg-transparent text-left outline-none"
													onclick={() => tabsStore.setActive(tab.id)}
													onkeydown={(e) => {
														if (e.key === 'ArrowRight') {
															e.preventDefault();
															cycleTab(1);
														} else if (e.key === 'ArrowLeft') {
															e.preventDefault();
															cycleTab(-1);
														}
													}}
												>
													{#if tab.kind === 'table' || tab.kind === 'createTable'}
														<Table2
															class="h-3.5 w-3.5 shrink-0 {isTabActive ? 'text-primary' : ''}"
														/>
													{:else if tab.kind === 'schemaDiagram'}
														<Workflow
															class="h-3.5 w-3.5 shrink-0 {isTabActive ? 'text-primary' : ''}"
														/>
													{:else if tab.kind === 'databaseObject'}
														<Boxes
															class="h-3.5 w-3.5 shrink-0 {isTabActive ? 'text-primary' : ''}"
														/>
													{:else if tab.kind === 'serverMonitor'}
														<Activity
															class="h-3.5 w-3.5 shrink-0 {isTabActive ? 'text-primary' : ''}"
														/>
													{:else}
														<Code
															class="h-3.5 w-3.5 shrink-0 {isTabActive ? 'text-primary' : ''}"
														/>
													{/if}
													<span class="min-w-0 flex-1 truncate text-left">
														{tab.kind === 'query' &&
														tab.title === 'SQL Query' &&
														activeEngineProfile.isNoSQL
															? activeEngineProfile.consoleLabel
															: tab.title}
													</span>
												</button>
												<button
													type="button"
													class="text-muted-foreground hover:bg-muted hover:text-foreground ml-auto shrink-0 cursor-pointer rounded p-0.5 transition-opacity focus-visible:opacity-100 {isTabActive
														? 'opacity-65'
														: 'opacity-0 group-hover:opacity-100'}"
													onclick={() => requestCloseTab(tab.id)}
													aria-label="Close {tab.title}"
													title="Close tab"
												>
													<X class="h-3 w-3" />
												</button>
											</div>
										{/each}
										{#if activeConnectionId}
											<button
												type="button"
												class="text-muted-foreground hover:text-foreground mb-1 ml-1 inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-md transition-colors hover:bg-[var(--surface-hover)]"
												onclick={() => tabsStore.newQueryTab(activeConnectionId)}
												title={`${activeEngineProfile.consoleActionLabel} (Ctrl+N)`}
												aria-label={activeEngineProfile.consoleActionLabel}
											>
												<Plus class="h-3.5 w-3.5" />
											</button>
										{/if}
									</div>
								</div>

								<div
									class="flex h-8 min-w-[196px] flex-shrink-0 items-center justify-end gap-1.5 self-center pl-2.5"
								>
									{#if activeTab?.kind === 'table' && activeStagedCount > 0}
										<span
											class="border-warning-border bg-warning-soft text-warning-foreground mr-1 inline-flex h-6 items-center rounded border px-2 text-[11px] font-semibold tabular-nums"
											title={`${activeStagedChanges?.data.added.length ?? 0} inserts · ${activeStagedChanges?.data.updated.length ?? 0} updates · ${activeStagedChanges?.data.deleted.length ?? 0} deletes`}
										>
											{activeStagedCount} pending
										</span>
									{/if}
									<button
										class="rt-primary-button inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-semibold disabled:pointer-events-none disabled:opacity-35 disabled:shadow-none"
										disabled={!canApplyChanges}
										onclick={() => void requestApplyChanges()}
									>
										<Save class="h-3.5 w-3.5" />
										{activeTab?.kind === 'table' ? 'Review' : 'Apply'}
									</button>
									<button
										class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium disabled:pointer-events-none disabled:opacity-35"
										disabled={!canApplyChanges}
										onclick={discardChanges}
									>
										<RotateCcw class="h-3.5 w-3.5" />
										Discard
									</button>
								</div>
							</div>
						{/if}

						<!-- Tab Content -->
						{#each allTabs as tab (tab.id)}
							{@const isTabVisible =
								tab.connectionId === activeConnectionId && tab.id === activeTabId}
							<div
								role="tabpanel"
								hidden={!isTabVisible}
								class="min-h-0 flex-1 flex-col overflow-hidden p-0"
								class:flex={isTabVisible}
								class:hidden={!isTabVisible}
							>
								{#if tab.kind === 'table'}
									<TableContent {tab} />
								{:else if tab.kind === 'query'}
									{#await loadQueryEditor() then { default: QueryEditorContent }}
										<QueryEditorContent {tab} active={isTabVisible} />
									{/await}
								{:else if tab.kind === 'createTable'}
									{#await loadCreateTable() then { default: CreateTableContent }}
										<CreateTableContent {tab} />
									{/await}
								{:else if tab.kind === 'schemaDiagram'}
									{#await loadSchemaDiagram() then { default: SchemaDiagramContent }}
										<SchemaDiagramContent
											connectionId={tab.connectionId}
											schema={tab.schema || 'public'}
										/>
									{/await}
								{:else if tab.kind === 'databaseObject'}
									{#await loadDatabaseObject() then { default: DatabaseObjectContent }}
										<DatabaseObjectContent {tab} />
									{/await}
								{:else if tab.kind === 'serverMonitor'}
									{#await loadServerMonitor() then { default: ServerMonitorContent }}
										<ServerMonitorContent
											{tab}
											active={isTabVisible}
											onOpenDatabaseTools={() => {
												databaseToolsInitialTool = 'activity';
												databaseToolsOpen = true;
											}}
										/>
									{/await}
								{:else}
									<div class="text-muted-foreground flex flex-1 items-center justify-center">
										Select a table or create a new query
									</div>
								{/if}
							</div>
						{/each}
						{#if tabs.length === 0}
							<div class="flex flex-1 items-center justify-center bg-[var(--background)] p-8">
								<div class="max-w-sm text-center">
									<BrandWordmark size="md" class="mx-auto mb-3 items-center" />
									<h2 class="text-[15px] font-bold tracking-[-0.01em]">No open tabs</h2>
									<p class="text-muted-foreground mt-1.5 text-[13px] leading-relaxed">
										Select {activeEngineProfile.isNoSQL
											? `a ${activeEngineProfile.collectionLabel.toLowerCase()}`
											: 'a table'} from the explorer or open a new {activeEngineProfile.consoleLabel.toLowerCase()}.
									</p>
									{#if activeConnectionId}
										<div class="mt-5 flex items-center justify-center gap-2">
											<button
												type="button"
												class="rt-primary-button inline-flex h-8 items-center gap-2 rounded-md px-3.5 text-[12px] font-semibold"
												onclick={() => tabsStore.newQueryTab(activeConnectionId)}
											>
												<Code class="h-3.5 w-3.5" />
												{activeEngineProfile.consoleActionLabel}
											</button>
											<kbd
												class="border-border bg-muted text-muted-foreground rounded border px-2 py-1 font-mono text-[11px]"
											>
												Ctrl+N
											</kbd>
										</div>
									{/if}
								</div>
							</div>
						{/if}
					</div>
				{:else}
					<div class="flex flex-1 items-center justify-center bg-[var(--background)] p-8">
						<div class="max-w-sm text-center">
							<BrandWordmark size="md" class="mx-auto mb-3 items-center" />
							<h2 class="text-[15px] font-bold tracking-[-0.01em]">Workspace ready</h2>
							<p class="text-muted-foreground mt-1.5 text-[13px] leading-relaxed">
								Open {activeEngineProfile.isNoSQL
									? `a ${activeEngineProfile.collectionLabel.toLowerCase()}`
									: 'a table'} from the explorer, or open the {activeEngineProfile.consoleLabel.toLowerCase()}.
							</p>
							<div class="mt-5 flex items-center justify-center gap-2">
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 items-center gap-2 rounded-md px-3.5 text-[12px] font-semibold"
									onclick={() => activeConnectionId && tabsStore.newQueryTab(activeConnectionId)}
								>
									<Code class="h-3.5 w-3.5" />
									{activeEngineProfile.consoleActionLabel}
								</button>
								<kbd
									class="border-border bg-muted text-muted-foreground rounded border px-2 py-1 font-mono text-[11px]"
								>
									Ctrl+N
								</kbd>
							</div>
						</div>
					</div>
				{/if}
			{/if}
		</main>
	</div>

	<!-- Console Panel -->
	<div
		class="flex shrink-0 flex-col border-t bg-[var(--surface-sunken)]"
		style={showConsole ? 'height: 224px' : ''}
	>
		<div class="flex h-9 shrink-0 items-center gap-2 px-3">
			<button
				type="button"
				class="hover:bg-muted/50 flex h-7 min-w-0 flex-1 items-center gap-2 rounded px-1.5 text-left"
				onclick={toggleConsole}
				aria-expanded={showConsole}
				aria-controls="activity-console-content"
			>
				<Terminal class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
				<span class="text-foreground text-[12px] font-semibold">Activity console</span>
				{#if !showConsole && latestConsoleLog}
					<span class="text-muted-foreground min-w-0 flex-1 truncate font-mono text-[11px]">
						{latestConsoleLog.message}
					</span>
				{/if}
				<span class="text-muted-foreground ml-auto text-[11px] tabular-nums">
					{consoleLogs.length}
					{consoleLogs.length === 1 ? 'event' : 'events'}
				</span>
				{#if showConsole}
					<ChevronDown class="text-muted-foreground h-3.5 w-3.5" />
				{:else}
					<ChevronUp class="text-muted-foreground h-3.5 w-3.5" />
				{/if}
			</button>

			{#if consoleErrorCount > 0}
				<span
					class="text-danger-foreground flex items-center gap-1 text-[11px] font-semibold tabular-nums"
				>
					<CircleX class="h-3.5 w-3.5" />
					{consoleErrorCount}
				</span>
			{/if}
			{#if consoleWarningCount > 0}
				<span
					class="text-warning-foreground flex items-center gap-1 text-[11px] font-semibold tabular-nums"
				>
					<CircleAlert class="h-3.5 w-3.5" />
					{consoleWarningCount}
				</span>
			{/if}
			{#if consoleLogs.length > 0}
				<button
					type="button"
					class="rt-toolbar-button h-7 gap-1.5 px-2 text-[11px] font-medium"
					onclick={clearConsoleLogs}
					title="Clear activity console"
				>
					<Trash2 class="h-3 w-3" />
					Clear
				</button>
			{/if}
		</div>

		{#if showConsole}
			<div
				id="activity-console-content"
				class="rt-code-surface min-h-0 flex-1 overflow-auto border-t"
				role="region"
				aria-label="Activity console events"
			>
				{#if consoleLogs.length === 0}
					<div
						class="text-muted-foreground flex h-full flex-col items-center justify-center text-center"
					>
						<Terminal class="h-5 w-5 opacity-45" />
						<p class="mt-2 text-[12px] font-semibold">No activity yet</p>
						<p class="mt-1 text-[11px]">
							Queries, data loads, and connection events will appear here.
						</p>
					</div>
				{:else}
					<div
						class="text-muted-foreground sticky top-0 z-10 grid grid-cols-[88px_84px_minmax(0,1fr)] border-b bg-[var(--surface-sunken)] px-3 py-1.5 text-[11px] font-semibold"
					>
						<span>Time</span>
						<span>Level</span>
						<span>Message</span>
					</div>
					{#each consoleLogs as log}
						<div
							class="grid min-h-7 grid-cols-[88px_84px_minmax(0,1fr)] items-start border-b px-3 py-1.5 font-mono text-[11px] last:border-b-0"
						>
							<span class="text-muted-foreground pt-0.5 tabular-nums">
								{log.timestamp.toLocaleTimeString([], {
									hour: '2-digit',
									minute: '2-digit',
									second: '2-digit'
								})}
							</span>
							<span
								class="flex items-center gap-1.5 font-sans text-[11px] font-semibold capitalize {log.level ===
								'error'
									? 'text-danger-foreground'
									: log.level === 'warn'
										? 'text-warning-foreground'
										: log.level === 'success'
											? 'text-success-foreground'
											: 'text-info-foreground'}"
							>
								{#if log.level === 'error'}
									<CircleX class="h-3 w-3" />
								{:else if log.level === 'warn'}
									<CircleAlert class="h-3 w-3" />
								{:else if log.level === 'success'}
									<CircleCheck class="h-3 w-3" />
								{:else}
									<Info class="h-3 w-3" />
								{/if}
								{log.level}
							</span>
							<span class="text-foreground leading-relaxed">{log.message}</span>
						</div>
					{/each}
				{/if}
			</div>
		{/if}
	</div>

	<!-- Status Bar -->
	<AppStatusBar />
</div>

{#if reviewOpen && reviewTab && reviewChanges}
	<div class="fixed inset-0 z-[100] flex items-center justify-center p-6">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={() => closeReview()}
			aria-label="Close change review"
		></button>
		<div
			use:focusTrap
			class="rt-popover relative flex max-h-[86vh] w-full max-w-2xl flex-col overflow-hidden rounded-lg"
			role="dialog"
			aria-modal="true"
			aria-labelledby="change-review-title"
		>
			<header class="flex shrink-0 items-start gap-3 border-b p-4">
				<ShieldCheck class="text-warning-foreground mt-0.5 h-5 w-5 shrink-0" />
				<div class="min-w-0 flex-1">
					<h2 id="change-review-title" class="text-[14px] font-bold">Review database changes</h2>
					<p class="text-muted-foreground mt-1 text-[12px]">
						Nothing is written until you confirm this reviewed change set.
					</p>
					<div class="mt-2 flex flex-wrap items-center gap-2">
						<span class="bg-muted rounded px-2 py-0.5 font-mono text-[11px] font-semibold"
							>{reviewTab.schema}.{reviewTab.table}</span
						>
						<span class="text-muted-foreground text-[11px]">
							{reviewPrimaryKeys.length > 0
								? `Primary key: ${reviewPrimaryKeys.join(', ')}`
								: 'No primary key detected'}
						</span>
					</div>
				</div>
				<button
					type="button"
					class="rt-toolbar-button h-8 w-8 cursor-pointer"
					onclick={() => closeReview()}
					disabled={applyingChanges}
					aria-label="Close change review"
				>
					<X class="h-4 w-4" />
				</button>
			</header>

			<div class="grid shrink-0 grid-cols-3 divide-x border-b bg-[var(--surface-sunken)]">
				<div class="flex h-13 items-center gap-2.5 px-4">
					<Plus class="text-success-foreground h-4 w-4 shrink-0" />
					<div>
						<div class="font-mono text-[14px] font-bold tabular-nums">
							{reviewChanges.data.added.length}
						</div>
						<div class="text-muted-foreground text-[11px]">Insert</div>
					</div>
				</div>
				<div class="flex h-13 items-center gap-2.5 px-4">
					<Pencil class="text-warning-foreground h-4 w-4 shrink-0" />
					<div>
						<div class="font-mono text-[14px] font-bold tabular-nums">
							{reviewChanges.data.updated.length}
						</div>
						<div class="text-muted-foreground text-[11px]">Update</div>
					</div>
				</div>
				<div class="flex h-13 items-center gap-2.5 px-4">
					<Trash2 class="text-danger-foreground h-4 w-4 shrink-0" />
					<div>
						<div class="font-mono text-[14px] font-bold tabular-nums">
							{reviewChanges.data.deleted.length}
						</div>
						<div class="text-muted-foreground text-[11px]">Delete</div>
					</div>
				</div>
			</div>

			<div class="min-h-0 flex-1 overflow-auto p-4">
				{#if reviewLoading}
					<div class="text-muted-foreground flex h-40 flex-col items-center justify-center">
						<Loader2 class="h-5 w-5 animate-spin" />
						<p class="mt-2 text-[12px] font-semibold">Validating row identity and metadata…</p>
					</div>
				{:else}
					{#if reviewError}
						<div
							class="border-danger-border bg-danger-soft text-danger-foreground mb-3 flex items-start gap-2.5 rounded-md border p-3"
						>
							<TriangleAlert class="mt-0.5 h-4 w-4 shrink-0" />
							<div class="min-w-0">
								<p class="text-[12px] font-semibold">{reviewError}</p>
								{#if reviewErrorHint}
									<p class="mt-1 text-[11px] leading-relaxed opacity-90">{reviewErrorHint}</p>
								{/if}
							</div>
						</div>
					{/if}

					<div class="space-y-4">
						{#if reviewChanges.data.added.length > 0}
							<section>
								<div class="mb-2 flex items-center gap-2">
									<Plus class="text-success-foreground h-3.5 w-3.5" />
									<h3 class="text-[12px] font-semibold">Rows to insert</h3>
								</div>
								<div class="space-y-1.5">
									{#each reviewChanges.data.added.slice(0, 5) as row, index}
										<div class="rounded-md border bg-[var(--surface-raised)] px-3 py-2">
											<div class="text-[12px] font-semibold">
												{describeRow(row, reviewPrimaryKeys, index)}
											</div>
											<div class="text-muted-foreground mt-1 flex flex-wrap gap-x-3 gap-y-1">
												{#each Object.entries(stripInternalRowFields(row)).slice(0, 5) as [column, value]}
													<span class="font-mono text-[11px]">
														<code>{column}</code> = {formatChangeValue(value)}
													</span>
												{/each}
											</div>
										</div>
									{/each}
									{#if reviewChanges.data.added.length > 5}
										<p class="text-muted-foreground px-1 text-[11px]">
											+{reviewChanges.data.added.length - 5} more inserts
										</p>
									{/if}
								</div>
							</section>
						{/if}

						{#if reviewChanges.data.updated.length > 0}
							<section>
								<div class="mb-2 flex items-center gap-2">
									<Pencil class="text-warning-foreground h-3.5 w-3.5" />
									<h3 class="text-[12px] font-semibold">Rows to update</h3>
								</div>
								<div class="space-y-1.5">
									{#each reviewChanges.data.updated.slice(0, 5) as row, index}
										<div class="rounded-md border bg-[var(--surface-raised)] px-3 py-2">
											<div class="text-[12px] font-semibold">
												{describeRow(row, reviewPrimaryKeys, index)}
											</div>
											<div class="mt-1.5 space-y-1">
												{#each getChangedColumns(row).slice(0, 5) as column}
													<div
														class="grid grid-cols-[minmax(88px,0.7fr)_minmax(0,1fr)_14px_minmax(0,1fr)] items-center gap-2 font-mono text-[11px]"
													>
														<code class="truncate font-semibold">{column}</code>
														<span class="text-muted-foreground truncate line-through"
															>{formatChangeValue(getOriginalRow(row)[column])}</span
														>
														<span class="text-muted-foreground">→</span>
														<span class="truncate font-medium"
															>{formatChangeValue(row[column])}</span
														>
													</div>
												{/each}
											</div>
										</div>
									{/each}
									{#if reviewChanges.data.updated.length > 5}
										<p class="text-muted-foreground px-1 text-[11px]">
											+{reviewChanges.data.updated.length - 5} more updates
										</p>
									{/if}
								</div>
							</section>
						{/if}

						{#if reviewChanges.data.deleted.length > 0}
							<section>
								<div class="mb-2 flex items-center gap-2">
									<Trash2 class="text-danger-foreground h-3.5 w-3.5" />
									<h3 class="text-[12px] font-semibold">Rows to delete permanently</h3>
								</div>
								<div class="space-y-1.5">
									{#each reviewChanges.data.deleted.slice(0, 5) as row, index}
										<div
											class="border-danger-border bg-danger-soft text-danger-foreground flex items-center justify-between gap-3 rounded-md border px-3 py-2"
										>
											<span class="truncate text-[12px] font-semibold">
												{describeRow(row, reviewPrimaryKeys, index)}
											</span>
											<span class="shrink-0 text-[11px] font-semibold">Permanent delete</span>
										</div>
									{/each}
									{#if reviewChanges.data.deleted.length > 5}
										<p class="text-muted-foreground px-1 text-[11px]">
											+{reviewChanges.data.deleted.length - 5} more deletes
										</p>
									{/if}
								</div>
							</section>
						{/if}
					</div>
				{/if}
			</div>

			<footer class="flex shrink-0 items-center justify-between gap-4 border-t p-4">
				<div class="flex min-w-0 items-start gap-2">
					<ShieldCheck class="text-success-foreground mt-0.5 h-4 w-4 shrink-0" />
					<p class="text-muted-foreground text-[11px] leading-relaxed">
						All {reviewChangeCount} changes run in one database transaction. If any row fails, the complete
						set is rolled back.
					</p>
				</div>
				<div class="flex shrink-0 gap-2">
					<button
						type="button"
						class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
						onclick={() => closeReview()}
						disabled={applyingChanges}
					>
						Keep editing
					</button>
					<button
						type="button"
						class="{reviewChanges.data.deleted.length > 0
							? 'bg-danger text-on-solid hover:bg-danger/90'
							: 'rt-primary-button'} inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold disabled:pointer-events-none disabled:opacity-50"
						onclick={confirmApplyChanges}
						disabled={reviewLoading ||
							Boolean(reviewError) ||
							applyingChanges ||
							reviewChangeCount === 0}
					>
						{#if applyingChanges}
							<Loader2 class="h-3.5 w-3.5 animate-spin" />
							Applying…
						{:else}
							<ShieldCheck class="h-3.5 w-3.5" />
							Apply {reviewChangeCount} changes
						{/if}
					</button>
				</div>
			</footer>
		</div>
	</div>
{/if}

{#if discardTarget && discardChangesSnapshot}
	<div class="fixed inset-0 z-[110] flex items-center justify-center p-6">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={() => (discardTarget = null)}
			aria-label="Keep staged changes"
		></button>
		<div
			use:focusTrap
			class="rt-popover relative w-full max-w-sm rounded-lg p-4"
			role="dialog"
			aria-modal="true"
			aria-labelledby="discard-changes-title"
		>
			<div class="flex items-start gap-3">
				<TriangleAlert class="text-warning-foreground mt-0.5 h-5 w-5 shrink-0" />
				<div class="min-w-0">
					<h2 id="discard-changes-title" class="text-[14px] font-bold">
						Discard {discardChangeCount} staged changes?
					</h2>
					<p class="text-muted-foreground mt-1 text-[12px] leading-relaxed">
						Your database has not been changed, but the local edits in
						<span class="text-foreground font-mono font-semibold">{discardTarget.title}</span>
						will be lost.
					</p>
				</div>
			</div>
			<div class="mt-3 grid grid-cols-3 gap-2">
				<div class="rounded-md border px-2.5 py-2 text-center">
					<div class="font-mono text-[13px] font-bold tabular-nums">
						{discardChangesSnapshot.data.added.length}
					</div>
					<div class="text-muted-foreground text-[11px]">Insert</div>
				</div>
				<div class="rounded-md border px-2.5 py-2 text-center">
					<div class="font-mono text-[13px] font-bold tabular-nums">
						{discardChangesSnapshot.data.updated.length}
					</div>
					<div class="text-muted-foreground text-[11px]">Update</div>
				</div>
				<div class="rounded-md border px-2.5 py-2 text-center">
					<div class="font-mono text-[13px] font-bold tabular-nums">
						{discardChangesSnapshot.data.deleted.length}
					</div>
					<div class="text-muted-foreground text-[11px]">Delete</div>
				</div>
			</div>
			<div class="mt-4 flex justify-end gap-2">
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
					onclick={() => (discardTarget = null)}
				>
					Keep changes
				</button>
				<button
					type="button"
					class="bg-danger text-on-solid hover:bg-danger/90 inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold transition-colors"
					onclick={confirmDiscardChanges}
				>
					<Trash2 class="h-3.5 w-3.5" />
					{discardClosesTab ? 'Discard and close' : 'Discard changes'}
				</button>
			</div>
		</div>
	</div>
{/if}
