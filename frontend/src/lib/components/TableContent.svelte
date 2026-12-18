<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import type { Tab } from '$lib/models/Tab';
	import type { SortingState } from '@tanstack/table-core';
	import DataGrid from '$lib/components/database/DataGrid.svelte';
	import ExportDialog from '$lib/components/database/ExportDialog.svelte';
	import ObjectChangeDialog from '$lib/components/database/ObjectChangeDialog.svelte';
	import RedisKeyInspector from '$lib/components/redis/RedisKeyInspector.svelte';
	import RedisNewKeyDialog from '$lib/components/redis/RedisNewKeyDialog.svelte';
	import FilterCombobox from '$lib/components/ui/FilterCombobox.svelte';
	import {
		buildExportOptions,
		formatExportBytes,
		getExportExtension,
		type ExportScope,
		type ExportSettings
	} from '$lib/export/options';
	import {
		cancelExportJob,
		createInitialExportProgress,
		startExportProgressPolling
	} from '$lib/export/progress';
	import { database } from '$lib/bindings/models';
	import { getEngineUIProfile } from '$lib/database/engineProfile';
	import { getColumnTypeLabel } from '$lib/table/cells';
	import { getForeignRelation } from '$lib/table/relations';
	import {
		buildDatabaseFilters,
		filterNeedsValue,
		FILTER_OPERATORS,
		type FilterCondition,
		type FilterOperator
	} from '$lib/table/filters';
	import { updateStatus } from '$lib/stores/status.svelte';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import {
		CountCollectionData,
		GetCollectionData,
		GetCollectionStructures,
		GetIndices,
		GetTableDDL,
		ExportQueryResults,
		ExportTableData
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { getCachedCapabilities } from '$lib/stores/capabilities.svelte';
	import {
		LayoutGrid,
		Table2,
		Plus,
		Filter,
		Code,
		Loader2,
		KeyRound,
		Link2,
		LocateFixed,
		X,
		Settings2,
		Trash2,
		ChevronLeft,
		ChevronRight,
		Copy,
		Check
	} from 'lucide-svelte';
	import type { StructuralChangeIntent } from '$lib/database/changeTemplates';

	interface Props {
		tab: Tab;
	}

	let { tab }: Props = $props();

	let columns = $state.raw<database.Structure[]>([]);
	let indices = $state.raw<database.Index[]>([]);
	let tableTotalData = $state<number>(0);
	let tableData = $state.raw<Record<string, any>[]>([]);
	let isLoadingData = $state(false);
	let exportDialogOpen = $state(false);
	let exporting = $state(false);
	let exportCancelling = $state(false);
	let exportProgress = $state<database.ExportProgress | null>(null);
	let exportJobID = $state('');
	let stopExportProgressPolling: (() => void) | null = null;
	let exportInitialScope = $state<ExportScope>('page');
	let selectedRows = $state.raw<Record<string, any>[]>([]);
	let selectedRowIndexes = $state.raw<number[]>([]);
	let inspectedRedisKey = $state<string | null>(null);
	let newRedisKeyOpen = $state(false);
	let dataLoadingTitle = $state('Preparing table data');
	let dataLoadingDescription = $state('Waiting for the database');
	let isLoadingStructure = $state(false);
	let filters = $state<FilterCondition[]>([]);
	let appliedFilters = $state<FilterCondition[]>([]);
	let sorting = $state<SortingState>([]);
	let capabilities = $state<database.Capabilities | null>(null);
	let changeIntent = $state<StructuralChangeIntent | null>(null);
	let changeReference = $state<database.ObjectReference | null>(null);
	let structureScrollElement: HTMLDivElement | null = null;
	let structureSection = $state<'columns' | 'indexes' | 'relations'>('columns');
	let indexSearch = $state('');
	let handledFocusRequest = 0;
	const focusedColumn = $derived(tab.focusColumn?.trim() || '');
	const engineProfile = $derived(
		getEngineUIProfile(
			capabilities?.engine ||
				connectionStore.connections.find((connection) => connection.id === tab.connectionId)?.driver
		)
	);
	const writeBlocked = $derived(
		Boolean(
			connectionStore.connections.find((connection) => connection.id === tab.connectionId)
				?.readOnly &&
				!connectionStore.connections.find((connection) => connection.id === tab.connectionId)
					?.writeUnlocked
		)
	);
	const primaryKeyCount = $derived(columns.filter((column) => column.is_primary).length);
	const relationColumns = $derived(
		columns
			.map((column) => ({ column, relation: getColumnRelation(column) }))
			.filter(
				(
					entry
				): entry is {
					column: database.Structure;
					relation: NonNullable<ReturnType<typeof getColumnRelation>>;
				} => entry.relation !== null
			)
	);
	const relationCount = $derived(relationColumns.length);
	const filteredIndices = $derived.by(() => {
		const q = indexSearch.trim().toLowerCase();
		if (!q) return indices;
		return indices.filter((idx) =>
			`${idx.name} ${(idx.columns || []).join(' ')} ${idx.algorithm || ''}`
				.toLowerCase()
				.includes(q)
		);
	});
	const nullableCount = $derived(columns.filter((column) => column.nullable).length);

	function jumpToColumnFromIndex(rawColumn: string) {
		const clean = rawColumn.replace(/\s+(ASC|DESC|\(PK\)|\(SK\)|\(.*\))$/i, '').trim();
		if (!clean) return;
		structureSection = 'columns';
		tabsStore.updateTab(tab.id, {
			activeSubTab: 'structure',
			focusColumn: clean,
			focusRequest: Date.now()
		});
	}

	// DDL state
	let tableDDL = $state<string>('');
	let isLoadingDDL = $state(false);
	let ddlCopied = $state(false);

	// Track last loaded state to prevent duplicate loads
	let lastLoadKey = '';
	let lastCountKey = '';
	let lastIndicesKey = '';
	let activeTableKey = '';
	let dataRequestVersion = 0;
	let countRequestVersion = 0;
	let dataRefreshRevision = $state(0);

	let tableLimit = $state(100);
	let currentPage = $state(0);
	const totalPages = $derived(Math.max(1, Math.ceil(tableTotalData / tableLimit)));
	const firstVisibleRow = $derived(tableTotalData === 0 ? 0 : currentPage * tableLimit + 1);
	const lastVisibleRow = $derived(
		tableTotalData === 0 ? 0 : Math.min(tableTotalData, currentPage * tableLimit + tableData.length)
	);

	async function copyDDL() {
		if (!tableDDL) return;
		try {
			await navigator.clipboard.writeText(tableDDL);
			ddlCopied = true;
			setTimeout(() => (ddlCopied = false), 1500);
		} catch (error) {
			console.error('Failed to copy DDL:', error);
		}
	}

	const activeSubTab = $derived<'data' | 'structure' | 'ddl'>(tab.activeSubTab || 'data');

	function setSubTab(next: 'data' | 'structure' | 'ddl') {
		tabsStore.updateTab(tab.id, { activeSubTab: next });
	}

	function handleTableViewShortcut(event: KeyboardEvent) {
		if (tabsStore.activeTabId !== tab.id) return;
		const target = event.target as HTMLElement | null;
		const inInput = Boolean(
			target &&
				(target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
		);
		if (event.key === 'F5' && !event.ctrlKey && !event.metaKey && !event.altKey) {
			if (activeSubTab === 'data') {
				event.preventDefault();
				refreshData();
			}
			return;
		}
		if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || inInput) return;
		if (event.key === '1') {
			event.preventDefault();
			tabsStore.updateTab(tab.id, { activeSubTab: 'data' });
		} else if (event.key === '2') {
			event.preventDefault();
			tabsStore.updateTab(tab.id, { activeSubTab: 'structure' });
		} else if (event.key === '3') {
			event.preventDefault();
			tabsStore.updateTab(tab.id, { activeSubTab: 'ddl' });
		}
	}

	$effect(() => {
		const focusRequest = tab.focusRequest || 0;
		const columnName = tab.focusColumn?.trim() || '';
		const structureReady =
			activeSubTab === 'structure' && !isLoadingStructure && columns.length > 0;
		if (!focusRequest || focusRequest === handledFocusRequest || !columnName || !structureReady) {
			return;
		}

		handledFocusRequest = focusRequest;
		structureSection = 'columns';
		void tick().then(() => {
			const rows = structureScrollElement?.querySelectorAll<HTMLElement>('[data-column-name]');
			const target = Array.from(rows || []).find(
				(row) => row.dataset.columnName?.toLowerCase() === columnName.toLowerCase()
			);
			if (!target) return;
			target.scrollIntoView({ behavior: 'smooth', block: 'center' });
			target.focus({ preventScroll: true });
		});
	});

	// Filter management functions
	function addFilter() {
		const firstCol = columns.length > 0 ? columns[0].name : '';
		filters = [
			...filters,
			{
				id: crypto.randomUUID(),
				column: firstCol,
				operator: 'eq',
				value: '',
				enabled: true
			}
		];
	}

	function removeFilter(id: string) {
		filters = filters.filter((f) => f.id !== id);
	}

	function updateFilter(id: string, field: keyof FilterCondition, value: string | FilterOperator) {
		filters = filters.map((filter) =>
			filter.id === id ? ({ ...filter, [field]: value } as FilterCondition) : filter
		);
	}

	function applyFilters() {
		appliedFilters = [...filters];
		currentPage = 0;
	}

	function clearFilters() {
		filters = [];
		appliedFilters = [];
		currentPage = 0;
	}

	function buildDatabaseSorts(currentSorting: SortingState): database.Sort[] {
		return currentSorting.map(
			(sort) =>
				new database.Sort({
					Column: sort.id,
					Direction: sort.desc ? 'desc' : 'asc',
					Nulls: 'last'
				})
		);
	}

	$effect(() => {
		if (tab.kind !== 'table' || !tab.schema || !tab.table) return;
		const structureRevision = tab.revision ?? 0;
		const subTab = activeSubTab;
		void structureRevision;

		const nextTableKey = `${tab.connectionId}:${tab.schema}.${tab.table}`;
		if (activeTableKey !== nextTableKey) {
			activeTableKey = nextTableKey;
			columns = [];
			indices = [];
			currentPage = 0;
			sorting = [];
			lastLoadKey = '';
			lastCountKey = '';
			lastIndicesKey = '';
		}

		// Load full structure + indexes eagerly only when viewing Structure (Data mode hydrates columns from GetCollectionData).
		if (subTab !== 'structure') return;
		const indicesKey = `${nextTableKey}:${structureRevision}`;
		if (indicesKey === lastIndicesKey && columns.length > 0) return;

		const loadStructure = async () => {
			isLoadingStructure = true;
			try {
				let reqTable = new database.Table();
				reqTable.Name = tab.table;
				reqTable.Schema = tab.schema;

				const [cols, idxs, capabilityResponse] = await Promise.all([
					GetCollectionStructures(tab.connectionId, reqTable),
					GetIndices(tab.connectionId, reqTable),
					capabilities
						? Promise.resolve({ errors: [], data: capabilities })
						: getCachedCapabilities(tab.connectionId)
				]);

				if (cols.errors?.length) throw new Error(cols.errors[0].detail);
				if (idxs.errors?.length) throw new Error(idxs.errors[0].detail);
				if (!capabilityResponse.errors?.length && capabilityResponse.data) {
					capabilities = capabilityResponse.data;
				}

				indices = idxs.data || [];
				const primaryColumns = new Set(
					indices
						.filter((index) => index.is_primary || /_pkey$/i.test(index.name))
						.flatMap((index) => index.columns || [])
				);
				columns = (cols.data || []).map((column) =>
					column.is_primary || !primaryColumns.has(column.name)
						? column
						: new database.Structure({
								...column,
								is_primary: true,
								is_primary_label: 'PRI'
							})
				);
				lastIndicesKey = indicesKey;
			} catch (e: any) {
				updateStatus(e?.message ?? 'Unknown Error', 'error');
			} finally {
				isLoadingStructure = false;
			}
		};

		loadStructure();
	});

	$effect(() => {
		const subTab = activeSubTab;
		const page = currentPage;
		const limit = tableLimit;
		const currentFilters = appliedFilters;
		const currentSorting = sorting;
		const revision = tab.revision ?? 0;
		const refreshRevision = dataRefreshRevision;

		if (subTab !== 'data' || !tab.schema || !tab.table) {
			dataRequestVersion += 1;
			isLoadingData = false;
			return;
		}

		const tableName = tab.table;
		const schemaName = tab.schema;
		const connectionId = tab.connectionId;

		// Create a key from current load parameters
		const filterKey = JSON.stringify(currentFilters.filter((f) => f.enabled));
		const sortKey = JSON.stringify(currentSorting);
		const loadKey = `${connectionId}:${schemaName}.${tableName}:${page}:${limit}:${filterKey}:${sortKey}:${revision}:${refreshRevision}`;

		// Skip if we already loaded this exact state
		if (loadKey === lastLoadKey) {
			return;
		}

		const doLoadData = async () => {
			const requestVersion = ++dataRequestVersion;
			lastLoadKey = loadKey; // Set before async to prevent re-entry
			isLoadingData = true;
			const startedAt = performance.now();
			const offset = page * limit;
			dataLoadingTitle = `Loading ${schemaName}.${tableName}`;
			dataLoadingDescription = `Fetching page ${page + 1} (${limit} rows)…`;
			updateStatus(`Loading ${schemaName}.${tableName}…`, 'info');
			try {
				let reqTable = new database.Table();
				reqTable.Name = tableName;
				reqTable.Schema = schemaName;
				reqTable.Limit = limit;
				reqTable.Offset = offset;
				reqTable.Filters = buildDatabaseFilters(currentFilters).map(
					(filter) => new database.Filter(filter)
				);
				reqTable.Sorts = buildDatabaseSorts(currentSorting);

				const countKey = `${connectionId}:${schemaName}.${tableName}:${filterKey}:${revision}:${refreshRevision}`;
				const needsCount = countKey !== lastCountKey;

				// Start count in background without blocking row rendering.
				let countPromise: Promise<void> | null = null;
				if (needsCount) {
					const myCountVersion = ++countRequestVersion;
					lastCountKey = countKey;
					countPromise = CountCollectionData(connectionId, reqTable)
						.then((totalRes) => {
							if (myCountVersion !== countRequestVersion) return;
							if (!totalRes.errors?.length) {
								tableTotalData = totalRes.data || 0;
							}
						})
						.catch(() => {
							if (myCountVersion === countRequestVersion) {
								lastCountKey = '';
							}
						});
				}

				const dataRes = await GetCollectionData(connectionId, reqTable);
				if (requestVersion !== dataRequestVersion) return;
				if (dataRes.errors?.length) throw new Error(dataRes.errors[0].detail);

				const fetchedRows = dataRes.data?.data || [];
				const fetchedStructures = dataRes.data?.structures || [];
				if (fetchedStructures.length > 0 && columns.length === 0) {
					columns = fetchedStructures;
				}
				tableData = fetchedRows;
				// If page 0 has fewer rows than limit, we already know exact row count immediately.
				if (page === 0 && fetchedRows.length < limit) {
					tableTotalData = fetchedRows.length;
				} else if (tableTotalData < offset + fetchedRows.length) {
					tableTotalData = offset + fetchedRows.length;
				}

				const duration = Math.round(performance.now() - startedAt);
				updateStatus(
					`Loaded ${tableData.length} ${tableData.length === 1 ? 'row' : 'rows'} from ${schemaName}.${tableName} in ${duration}ms`,
					'success'
				);
				void countPromise;
			} catch (e: any) {
				if (requestVersion !== dataRequestVersion) return;
				console.error('[TableContent] Error loading data:', e);
				updateStatus(e?.message ?? 'Failed fetching data', 'error');
				lastLoadKey = ''; // Reset on error to allow retry
			} finally {
				if (requestVersion === dataRequestVersion) {
					isLoadingData = false;
				}
			}
		};

		doLoadData();
	});

	function handlePageChange(page: number) {
		currentPage = page;
	}

	function handlePageSizeChange(nextLimit: number) {
		if (!Number.isFinite(nextLimit) || nextLimit <= 0 || nextLimit === tableLimit) return;
		tableLimit = nextLimit;
		currentPage = 0;
	}

	function handleSortingChange(nextSorting: SortingState) {
		sorting = nextSorting;
		currentPage = 0;
	}

	function refreshData() {
		if (isLoadingData) return;
		dataRefreshRevision += 1;
	}

	function openExportDialog(preferredScope?: 'selected') {
		exportInitialScope =
			preferredScope === 'selected' && selectedRows.length > 0 ? 'selected' : 'page';
		exportDialogOpen = true;
	}

	function handleExportSelection(rows: Record<string, any>[], indexes: number[]) {
		selectedRows = rows;
		selectedRowIndexes = indexes;
		if (engineProfile.kind === 'redis' && rows.length > 0) {
			const candidate = rows[0]?.key;
			if (typeof candidate === 'string' && candidate.trim()) {
				inspectedRedisKey = candidate;
			}
		}
	}

	function beginExportProgress(jobID: string, expectedRows: number) {
		stopExportProgressPolling?.();
		exportJobID = jobID;
		exportProgress = createInitialExportProgress(jobID, expectedRows);
		stopExportProgressPolling = startExportProgressPolling(jobID, (progress) => {
			exportProgress = progress;
		});
	}

	function finishExportProgress() {
		stopExportProgressPolling?.();
		stopExportProgressPolling = null;
		exportJobID = '';
		exportProgress = null;
		exportCancelling = false;
	}

	async function cancelRunningExport() {
		if (!exportJobID || !exporting || exportCancelling) return;

		exportCancelling = true;
		if (exportProgress) {
			exportProgress = new database.ExportProgress({
				...exportProgress,
				status: 'cancelling',
				cancellable: false
			});
		}

		try {
			await cancelExportJob(exportJobID);
			updateStatus('Stopping export safely…', 'info');
		} catch (error: any) {
			exportCancelling = false;
			updateStatus(error?.message ?? 'Failed to cancel export', 'error');
		}
	}

	async function handleExport(settings: ExportSettings) {
		if (!tab.schema || !tab.table || exporting) return;

		const expectedRows =
			settings.scope === 'selected'
				? selectedRowIndexes.length
				: settings.scope === 'all'
					? tableTotalData
					: tableData.length;
		if (expectedRows === 0) {
			updateStatus('There are no rows to export', 'warn');
			return;
		}

		const persistedSelectedIndexes =
			settings.scope === 'selected'
				? selectedRows.map((row) => tableData.indexOf(row)).filter((index) => index >= 0)
				: [];
		if (
			settings.scope === 'selected' &&
			settings.format === 'sql' &&
			persistedSelectedIndexes.length !== selectedRows.length
		) {
			updateStatus(
				'Apply or discard newly added rows before exporting the selection as SQL',
				'warn'
			);
			return;
		}

		exporting = true;
		exportCancelling = false;
		const extension = getExportExtension(settings.format);
		const jobID = crypto.randomUUID();
		beginExportProgress(jobID, expectedRows);
		const table = new database.Table({
			Schema: tab.schema,
			Name: tab.table,
			Limit: tableLimit,
			Offset: currentPage * tableLimit,
			Filters: buildDatabaseFilters(appliedFilters).map((filter) => new database.Filter(filter)),
			Sorts: buildDatabaseSorts(sorting)
		});

		try {
			updateStatus(
				settings.scope === 'selected'
					? `Exporting ${selectedRows.length.toLocaleString()} selected rows as ${settings.format.toUpperCase()}…`
					: settings.scope === 'all'
						? `Exporting ${tableTotalData.toLocaleString()} filtered rows as ${settings.format.toUpperCase()}…`
						: `Exporting page ${currentPage + 1} as ${settings.format.toUpperCase()}…`,
				'info'
			);
			const options = new database.ExportOptions(buildExportOptions(settings));
			const response =
				settings.scope === 'selected' && settings.format !== 'sql'
					? await ExportQueryResults(
							new database.RowsExportRequest({
								columns: columns.map((column) => column.name),
								rows: selectedRows,
								jobId: jobID,
								expectedRows,
								suggestedName: `${tab.schema}-${tab.table}-selected.${extension}`,
								options
							})
						)
					: await ExportTableData(
							tab.connectionId,
							new database.TableExportRequest({
								table,
								scope:
									settings.scope === 'selected'
										? 'selected'
										: settings.scope === 'all'
											? 'all'
											: 'page',
								selectedRowIndexes: persistedSelectedIndexes,
								jobId: jobID,
								expectedRows,
								suggestedName: `${tab.schema}-${tab.table}.${extension}`,
								options
							})
						);
			if (response.errors?.length) throw new Error(response.errors[0].detail);

			if (response.data?.cancelled) {
				updateStatus('Export cancelled', 'info');
			} else if (response.data) {
				updateStatus(
					`Exported ${response.data.rows.toLocaleString()} rows (${formatExportBytes(response.data.bytes)}) to ${response.data.path}`,
					'success'
				);
			}
			exportDialogOpen = false;
		} catch (error: any) {
			updateStatus(error?.message ?? 'Failed to export table data', 'error');
		} finally {
			exporting = false;
			finishExportProgress();
		}
	}

	onDestroy(() => {
		stopExportProgressPolling?.();
	});

	function getColumnRelation(column: database.Structure) {
		return getForeignRelation(column, tab.schema || '');
	}

	function isFocusedColumn(columnName: string): boolean {
		return Boolean(focusedColumn) && columnName.toLowerCase() === focusedColumn.toLowerCase();
	}

	function clearFocusedColumn(): void {
		tabsStore.updateTab(tab.id, {
			focusColumn: undefined,
			focusRequest: undefined
		});
	}

	function openForeignReference(column: database.Structure) {
		const relation = getColumnRelation(column);
		if (!relation) return;

		const existing = tabsStore.findTableTab(tab.connectionId, relation.schema, relation.table);
		let targetTabID: string;
		if (existing) {
			tabsStore.setActive(existing.id);
			targetTabID = existing.id;
		} else {
			targetTabID = tabsStore.newTableTab(tab.connectionId, relation.schema, relation.table);
		}
		tabsStore.updateTab(targetTabID, {
			activeSubTab: 'structure',
			focusColumn: relation.column || undefined,
			focusRequest: Date.now()
		});
		updateStatus(
			`Opened ${relation.schema}.${relation.table}${relation.column ? ` · ${relation.column}` : ''}`,
			'info'
		);
	}

	function openTableChange(
		intent: StructuralChangeIntent,
		reference: database.ObjectReference | null = null
	) {
		if (writeBlocked) {
			updateStatus(
				'This connection is read-only. Temporarily unlock writes from the connection menu first.',
				'info'
			);
			return;
		}
		changeReference = reference;
		changeIntent = intent;
	}

	function openDropIndex(index: database.Index) {
		openTableChange(
			'drop',
			new database.ObjectReference({
				kind: 'index',
				schema: tab.schema || '',
				name: index.name,
				parentSchema: tab.schema || '',
				parentName: tab.table || ''
			})
		);
	}

	function handleStructureChangeApplied() {
		changeIntent = null;
		changeReference = null;
		tabsStore.updateTab(tab.id, { revision: Date.now() });
		window.dispatchEvent(
			new CustomEvent('database-objects-changed', {
				detail: { connectionId: tab.connectionId, schema: tab.schema }
			})
		);
	}

	// Load DDL when DDL tab is selected
	$effect(() => {
		const subTab = activeSubTab;

		if (subTab !== 'ddl' || !tab.schema || !tab.table) {
			return;
		}

		const tableName = tab.table;
		const schemaName = tab.schema;

		const loadDDL = async () => {
			isLoadingDDL = true;
			try {
				let reqTable = new database.Table();
				reqTable.Name = tableName;
				reqTable.Schema = schemaName;

				const res = await GetTableDDL(tab.connectionId, reqTable);
				if (res.errors?.length) throw new Error(res.errors[0].detail);
				tableDDL = res.data || '';
			} catch (e: any) {
				console.error('[TableContent] Error loading DDL:', e);
				tableDDL = `-- Error: ${e?.message ?? 'Failed to generate DDL'}`;
			} finally {
				isLoadingDDL = false;
			}
		};

		loadDDL();
	});
</script>

<svelte:window onkeydown={handleTableViewShortcut} />

<div class="flex h-full min-h-0 w-full flex-1 flex-col overflow-hidden">
	<div class="flex h-full min-h-0 flex-1 flex-col overflow-hidden">
		<!-- Structure Tab -->
		<div
			role="tabpanel"
			hidden={activeSubTab !== 'structure'}
			class="min-h-0 flex-1 flex-col overflow-hidden bg-[var(--background)] {activeSubTab ===
			'structure'
				? 'flex'
				: 'hidden'}"
		>
			<div
				class="flex h-11 shrink-0 items-center justify-between gap-3 overflow-x-auto border-b bg-[var(--surface-raised)] px-3.5"
			>
				<div class="flex shrink-0 items-center gap-2.5">
					<LayoutGrid class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
					<span class="text-foreground text-[12px] font-semibold">Table structure</span>
					<span
						class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums"
					>
						{columns.length} columns
					</span>
				</div>
				{#if capabilities?.manageIndexes || capabilities?.alterTableStructure}
					<div class="flex shrink-0 items-center gap-1">
						{#if capabilities?.manageIndexes}
							<button
								type="button"
								class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
								onclick={() => openTableChange('create-index')}
								title="Opens an exact SQL preview before applying."
							>
								<Plus class="h-3.5 w-3.5" />
								New index
							</button>
						{/if}
						{#if capabilities?.alterTableStructure}
							<button
								type="button"
								class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
								onclick={() => openTableChange('add-column')}
								title="Opens an exact SQL preview before applying."
							>
								<Plus class="h-3.5 w-3.5" />
								Add column
							</button>
							<button
								type="button"
								class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
								onclick={() => openTableChange('alter-column')}
								disabled={columns.length === 0}
								title="Opens an exact SQL preview before applying."
							>
								<Settings2 class="h-3.5 w-3.5" />
								Alter column
							</button>
							<button
								type="button"
								class="rt-toolbar-button text-danger-foreground hover:bg-danger-soft h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
								onclick={() => openTableChange('drop-column')}
								disabled={columns.length <= 1}
								title="Opens an exact SQL preview before applying."
							>
								<Trash2 class="h-3.5 w-3.5" />
								Drop column
							</button>
							<button
								type="button"
								class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
								onclick={() => openTableChange('add-constraint')}
								title="Opens an exact SQL preview before applying."
							>
								<KeyRound class="h-3.5 w-3.5" />
								Add constraint
							</button>
						{/if}
					</div>
				{/if}
			</div>
			<div
				bind:this={structureScrollElement}
				data-structure-scroll
				class="min-h-0 flex-1 overflow-y-auto overscroll-contain p-4"
			>
				{#if isLoadingStructure}
					<div class="flex h-full items-center justify-center py-20">
						<Loader2 class="text-muted-foreground h-6 w-6 animate-spin" />
					</div>
				{:else}
					<div class="space-y-4 pb-4">
						<section
							class="grid shrink-0 grid-cols-2 divide-x divide-y overflow-hidden rounded-md border bg-[var(--surface-raised)] sm:divide-y-0 {engineProfile.kind ===
							'sql'
								? 'sm:grid-cols-4'
								: 'sm:grid-cols-3'}"
						>
							<button
								type="button"
								class="flex min-h-13 cursor-pointer items-center gap-3 px-3.5 py-2 text-left transition-colors {structureSection ===
								'columns'
									? 'bg-[var(--brand-soft)]'
									: 'hover:bg-[var(--surface-hover)]'}"
								onclick={() => (structureSection = 'columns')}
								aria-pressed={structureSection === 'columns'}
							>
								<Table2
									class="h-4 w-4 shrink-0 {structureSection === 'columns'
										? 'text-primary'
										: 'text-muted-foreground'}"
								/>
								<div class="min-w-0">
									<div class="font-mono text-[14px] font-bold tabular-nums">{columns.length}</div>
									<div class="text-muted-foreground truncate text-[11px]">
										{engineProfile.kind === 'sql'
											? `Columns · ${nullableCount} nullable`
											: engineProfile.columnUnit}
									</div>
								</div>
							</button>

							<div class="flex min-h-13 items-center gap-3 px-3.5 py-2">
								<KeyRound class="text-primary h-4 w-4 shrink-0" />
								<div class="min-w-0">
									<div class="font-mono text-[14px] font-bold tabular-nums">{primaryKeyCount}</div>
									<div class="text-muted-foreground truncate text-[11px]">
										{engineProfile.kind === 'dynamodb' ? 'Partition / sort keys' : 'Primary keys'}
									</div>
								</div>
							</div>

							{#if engineProfile.kind === 'sql'}
								<button
									type="button"
									class="flex min-h-13 cursor-pointer items-center gap-3 px-3.5 py-2 text-left transition-colors {structureSection ===
									'relations'
										? 'bg-[var(--brand-soft)]'
										: 'hover:bg-[var(--surface-hover)]'}"
									onclick={() => (structureSection = 'relations')}
									aria-pressed={structureSection === 'relations'}
								>
									<Link2
										class="h-4 w-4 shrink-0 {structureSection === 'relations'
											? 'text-primary'
											: 'text-info-foreground'}"
									/>
									<div class="min-w-0">
										<div class="font-mono text-[14px] font-bold tabular-nums">{relationCount}</div>
										<div class="text-muted-foreground truncate text-[11px]">Foreign keys</div>
									</div>
								</button>
							{/if}

							{#if engineProfile.kind !== 'redis'}
								<button
									type="button"
									class="flex min-h-13 cursor-pointer items-center gap-3 px-3.5 py-2 text-left transition-colors {structureSection ===
									'indexes'
										? 'bg-[var(--brand-soft)]'
										: 'hover:bg-[var(--surface-hover)]'}"
									onclick={() => (structureSection = 'indexes')}
									aria-pressed={structureSection === 'indexes'}
								>
									<KeyRound
										class="h-4 w-4 shrink-0 {structureSection === 'indexes'
											? 'text-primary'
											: 'text-muted-foreground'}"
									/>
									<div class="min-w-0">
										<div class="font-mono text-[14px] font-bold tabular-nums">{indices.length}</div>
										<div class="text-muted-foreground truncate text-[11px]">
											{engineProfile.kind === 'dynamodb' ? 'Keys & Indexes' : 'Indexes'}
										</div>
									</div>
								</button>
							{:else}
								<div class="flex min-h-13 items-center gap-3 px-3.5 py-2">
									<Link2 class="text-info-foreground h-4 w-4 shrink-0" />
									<div class="min-w-0">
										<div class="font-mono text-[14px] font-bold tabular-nums">
											{tableTotalData.toLocaleString()}
										</div>
										<div class="text-muted-foreground truncate text-[11px]">
											Total {engineProfile.rowUnit}
										</div>
									</div>
								</div>
							{/if}
						</section>

						<div class="space-y-4">
							{#if structureSection === 'columns'}
								<section
									class="min-w-0 overflow-hidden rounded-md border bg-[var(--surface-raised)]"
								>
									<div class="flex h-10 items-center justify-between border-b px-3.5">
										<div class="flex items-center gap-2">
											<Table2 class="text-muted-foreground h-3.5 w-3.5" />
											<h3 class="text-[12px] font-semibold">
												{engineProfile.kind === 'sql'
													? 'Columns'
													: engineProfile.kind === 'dynamodb'
														? 'Attributes'
														: 'Fields'}
											</h3>
										</div>
										<div class="flex items-center gap-2">
											{#if focusedColumn}
												<span
													class="border-info-border bg-info-soft text-info-foreground inline-flex h-6 max-w-64 items-center gap-1 rounded border px-2 text-[11px] font-semibold"
												>
													<LocateFixed class="h-3 w-3 shrink-0" />
													<span class="shrink-0">Target</span>
													<span class="truncate font-mono">{focusedColumn}</span>
													<button
														type="button"
														class="-mr-1 inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded hover:bg-[var(--surface-hover)]"
														onclick={clearFocusedColumn}
														aria-label="Clear target column"
													>
														<X class="h-3 w-3" />
													</button>
												</span>
											{/if}
											<span
												class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] tabular-nums"
												>{columns.length}</span
											>
										</div>
									</div>
									<div class="overflow-x-auto">
										<table class="w-full min-w-[840px] table-fixed caption-bottom">
											<thead class="bg-[var(--surface-sunken)]">
												<tr class="border-b">
													<th class="h-8 w-[26%] px-3.5 text-left text-[11px] font-semibold"
														>Column</th
													>
													<th class="h-8 w-[20%] px-3.5 text-left text-[11px] font-semibold"
														>Data type</th
													>
													<th class="h-8 w-[28%] px-3.5 text-left text-[11px] font-semibold"
														>Properties</th
													>
													<th class="h-8 px-3.5 text-left text-[11px] font-semibold"
														>Default / reference</th
													>
												</tr>
											</thead>
											<tbody>
												{#each columns as col (col.name)}
													{@const relation = getColumnRelation(col)}
													<tr
														data-column-name={col.name}
														tabindex="-1"
														class="h-10 border-b transition-colors last:border-b-0 focus:outline-none {isFocusedColumn(
															col.name
														)
															? 'bg-info-soft ring-info-border ring-1 ring-inset'
															: 'hover:bg-[var(--surface-hover)]'}"
													>
														<td class="h-10 px-3.5">
															<div class="flex min-w-0 items-center gap-2">
																{#if col.is_primary}
																	<KeyRound class="text-primary h-3.5 w-3.5 shrink-0" />
																{:else if relation}
																	<Link2 class="text-info-foreground h-3.5 w-3.5 shrink-0" />
																{:else}
																	<span class="h-3.5 w-3.5 shrink-0" aria-hidden="true"></span>
																{/if}
																<span class="truncate font-mono text-[12px] font-semibold"
																	>{col.name}</span
																>
															</div>
														</td>
														<td class="h-10 px-3.5">
															<div
																class="flex min-w-0 items-center gap-1.5"
																title={getColumnTypeLabel(col)}
															>
																<span
																	class="bg-muted text-foreground inline-flex max-w-full shrink-0 rounded px-1.5 py-0.5 font-mono text-[11px] {col.is_enum
																		? 'font-semibold'
																		: ''}"
																>
																	{col.is_enum
																		? 'ENUM'
																		: `${col.data_type}${col.length ? `(${col.length})` : ''}`}
																</span>
																{#if col.is_enum && col.type_name}
																	<span
																		class="text-muted-foreground truncate font-mono text-[11px]"
																	>
																		{col.type_schema ? `${col.type_schema}.` : ''}{col.type_name}
																	</span>
																{:else if col.affinity && col.affinity !== col.data_type}
																	<span
																		class="text-muted-foreground truncate font-mono text-[11px]"
																		title={`SQLite ${col.affinity} affinity`}
																	>
																		{col.affinity}
																	</span>
																{/if}
															</div>
														</td>
														<td class="h-10 px-3.5">
															<div class="flex min-w-0 items-center gap-1.5 overflow-hidden">
																{#if col.is_primary}
																	<span
																		class="bg-primary/12 text-primary inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 font-mono text-[11px] font-semibold"
																	>
																		PK
																	</span>
																{/if}
																{#if relation}
																	<span
																		class="bg-info-soft text-info-foreground inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 font-mono text-[11px] font-semibold"
																	>
																		FK
																	</span>
																{/if}
																{#if col.is_unique && !col.is_primary}
																	<span
																		class="bg-muted text-foreground inline-flex h-5 shrink-0 items-center rounded px-1.5 font-mono text-[11px] font-medium"
																		>UNIQUE</span
																	>
																{/if}
																{#if col.is_autoinc}
																	<span
																		class="bg-muted text-muted-foreground inline-flex h-5 shrink-0 items-center rounded px-1.5 font-mono text-[11px] font-medium"
																		>AUTO</span
																	>
																{/if}
																{#if col.is_generated}
																	<span
																		class="bg-muted text-muted-foreground inline-flex h-5 shrink-0 items-center rounded px-1.5 font-mono text-[11px] font-medium"
																		title={col.generation || 'Generated column'}>GEN</span
																	>
																{/if}
																{#if col.is_rowid}
																	<span
																		class="bg-muted text-muted-foreground inline-flex h-5 shrink-0 items-center rounded px-1.5 font-mono text-[11px] font-medium"
																		>ROWID</span
																	>
																{/if}
																<span class="text-muted-foreground truncate text-[11px]">
																	{col.nullable ? 'Nullable' : 'Required'}
																</span>
															</div>
														</td>
														<td class="h-10 px-3.5">
															<div
																class="text-muted-foreground flex min-w-0 items-center gap-2 overflow-hidden font-mono text-[11px]"
															>
																{#if relation}
																	<button
																		type="button"
																		class="text-info-foreground inline-flex min-w-0 cursor-pointer items-center gap-1 transition-colors hover:underline"
																		title={`Open ${relation.schema}.${relation.table}`}
																		aria-label={`Open referenced table ${relation.schema}.${relation.table}`}
																		onclick={() => openForeignReference(col)}
																	>
																		<Link2 class="h-3 w-3 shrink-0" />
																		<span class="truncate"
																			>{relation.schema}.{relation.table}{relation.column
																				? `.${relation.column}`
																				: ''}</span
																		>
																	</button>
																{/if}
																{#if col.default}
																	{#if relation}
																		<span class="h-3 shrink-0 border-l"></span>
																	{/if}
																	<span class="truncate" title={`Default ${col.default}`}>
																		default {col.default}
																	</span>
																{:else if !relation}
																	<span>-</span>
																{/if}
															</div>
														</td>
													</tr>
												{:else}
													<tr>
														<td
															colspan="4"
															class="text-muted-foreground h-28 text-center text-[12px]"
														>
															No column metadata available
														</td>
													</tr>
												{/each}
											</tbody>
										</table>
									</div>
								</section>
							{:else if structureSection === 'relations' && engineProfile.kind === 'sql'}
								<section
									class="min-w-0 overflow-hidden rounded-md border bg-[var(--surface-raised)]"
								>
									<div class="flex h-10 items-center justify-between border-b px-3.5">
										<div class="flex items-center gap-2">
											<Link2 class="text-info-foreground h-3.5 w-3.5" />
											<h3 class="text-[12px] font-semibold">Foreign Keys & Relations</h3>
										</div>
										<span
											class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] tabular-nums"
											>{relationColumns.length}</span
										>
									</div>
									<div class="overflow-x-auto">
										<table class="w-full min-w-[640px] table-fixed caption-bottom">
											<thead class="bg-[var(--surface-sunken)]">
												<tr class="border-b">
													<th class="h-8 w-[28%] px-3.5 text-left text-[11px] font-semibold"
														>Column</th
													>
													<th class="h-8 w-[22%] px-3.5 text-left text-[11px] font-semibold"
														>Data type</th
													>
													<th class="h-8 w-[34%] px-3.5 text-left text-[11px] font-semibold"
														>Referenced target</th
													>
													<th class="h-8 px-3.5 text-left text-[11px] font-semibold">Nullability</th
													>
												</tr>
											</thead>
											<tbody>
												{#each relationColumns as item (item.column.name)}
													<tr
														class="h-10 border-b transition-colors last:border-b-0 hover:bg-[var(--surface-hover)]"
													>
														<td class="h-10 px-3.5">
															<div class="flex items-center gap-2">
																<Link2 class="text-info-foreground h-3.5 w-3.5 shrink-0" />
																<span class="truncate font-mono text-[12px] font-semibold"
																	>{item.column.name}</span
																>
															</div>
														</td>
														<td class="h-10 px-3.5">
															<span
																class="bg-muted text-foreground inline-flex rounded px-1.5 py-0.5 font-mono text-[11px]"
															>
																{item.column.data_type}
															</span>
														</td>
														<td class="h-10 px-3.5">
															<button
																type="button"
																class="text-info-foreground inline-flex cursor-pointer items-center gap-1 font-mono text-[11.5px] font-medium hover:underline"
																onclick={() => openForeignReference(item.column)}
															>
																<Link2 class="h-3 w-3 shrink-0" />
																<span>
																	{item.relation.schema}.{item.relation.table}{item.relation.column
																		? `.${item.relation.column}`
																		: ''}
																</span>
															</button>
														</td>
														<td class="text-muted-foreground h-10 px-3.5 text-[11px]">
															{item.column.nullable ? 'Nullable' : 'Required'}
														</td>
													</tr>
												{:else}
													<tr>
														<td
															colspan="4"
															class="text-muted-foreground h-28 text-center text-[12px]"
														>
															No foreign-key relations defined on this table
														</td>
													</tr>
												{/each}
											</tbody>
										</table>
									</div>
								</section>
							{:else if structureSection === 'indexes' && engineProfile.kind !== 'redis'}
								<section
									class="min-w-0 overflow-hidden rounded-md border bg-[var(--surface-raised)]"
								>
									<div class="flex h-10 items-center justify-between gap-3 border-b px-3.5">
										<div class="flex items-center gap-2">
											<KeyRound class="text-muted-foreground h-3.5 w-3.5" />
											<h3 class="text-[12px] font-semibold">
												{engineProfile.kind === 'dynamodb' ? 'Keys & Secondary Indexes' : 'Indexes'}
											</h3>
											<span
												class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] tabular-nums"
												>{filteredIndices.length}</span
											>
										</div>
										<div class="flex items-center gap-2">
											{#if indices.length > 4}
												<input
													type="search"
													aria-label="Filter indexes"
													class="rt-input h-7 w-48 px-2.5 text-[11.5px]"
													placeholder="Filter indexes…"
													bind:value={indexSearch}
												/>
											{/if}
										</div>
									</div>
									<div class="overflow-x-auto">
										<table class="w-full min-w-[720px] table-fixed caption-bottom">
											<thead class="bg-[var(--surface-sunken)]">
												<tr class="border-b">
													<th class="h-8 w-[30%] px-3.5 text-left text-[11px] font-semibold"
														>Name</th
													>
													<th class="h-8 w-[34%] px-3.5 text-left text-[11px] font-semibold">
														{engineProfile.kind === 'dynamodb' ? 'Key schema' : 'Columns'}
													</th>
													<th class="h-8 w-[18%] px-3.5 text-left text-[11px] font-semibold"
														>Type</th
													>
													<th class="h-8 px-3.5 text-left text-[11px] font-semibold">Method</th>
													{#if capabilities?.manageIndexes}
														<th class="h-8 w-14 px-2 text-right text-[11px] font-semibold"></th>
													{/if}
												</tr>
											</thead>
											<tbody>
												{#each filteredIndices as idx (idx.name)}
													<tr
														class="h-10 border-b transition-colors last:border-b-0 hover:bg-[var(--surface-hover)]"
													>
														<td class="h-10 px-3.5">
															<div class="flex min-w-0 items-center gap-2">
																<KeyRound
																	class="h-3.5 w-3.5 shrink-0 {idx.is_primary
																		? 'text-primary'
																		: 'text-muted-foreground'}"
																/>
																<span
																	class="truncate font-mono text-[12px] font-semibold"
																	title={idx.name}>{idx.name}</span
																>
															</div>
														</td>
														<td class="h-10 px-3.5">
															<div class="flex flex-wrap items-center gap-1 py-1">
																{#each idx.columns || [] as colName (colName)}
																	<button
																		type="button"
																		class="bg-muted text-foreground hover:text-primary inline-flex max-w-full cursor-pointer rounded px-1.5 py-0.5 font-mono text-[11px] transition-colors hover:bg-[var(--brand-soft)]"
																		onclick={() => jumpToColumnFromIndex(colName)}
																		title={`Inspect column ${colName}`}
																	>
																		{colName}
																	</button>
																{:else}
																	<span class="text-muted-foreground text-[11px]">-</span>
																{/each}
															</div>
														</td>
														<td class="h-10 px-3.5">
															{#if idx.is_primary}
																<span
																	class="bg-primary/12 text-primary inline-flex h-5 items-center rounded px-1.5 font-mono text-[11px] font-semibold"
																>
																	PRIMARY
																</span>
															{:else if idx.is_unique}
																<span
																	class="bg-info-soft text-info-foreground inline-flex h-5 items-center rounded px-1.5 font-mono text-[11px] font-semibold"
																>
																	UNIQUE
																</span>
															{:else}
																<span
																	class="bg-muted text-muted-foreground inline-flex h-5 items-center rounded px-1.5 font-mono text-[11px] font-medium"
																>
																	INDEX
																</span>
															{/if}
														</td>
														<td class="h-10 px-3.5">
															<span class="text-muted-foreground font-mono text-[11px]">
																{idx.algorithm || 'btree'}
															</span>
														</td>
														{#if capabilities?.manageIndexes}
															<td class="h-10 px-2 text-right">
																{#if !idx.is_primary}
																	<button
																		type="button"
																		class="rt-toolbar-button text-danger-foreground hover:bg-danger-soft inline-flex h-7 w-7 cursor-pointer"
																		onclick={() => openDropIndex(idx)}
																		title={`Drop index ${idx.name}`}
																		aria-label={`Drop index ${idx.name}`}
																	>
																		<Trash2 class="h-3.5 w-3.5" />
																	</button>
																{/if}
															</td>
														{/if}
													</tr>
												{:else}
													<tr>
														<td
															colspan={capabilities?.manageIndexes ? 5 : 4}
															class="text-muted-foreground h-28 text-center text-[12px]"
														>
															{indexSearch ? 'No matching indexes' : 'No indexes defined'}
														</td>
													</tr>
												{/each}
											</tbody>
										</table>
									</div>
								</section>
							{/if}
						</div>
					</div>
				{/if}
			</div>
		</div>

		<!-- Data Tab -->
		<div
			role="tabpanel"
			hidden={activeSubTab !== 'data'}
			class="min-h-0 flex-1 flex-col bg-[var(--background)] {activeSubTab === 'data'
				? 'flex'
				: 'hidden'}"
		>
			<!-- Filters Panel -->
			{#if filters.length > 0}
				<section class="border-b bg-[var(--surface-raised)]">
					<div class="flex h-10 items-center justify-between border-b px-3.5">
						<div class="flex items-center gap-2">
							<Filter class="text-muted-foreground h-3.5 w-3.5" />
							<span class="text-[12px] font-semibold">Filters</span>
							<span class="text-muted-foreground text-[11px] tabular-nums">
								{filters.filter((filter) => filter.enabled).length} active
							</span>
						</div>
						<button
							type="button"
							class="rt-toolbar-button h-7 gap-1.5 px-2.5 text-[12px] font-medium"
							onclick={addFilter}
						>
							<Plus class="h-3.5 w-3.5" />
							Add condition
						</button>
					</div>

					<div class="space-y-2 p-3">
						{#each filters as filter (filter.id)}
							<div
								class="grid grid-cols-[22px_180px_148px_minmax(160px,1fr)_32px] items-center gap-2"
							>
								<input
									type="checkbox"
									id="filter-{filter.id}"
									checked={filter.enabled}
									onchange={() => {
										filter.enabled = !filter.enabled;
										filters = [...filters];
									}}
									aria-label="Enable filter"
								/>

								<FilterCombobox
									options={columns.map((col) => ({ value: col.name, label: col.name }))}
									value={filter.column}
									onChange={(v) => updateFilter(filter.id, 'column', v)}
									placeholder="Column"
									class="w-full"
								/>

								<FilterCombobox
									options={FILTER_OPERATORS}
									value={filter.operator}
									onChange={(v) => updateFilter(filter.id, 'operator', v)}
									placeholder="Operator"
									class="w-full"
								/>

								{#if filterNeedsValue(filter.operator)}
									<input
										type="text"
										class="rt-input placeholder:text-muted-foreground h-8 w-full px-3 text-[12px]"
										placeholder="Value"
										value={filter.value}
										oninput={(e) => updateFilter(filter.id, 'value', e.currentTarget.value)}
										onkeydown={(event) => event.key === 'Enter' && applyFilters()}
									/>
								{:else}
									<span class="text-muted-foreground px-2 text-[12px]">No value required</span>
								{/if}

								<button
									type="button"
									class="rt-toolbar-button hover:text-destructive h-7 w-7"
									onclick={() => removeFilter(filter.id)}
									title="Remove condition"
									aria-label="Remove filter condition"
								>
									<X class="h-3.5 w-3.5" />
								</button>
							</div>
						{/each}
					</div>

					<div class="flex h-10 items-center justify-between border-t px-3.5">
						<span class="text-muted-foreground text-[11px]">
							Filters are applied when you run them.
						</span>
						<div class="flex items-center gap-1.5">
							<button
								type="button"
								class="rt-toolbar-button h-7 px-2.5 text-[12px] font-medium"
								onclick={clearFilters}
							>
								Reset
							</button>
							<button
								type="button"
								class="rt-primary-button inline-flex h-7 items-center rounded-md px-3 text-[12px] font-semibold"
								onclick={applyFilters}
							>
								Run filters
							</button>
						</div>
					</div>
				</section>
			{/if}

			{#if engineProfile.kind === 'redis'}
				<div
					class="flex h-10 shrink-0 items-center justify-between gap-2 border-b bg-[var(--surface-raised)] px-3.5"
				>
					<div class="flex min-w-0 items-center gap-2">
						<KeyRound class="text-primary h-3.5 w-3.5 shrink-0" />
						<span class="text-[12px] font-semibold">Redis key workbench</span>
						<span class="text-muted-foreground hidden text-[11px] sm:inline">
							Select any row to inspect & edit String, Hash, List, Set, ZSet, or Stream values.
						</span>
					</div>
					<div class="flex shrink-0 items-center gap-1.5">
						{#if inspectedRedisKey}
							<button
								type="button"
								class="rt-secondary-button h-7 cursor-pointer px-2.5 text-[11.5px] font-medium"
								onclick={() => (inspectedRedisKey = null)}
							>
								Hide inspector
							</button>
						{:else if tableData.length > 0}
							<button
								type="button"
								class="rt-secondary-button h-7 cursor-pointer px-2.5 text-[11.5px] font-medium"
								onclick={() => {
									const firstKey = selectedRows[0]?.key || tableData[0]?.key;
									if (typeof firstKey === 'string' && firstKey) inspectedRedisKey = firstKey;
								}}
							>
								Inspect key
							</button>
						{/if}
						{#if !writeBlocked}
							<button
								type="button"
								class="rt-primary-button inline-flex h-7 cursor-pointer items-center gap-1 rounded px-2.5 text-[11.5px] font-semibold"
								onclick={() => (newRedisKeyOpen = true)}
							>
								<Plus class="h-3.5 w-3.5" />
								New key
							</button>
						{/if}
					</div>
				</div>
			{/if}

			<!-- Data Grid (+ Redis Type-Aware Split Inspector) -->
			<div class="flex min-h-0 flex-1 overflow-hidden">
				<div class="min-h-0 min-w-0 flex-1 overflow-hidden">
					<DataGrid
						tabId={tab.id}
						{columns}
						data={tableData}
						totalRows={tableTotalData}
						{currentPage}
						pageSize={tableLimit}
						{sorting}
						onPageChange={handlePageChange}
						onPageSizeChange={handlePageSizeChange}
						defaultSchema={tab.schema || ''}
						onOpenReference={(column) => openForeignReference(column)}
						onSortingChange={handleSortingChange}
						onRefresh={refreshData}
						onAddFilter={addFilter}
						onExport={openExportDialog}
						onSelectionChange={handleExportSelection}
						{exporting}
						readonly={writeBlocked}
						detailTitle={tab.schema && tab.table ? `${tab.schema}.${tab.table}` : 'Table row'}
						loading={isLoadingData}
						loadingTitle={dataLoadingTitle}
						loadingDescription={dataLoadingDescription}
						hideFooter={true}
					/>
				</div>

				{#if engineProfile.kind === 'redis' && inspectedRedisKey}
					<RedisKeyInspector
						connectionId={tab.connectionId}
						schema={tab.schema || 'db0'}
						keyName={inspectedRedisKey}
						{writeBlocked}
						onClose={() => (inspectedRedisKey = null)}
						onKeyChanged={(ev) => {
							if (ev.action === 'renamed') {
								inspectedRedisKey = ev.key;
							} else if (ev.action === 'deleted') {
								inspectedRedisKey = null;
							}
							refreshData();
						}}
					/>
				{/if}
			</div>
		</div>

		<!-- DDL Tab -->
		<div
			role="tabpanel"
			hidden={activeSubTab !== 'ddl'}
			class="min-h-0 flex-1 flex-col overflow-hidden bg-[var(--background)] {activeSubTab === 'ddl'
				? 'flex'
				: 'hidden'}"
		>
			<div
				class="flex h-11 shrink-0 items-center justify-between gap-3 border-b bg-[var(--surface-raised)] px-3.5"
			>
				<div class="flex items-center gap-2.5">
					<Code class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
					<span class="text-foreground text-[12px] font-semibold">{engineProfile.ddlTitle}</span>
					<span
						class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] font-medium"
					>
						{engineProfile.ddlBadge}
					</span>
				</div>
				{#if tableDDL}
					<button
						type="button"
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
						onclick={() => void copyDDL()}
					>
						{#if ddlCopied}
							<Check class="text-success h-3.5 w-3.5" />
							Copied
						{:else}
							<Copy class="h-3.5 w-3.5" />
							{engineProfile.ddlCopyLabel}
						{/if}
					</button>
				{/if}
			</div>
			<div class="min-h-0 flex-1 overflow-auto p-4">
				{#if isLoadingDDL}
					<div class="flex h-32 items-center justify-center">
						<div
							class="h-6 w-6 animate-spin rounded-full border-2 border-current border-t-transparent"
						></div>
					</div>
				{:else if tableDDL}
					<div class="overflow-hidden rounded-md border bg-[var(--surface-raised)]">
						<pre
							class="rt-code-surface overflow-auto p-4 font-mono text-[12px] leading-relaxed whitespace-pre-wrap">{tableDDL}</pre>
					</div>
				{:else}
					<div class="text-muted-foreground py-8 text-center text-[12px]">No DDL available</div>
				{/if}
			</div>
		</div>

		<!-- TablePlus-style Bottom View & Pagination Bar -->
		<div
			class="flex h-10 shrink-0 items-center justify-between gap-3 border-t bg-[var(--surface-raised)] px-3.5"
		>
			<div role="tablist" class="rt-segmented-track" aria-label="View mode">
				<button
					type="button"
					role="tab"
					aria-selected={activeSubTab === 'data'}
					data-state={activeSubTab === 'data' ? 'active' : 'inactive'}
					class="rt-segmented-trigger"
					onclick={() => setSubTab('data')}
					title={`${engineProfile.dataTabLabel} (Alt+1)`}
				>
					<Table2 class="h-3.5 w-3.5" />
					{engineProfile.dataTabLabel}
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={activeSubTab === 'structure'}
					data-state={activeSubTab === 'structure' ? 'active' : 'inactive'}
					class="rt-segmented-trigger"
					onclick={() => setSubTab('structure')}
					title={`${engineProfile.structureTabLabel} (Alt+2)`}
				>
					<LayoutGrid class="h-3.5 w-3.5" />
					{engineProfile.structureTabLabel}
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={activeSubTab === 'ddl'}
					data-state={activeSubTab === 'ddl' ? 'active' : 'inactive'}
					class="rt-segmented-trigger"
					onclick={() => setSubTab('ddl')}
					title={`${engineProfile.ddlTabLabel} (Alt+3)`}
				>
					<Code class="h-3.5 w-3.5" />
					{engineProfile.ddlTabLabel}
				</button>
			</div>

			{#if activeSubTab === 'data'}
				<div class="flex items-center gap-3">
					<span class="text-muted-foreground text-[11px]">
						Showing
						<span class="text-foreground font-mono font-medium tabular-nums"
							>{firstVisibleRow.toLocaleString()}-{lastVisibleRow.toLocaleString()}</span
						>
						of <span class="font-mono tabular-nums">{tableTotalData.toLocaleString()}</span>
					</span>
					<span class="h-3 border-l"></span>
					<div class="flex items-center gap-1.5">
						<span class="text-muted-foreground mr-1 text-[11px] tabular-nums">
							Page <span class="text-foreground font-semibold">{currentPage + 1}</span> of {totalPages}
						</span>
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
							disabled={currentPage === 0}
							onclick={() => handlePageChange(currentPage - 1)}
							title="Previous page"
							aria-label="Previous page"
						>
							<ChevronLeft class="h-3.5 w-3.5" />
						</button>
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
							disabled={currentPage + 1 >= totalPages}
							onclick={() => handlePageChange(currentPage + 1)}
							title="Next page"
							aria-label="Next page"
						>
							<ChevronRight class="h-3.5 w-3.5" />
						</button>
					</div>
				</div>
			{:else}
				<div class="text-muted-foreground flex items-center gap-2 text-[11px]">
					<span class="tabular-nums">{columns.length} {engineProfile.columnUnit}</span>
					{#if engineProfile.kind !== 'redis'}
						<span class="h-3 border-l"></span>
						<span class="tabular-nums">{indices.length} indexes</span>
					{/if}
					{#if tableTotalData > 0}
						<span class="h-3 border-l"></span>
						<span class="tabular-nums"
							>{tableTotalData.toLocaleString()} {engineProfile.rowUnit}</span
						>
					{/if}
				</div>
			{/if}
		</div>
	</div>
</div>

<ExportDialog
	open={exportDialogOpen}
	source="table"
	sourceName={tab.schema && tab.table ? `${tab.schema}.${tab.table}` : ''}
	engine={capabilities?.displayName || capabilities?.engine || ''}
	pageRows={tableData.length}
	totalRows={tableTotalData}
	selectedRows={selectedRows.length}
	initialScope={exportInitialScope}
	{exporting}
	cancelling={exportCancelling}
	progress={exportProgress}
	onClose={() => (exportDialogOpen = false)}
	onCancelExport={cancelRunningExport}
	onExport={handleExport}
/>

<ObjectChangeDialog
	open={changeIntent !== null}
	connectionId={tab.connectionId}
	intent={changeIntent}
	{capabilities}
	reference={changeReference ||
		new database.ObjectReference({
			kind: 'table',
			schema: tab.schema || '',
			name: tab.table || ''
		})}
	table={new database.Table({
		Schema: tab.schema || '',
		Name: tab.table || ''
	})}
	{columns}
	onClose={() => {
		changeIntent = null;
		changeReference = null;
	}}
	onApplied={handleStructureChangeApplied}
/>

{#if engineProfile.kind === 'redis'}
	<RedisNewKeyDialog
		open={newRedisKeyOpen}
		connectionId={tab.connectionId}
		schema={tab.schema || 'db0'}
		onClose={() => (newRedisKeyOpen = false)}
		onCreated={(createdKey) => {
			inspectedRedisKey = createdKey;
			refreshData();
		}}
	/>
{/if}
