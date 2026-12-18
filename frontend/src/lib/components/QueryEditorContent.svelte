<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import {
		Play,
		Loader2,
		History,
		Trash2,
		Clock,
		X,
		Eraser,
		TriangleAlert,
		CircleDot,
		CheckCheck,
		Undo2,
		Square,
		Bookmark,
		ChartNoAxesCombined,
		LocateFixed,
		Settings2,
		WandSparkles,
		FolderOpen,
		Save,
		BarChart3,
		Table2
	} from 'lucide-svelte';
	import {
		BeginTransaction,
		CancelQuery,
		CommitTransaction,
		ExecuteQuery,
		ExplainQuery,
		ExportQueryResults,
		OpenSQLFile,
		RollbackTransaction,
		SaveSQLFile,
		SetConnectionWriteAccess
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { getCachedCapabilities } from '$lib/stores/capabilities.svelte';
	import { createServiceError } from '$lib/errors/service';
	import { getEngineUIProfile } from '$lib/database/engineProfile';
	import {
		ensureCustomMonacoLanguages,
		getEngineEditorSpec,
		registerEngineCompletionProvider
	} from '$lib/editor/languages';
	import { updateStatus, addConsoleLog } from '$lib/stores/status.svelte';
	import {
		addQueryToHistory,
		getQueryHistory,
		clearQueryHistory,
		deleteQueryHistoryItem,
		type QueryHistoryItem
	} from '$lib/stores/queryHistory.svelte';
	import { getSqlAutocompleteMetadata, loadSchemaInfo } from '$lib/stores/schema.svelte';
	import { registerSqlCompletionProvider } from '$lib/sql/autocomplete';
	import { getQueryResultPage, QUERY_RESULT_PAGE_SIZE } from '$lib/query/results';
	import DataGrid from '$lib/components/database/DataGrid.svelte';
	import ExportDialog from '$lib/components/database/ExportDialog.svelte';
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
	import { database, db } from '$lib/bindings/models';
	import type * as Monaco from 'monaco-editor';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import type { Tab } from '$lib/models/Tab';
	import ExplainPlanViewer from '$lib/components/query/ExplainPlanViewer.svelte';
	import QueryVariablesDialog from '$lib/components/query/QueryVariablesDialog.svelte';
	import SavedQueriesDrawer from '$lib/components/query/SavedQueriesDrawer.svelte';
	import QueryToolingSettings from '$lib/components/query/QueryToolingSettings.svelte';
	import QueryResultChart from '$lib/components/query/QueryResultChart.svelte';
	import { extractQueryVariableNames, type QueryVariableInput } from '$lib/query/variables';
	import { formatSql, lintSql, type SqlLintIssue } from '$lib/sql/tooling';
	import { queryToolingStore } from '$lib/stores/queryTooling.svelte';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { getSqlIdentifierAtOffset, resolveSqlObjectTarget } from '$lib/sql/navigation';
	import { ensureColumnsForTables } from '$lib/stores/schema.svelte';
	import {
		containsDdlStatement,
		getExecutableStatementAtCursor,
		parseTableReferences
	} from '$lib/sql/context';
	import type { SavedQuery } from '$lib/query/snippets';
	import { focusTrap } from '$lib/actions/focusTrap';
	import { APPLICATION, APPLICATION_EVENTS, TIME, UI_RUNTIME } from '$lib/config/application';

	interface Props {
		tab: Tab;
		active?: boolean;
	}

	interface NavigationNotice {
		title: string;
		detail: string;
	}

	let { tab, active = true }: Props = $props();
	const tabConnectionDriver = $derived(
		connectionStore.connections.find((c) => c.id === tab.connectionId)?.driver ||
			connectionStore.activeConnection?.driver
	);
	const consoleProfile = $derived(getEngineUIProfile(tabConnectionDriver));
	const editorSpec = $derived(getEngineEditorSpec(tabConnectionDriver));

	let editorContainer: HTMLDivElement;
	let editor: Monaco.editor.IStandaloneCodeEditor | null = null;
	let editorModel: Monaco.editor.ITextModel | null = null;
	let monaco: typeof Monaco | null = null;
	let themeObserver: MutationObserver | null = null;
	let layoutObserver: ResizeObserver | null = null;
	let layoutRafId: number | null = null;
	let completionRegistration: Monaco.IDisposable | null = null;
	let contentChangeRegistration: Monaco.IDisposable | null = null;
	let focusRegistration: Monaco.IDisposable | null = null;
	let connectionSwitchHandler: (() => void) | null = null;
	let databaseObjectsChangedHandler: ((event: Event) => void) | null = null;
	let destroyed = false;
	let currentSql = $state(tab.sql || '');
	let sqlFileToken = $state(tab.sqlFileToken || '');
	let sqlFilePath = $state(tab.sqlFilePath || '');
	let sqlFileName = $state(tab.sqlFileName || '');
	let sqlFileSavedContent = $state(tab.sqlFileSavedContent ?? tab.sql ?? '');
	let sqlFileBusy = $state(false);
	const sqlFileDirty = $derived(Boolean(sqlFileName) && currentSql !== sqlFileSavedContent);

	let isRunning = $state(false);
	let queryCancelling = $state(false);
	let queryAttemptID = $state('');
	let queryElapsedSeconds = $state(0);
	let queryElapsedTimer: ReturnType<typeof setInterval> | null = null;
	let queryCancelled = $state(false);
	let queryResults = $state.raw<Record<string, any>[]>([]);
	let queryResultSets = $state.raw<database.QueryResultSet[]>([]);
	let activeResultSetIndex = $state(0);
	let queryResultTruncated = $state(false);
	let queryResultLimit = $state(0);
	let resultPage = $state(0);
	let resultColumns = $state.raw<database.Structure[]>([]);
	let resultView = $state<'grid' | 'chart'>('grid');
	let errorMessage = $state<string>('');
	let errorCode = $state<string>('');
	let errorHint = $state<string>('');
	let executedQuery = $state<string>('');
	let unsafeQueryPending = $state<string>('');
	let unsafeQueryVariables = $state<database.QueryVariable[]>([]);
	let unsafeMutationDetail = $state('');
	let transactionID = $state('');
	let transactionState = $state<
		'idle' | 'starting' | 'active' | 'failed' | 'committing' | 'rolling_back'
	>('idle');
	let transactionHasActivity = $state(false);
	let transactionRelockWrites = $state(false);
	let showHistory = $state(false);
	let autocompleteRefreshing = $state(false);
	let exportDialogOpen = $state(false);
	let exporting = $state(false);
	let exportCancelling = $state(false);
	let exportProgress = $state<database.ExportProgress | null>(null);
	let exportJobID = $state('');
	let stopExportProgressPolling: (() => void) | null = null;
	let exportInitialScope = $state<ExportScope>('loaded');
	let selectedRows = $state.raw<Record<string, any>[]>([]);
	let selectedRowIndexes = $state.raw<number[]>([]);
	let explainPlan = $state<database.ExplainPlan | null>(null);
	let explainLoading = $state(false);
	let savedQueriesOpen = $state(false);
	let toolingSettingsOpen = $state(false);
	let variableDialogOpen = $state(false);
	let variableNames = $state<string[]>([]);
	let pendingQueryAction = $state<'run' | 'explain' | null>(null);
	let pendingVariableQuery = $state('');
	let resultNotice = $state('');
	let capabilities = $state<database.Capabilities | null>(null);
	let lintIssues = $state<SqlLintIssue[]>([]);
	let navigationNotice = $state<NavigationNotice | null>(null);
	let lintTimer: ReturnType<typeof setTimeout> | null = null;
	let queryCommandHandler: ((event: Event) => void) | null = null;
	const visibleQueryResults = $derived(getQueryResultPage(queryResults, resultPage));
	const autocompleteMetadata = $derived(getSqlAutocompleteMetadata(tab.connectionId));

	async function refreshAutocomplete(force = false) {
		autocompleteRefreshing = true;
		try {
			await loadSchemaInfo(tab.connectionId, force);
		} finally {
			autocompleteRefreshing = false;
		}
	}

	async function refreshCapabilities(force = false) {
		try {
			const response = await getCachedCapabilities(tab.connectionId, force);
			if (!response.errors?.length) capabilities = response.data || null;
		} catch {
			capabilities = null;
		}
	}

	onMount(async () => {
		const spec = getEngineEditorSpec(tabConnectionDriver);
		const [, monacoMod] = await Promise.all([
			refreshAutocomplete(),
			import('$lib/editor/monaco'),
			refreshCapabilities()
		]);
		if (destroyed) return;

		monaco = monacoMod.default as unknown as typeof Monaco;
		ensureCustomMonacoLanguages(monaco);

		const modelUri = monaco.Uri.parse(
			`inmemory://${APPLICATION.id}/query/${encodeURIComponent(tab.connectionId)}/${tab.id}.${spec.fileExtension}`
		);
		completionRegistration =
			spec.kind === 'sql'
				? registerSqlCompletionProvider(monaco)
				: registerEngineCompletionProvider(monaco, spec, modelUri, () =>
						autocompleteMetadata.tables.map((t) => t.name)
					);

		// Get initial content from tab if present; replace untouched SQL placeholder on NoSQL engines.
		const defaultSqlStub = '-- Press Ctrl+Space for schema-aware suggestions\n\nSELECT * FROM ';
		const initialSql = tab.sqlFileToken
			? (tab.sql ?? '')
			: tab.sql && !(spec.kind !== 'sql' && tab.sql.trim() === defaultSqlStub.trim())
				? tab.sql
				: spec.starterContent;
		currentSql = initialSql;

		const editorTheme = document.documentElement.classList.contains('dark') ? 'vs-dark' : 'vs';
		monaco.editor.getModel(modelUri)?.dispose();
		editorModel = monaco.editor.createModel(initialSql, spec.languageId, modelUri);

		editor = monaco.editor.create(editorContainer, {
			model: editorModel,
			theme: editorTheme,
			minimap: { enabled: false },
			fontSize: 12,
			fontFamily: "'JetBrains Mono Variable', 'JetBrains Mono', monospace",
			lineHeight: 20,
			lineNumbers: 'on',
			automaticLayout: false,
			scrollBeyondLastLine: false,
			wordWrap: 'on',
			padding: { top: 8, bottom: 8 },
			quickSuggestions: {
				other: true,
				comments: false,
				strings: false
			},
			quickSuggestionsDelay: 80,
			suggestOnTriggerCharacters: true,
			wordBasedSuggestions: 'off',
			acceptSuggestionOnEnter: 'on',
			snippetSuggestions: 'top',
			suggestSelection: 'recentlyUsedByPrefix',
			parameterHints: { enabled: true },
			suggest: {
				preview: true,
				showKeywords: true,
				showFunctions: true,
				showFields: true,
				showStructs: true,
				showModules: true,
				showSnippets: true
			}
		});

		contentChangeRegistration = editor.onDidChangeModelContent(() => {
			currentSql = editor?.getValue() || '';
			tabsStore.updateTab(tab.id, { sql: currentSql });
			navigationNotice = null;
			scheduleLint();
		});
		focusRegistration = editor.onDidFocusEditorText(() => {
			if (autocompleteMetadata.error || autocompleteMetadata.tables.length === 0) {
				void refreshAutocomplete();
			}
		});

		connectionSwitchHandler = () => {
			void refreshAutocomplete(true);
			void refreshCapabilities();
		};
		window.addEventListener('connection-switched', connectionSwitchHandler);
		databaseObjectsChangedHandler = (event: Event) => {
			const detail = (event as CustomEvent<{ connectionId?: string }>).detail;
			if (!detail?.connectionId || detail.connectionId === tab.connectionId) {
				void refreshAutocomplete(true);
			}
		};
		window.addEventListener('database-objects-changed', databaseObjectsChangedHandler);

		themeObserver = new MutationObserver(() => {
			monaco?.editor.setTheme(
				document.documentElement.classList.contains('dark') ? 'vs-dark' : 'vs'
			);
		});
		themeObserver.observe(document.documentElement, {
			attributes: true,
			attributeFilter: ['class']
		});

		// Add keyboard shortcut for run (Ctrl+Enter or Cmd+Enter)
		editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => {
			handleRun();
		});
		editor.addCommand(monaco.KeyMod.Shift | monaco.KeyMod.Alt | monaco.KeyCode.KeyF, () => {
			formatEditor();
		});
		editor.addCommand(monaco.KeyCode.F12, () => {
			void jumpToIdentifier();
		});

		queryCommandHandler = (event: Event) => {
			const detail = (
				event as CustomEvent<{
					tabId?: string;
					command?: string;
				}>
			).detail;
			if (detail?.tabId && detail.tabId !== tab.id) return;
			switch (detail?.command) {
				case 'runQuery':
					void handleRun();
					break;
				case 'formatQuery':
					formatEditor();
					break;
				case 'explainQuery':
					void handleExplain();
					break;
				case 'saveQuery':
					savedQueriesOpen = true;
					break;
				case 'jumpToObject':
					void jumpToIdentifier();
					break;
			}
		};
		window.addEventListener(APPLICATION_EVENTS.queryCommand, queryCommandHandler);
		layoutObserver = new ResizeObserver(() => {
			if (!active || !editor || layoutRafId !== null) return;
			layoutRafId = requestAnimationFrame(() => {
				layoutRafId = null;
				if (active && editor && editorContainer && editorContainer.clientWidth > 0) {
					editor.layout();
				}
			});
		});
		if (editorContainer) {
			layoutObserver.observe(editorContainer);
		}
		scheduleLint();
	});

	$effect(() => {
		if (!active || !editor) return;
		const raf = requestAnimationFrame(() => {
			if (active && editor && editorContainer && editorContainer.clientWidth > 0) {
				editor.layout();
			}
		});
		return () => cancelAnimationFrame(raf);
	});

	onDestroy(() => {
		destroyed = true;
		if (connectionSwitchHandler) {
			window.removeEventListener('connection-switched', connectionSwitchHandler);
		}
		if (databaseObjectsChangedHandler) {
			window.removeEventListener('database-objects-changed', databaseObjectsChangedHandler);
		}
		if (queryCommandHandler) {
			window.removeEventListener(APPLICATION_EVENTS.queryCommand, queryCommandHandler);
		}
		themeObserver?.disconnect();
		layoutObserver?.disconnect();
		if (layoutRafId !== null) {
			cancelAnimationFrame(layoutRafId);
			layoutRafId = null;
		}
		focusRegistration?.dispose();
		contentChangeRegistration?.dispose();
		completionRegistration?.dispose();
		editor?.dispose();
		editorModel?.dispose();
		stopExportProgressPolling?.();
		if (queryElapsedTimer) globalThis.clearInterval(queryElapsedTimer);
		if (lintTimer) globalThis.clearTimeout(lintTimer);
		if (queryAttemptID) {
			void CancelQuery(queryAttemptID).catch(() => {});
		}
		if (transactionID && transactionState !== 'committing' && transactionState !== 'rolling_back') {
			const finishingID = transactionID;
			const shouldRelock = transactionRelockWrites;
			void RollbackTransaction(finishingID)
				.catch(() => {})
				.finally(() => {
					if (shouldRelock) void relockTransactionWriteAccess(true);
				});
		}
	});

	// Get the query to execute - either selected text or current statement
	function getQueryToExecute(): string {
		if (!editor) return '';

		// First check if there's selected text
		const selection = editor.getSelection();
		if (selection && !selection.isEmpty()) {
			return editor.getModel()?.getValueInRange(selection) || '';
		}

		// Otherwise, get the statement at cursor position (delimited by ;)
		const fullText = editor.getValue();
		const position = editor.getPosition();
		if (!position) return fullText;

		const offset = editor.getModel()?.getOffsetAt(position) || 0;
		return getExecutableStatementAtCursor(fullText, offset).text.trim();
	}

	function getTabConnection() {
		return connectionStore.connections.find((connection) => connection.id === tab.connectionId);
	}

	function temporaryWritesAreUnlocked(): boolean {
		const connection = getTabConnection();
		return connection?.accessMode === 'read-only' && Boolean(connection.writeUnlocked);
	}

	function invalidateConnectionViews() {
		const revision = Date.now();
		for (const openTab of tabsStore.allTabs) {
			if (openTab.connectionId === tab.connectionId && openTab.kind === 'table') {
				tabsStore.updateTab(openTab.id, { revision });
			}
		}
		window.dispatchEvent(
			new CustomEvent('database-objects-changed', {
				detail: { connectionId: tab.connectionId }
			})
		);
	}

	function discardTransactionOutput() {
		queryResults = [];
		queryResultSets = [];
		activeResultSetIndex = 0;
		queryResultTruncated = false;
		queryResultLimit = 0;
		resultPage = 0;
		resultColumns = [];
		selectedRows = [];
		selectedRowIndexes = [];
		explainPlan = null;
		executedQuery = '';
		queryCancelled = false;
		resultNotice =
			'Transaction rolled back. Transaction-scoped results were cleared and database views were refreshed.';
	}

	async function relockTransactionWriteAccess(shouldRelock: boolean): Promise<boolean | null> {
		if (!shouldRelock) return null;
		const connection = getTabConnection();
		const connectionLabel = connection?.name || connection?.database || 'this connection';
		try {
			const response = await SetConnectionWriteAccess(
				new db.SetConnectionWriteAccessRequest({
					connectionId: tab.connectionId,
					enable: false,
					confirmation: ''
				})
			);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not relock writes');
			}
			await connectionStore.refreshConnections();
			addConsoleLog(`Writes relocked for ${connectionLabel}`, 'success');
			return true;
		} catch (error: any) {
			addConsoleLog(
				`Writes remain temporarily unlocked for ${connectionLabel}: ${error?.message || 'relock failed'}`,
				'warn'
			);
			return false;
		}
	}

	function scheduleLint() {
		if (lintTimer) globalThis.clearTimeout(lintTimer);
		if (!editorSpec.enableSqlLint) {
			lintIssues = [];
			if (editorModel && monaco) {
				monaco.editor.setModelMarkers(editorModel, `${APPLICATION.id}-sql-lint-${tab.id}`, []);
			}
			return;
		}
		lintTimer = globalThis.setTimeout(() => {
			if (!editorModel || !monaco) return;
			const issues = lintSql(editorModel.getValue(), queryToolingStore.lint);
			lintIssues = issues;
			monaco.editor.setModelMarkers(
				editorModel,
				`${APPLICATION.id}-sql-lint-${tab.id}`,
				issues.map((issue) => {
					const start = editorModel!.getPositionAt(issue.start);
					const end = editorModel!.getPositionAt(Math.max(issue.end, issue.start + 1));
					return {
						startLineNumber: start.lineNumber,
						startColumn: start.column,
						endLineNumber: end.lineNumber,
						endColumn: end.column,
						message: issue.message,
						code: issue.rule,
						source: `${APPLICATION.name} SQL lint`,
						severity:
							issue.severity === 'error'
								? monaco!.MarkerSeverity.Error
								: monaco!.MarkerSeverity.Warning
					};
				})
			);
		}, UI_RUNTIME.sqlLintDebounceMs);
	}

	function selectLintIssue(issue: SqlLintIssue) {
		if (!editor || !editorModel) return;
		const start = editorModel.getPositionAt(issue.start);
		const end = editorModel.getPositionAt(Math.max(issue.end, issue.start + 1));
		editor.setSelection({
			startLineNumber: start.lineNumber,
			startColumn: start.column,
			endLineNumber: end.lineNumber,
			endColumn: end.column
		});
		editor.revealPositionInCenter(start);
		editor.focus();
		toolingSettingsOpen = false;
	}

	function formatEditor() {
		if (!editor || !editorModel || !editorSpec.enableSqlLint) return;
		const selection = editor.getSelection();
		const range = selection && !selection.isEmpty() ? selection : editorModel.getFullModelRange();
		const source = editorModel.getValueInRange(range);
		if (!source.trim()) return;
		const formatted = formatSql(source, autocompleteMetadata.dialect, queryToolingStore.format);
		editor.executeEdits(`${APPLICATION.id}-format`, [
			{
				range,
				text: formatted,
				forceMoveMarkers: true
			}
		]);
		editor.pushUndoStop();
		updateStatus('SQL formatted with the active dialect settings', 'success');
	}

	function clearEditor() {
		if (!editor || !editorModel) {
			updateStatus('The SQL editor is still loading', 'info');
			return;
		}
		if (!editorModel.getValue()) {
			updateStatus('The SQL editor is already empty', 'info');
			editor.focus();
			return;
		}

		editor.pushUndoStop();
		editor.executeEdits(`${APPLICATION.id}-clear-editor`, [
			{
				range: editorModel.getFullModelRange(),
				text: '',
				forceMoveMarkers: true
			}
		]);
		editor.pushUndoStop();
		editor.setPosition({ lineNumber: 1, column: 1 });
		editor.focus();
		updateStatus(
			`SQL editor cleared${sqlFileName ? ' · file has unsaved changes' : ''} · press Ctrl/Cmd+Z to undo`,
			'info'
		);
	}

	async function openSQLWorkspaceFile() {
		if (sqlFileBusy) return;
		sqlFileBusy = true;
		try {
			const response = await OpenSQLFile();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not open SQL file');
			}
			if (!response.data?.token) return;
			const file = response.data;
			const newTabID = tabsStore.newQueryTabWithContent(tab.connectionId, file.content, file.name);
			tabsStore.updateTab(newTabID, {
				sqlFileToken: file.token,
				sqlFilePath: file.path,
				sqlFileName: file.name,
				sqlFileSavedContent: file.content
			});
			updateStatus(`Opened ${file.name}`, 'success');
		} catch (error: any) {
			updateStatus(error?.message || 'Could not open SQL file', 'error');
		} finally {
			sqlFileBusy = false;
		}
	}

	async function saveSQLWorkspaceFile(saveAs = false) {
		if (sqlFileBusy) return;
		sqlFileBusy = true;
		try {
			const content = editor?.getValue() ?? currentSql;
			const response = await SaveSQLFile(
				new db.SaveSQLFileRequest({
					token: sqlFileToken,
					content,
					saveAs,
					suggestedName: sqlFileName || `${tab.title || 'query'}.sql`
				})
			);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not save SQL file');
			}
			if (!response.data?.token) return;
			const file = response.data;
			sqlFileToken = file.token;
			sqlFilePath = file.path;
			sqlFileName = file.name;
			sqlFileSavedContent = content;
			tabsStore.updateTab(tab.id, {
				title: file.name,
				sql: content,
				sqlFileToken: file.token,
				sqlFilePath: file.path,
				sqlFileName: file.name,
				sqlFileSavedContent: content
			});
			updateStatus(`Saved ${file.name}`, 'success');
		} catch (error: any) {
			updateStatus(error?.message || 'Could not save SQL file', 'error');
		} finally {
			sqlFileBusy = false;
		}
	}

	async function jumpToIdentifier() {
		if (!editor || !editorModel) return;
		const position = editor.getPosition();
		if (!position) return;
		const sql = editorModel.getValue();
		const identifier = getSqlIdentifierAtOffset(sql, editorModel.getOffsetAt(position));
		if (!identifier) {
			navigationNotice = {
				title: 'Select a table or column',
				detail: 'Place the caret on its SQL identifier, then choose Open object or press F12.'
			};
			return;
		}
		try {
			await ensureColumnsForTables(tab.connectionId, parseTableReferences(sql));
		} catch (error) {
			navigationNotice = {
				title: 'Could not load object metadata',
				detail: error instanceof Error ? error.message : 'Refresh the connection and try again.'
			};
			return;
		}
		const target = resolveSqlObjectTarget(
			sql,
			identifier,
			getSqlAutocompleteMetadata(tab.connectionId)
		);
		if (!target) {
			navigationNotice = {
				title: `Could not resolve “${identifier.text}”`,
				detail: 'Qualify it as schema.table or alias.column so the target is unambiguous.'
			};
			return;
		}
		navigationNotice = null;
		const targetTabID = tabsStore.newTableTab(tab.connectionId, target.schema, target.table);
		tabsStore.updateTab(targetTabID, {
			activeSubTab: 'structure',
			focusColumn: target.column,
			focusRequest: Date.now()
		});
		updateStatus(
			`Opened ${target.schema}.${target.table}${target.column ? ` · ${target.column}` : ''}`,
			'success'
		);
	}

	function selectResultSet(index: number) {
		const result = queryResultSets[index];
		if (!result) return;
		activeResultSetIndex = index;
		queryResults = result.rows || [];
		queryResultTruncated = Boolean(result.truncated);
		queryResultLimit = result.rowLimit || 0;
		resultPage = 0;
		selectedRows = [];
		selectedRowIndexes = [];
		resultView = 'grid';
		executedQuery = result.statement;
		const columnNames =
			result.columns?.length > 0
				? result.columns
				: queryResults.length > 0
					? Object.keys(queryResults[0])
					: [];
		resultColumns = columnNames.map((key) => ({
			name: key,
			data_type:
				queryResults.length > 0 && typeof queryResults[0]?.[key] === 'number' ? 'number' : 'text',
			nullable: true
		})) as database.Structure[];
	}

	function prepareQueryAction(query: string, action: 'run' | 'explain') {
		const names = extractQueryVariableNames(query);
		if (names.length === 0) {
			if (action === 'run') void executeQuery(query, false, []);
			else void executeExplain(query, []);
			return;
		}
		variableNames = names;
		pendingVariableQuery = query;
		pendingQueryAction = action;
		variableDialogOpen = true;
	}

	async function submitQueryVariables(inputs: QueryVariableInput[]) {
		const variables = inputs.map(
			(input) =>
				new database.QueryVariable({
					name: input.name,
					value: input.value,
					type: input.type
				})
		);
		variableDialogOpen = false;
		const query = pendingVariableQuery;
		const action = pendingQueryAction;
		pendingVariableQuery = '';
		pendingQueryAction = null;
		if (action === 'run') await executeQuery(query, false, variables);
		if (action === 'explain') await executeExplain(query, variables);
	}

	function closeVariableDialog() {
		if (isRunning || explainLoading) return;
		variableDialogOpen = false;
		pendingVariableQuery = '';
		pendingQueryAction = null;
	}

	async function handleExplain() {
		if (!editor) {
			updateStatus('The query editor is still loading', 'info');
			return;
		}
		if (isRunning) {
			updateStatus('Wait for the running query to finish before building a plan', 'warn');
			return;
		}
		if (explainLoading) {
			updateStatus('An explain plan is already being built', 'info');
			return;
		}
		if (transactionState !== 'idle') {
			updateStatus(
				transactionState === 'active' || transactionState === 'failed'
					? 'Commit or roll back the active transaction before using Explain'
					: 'Wait for the transaction action to finish before using Explain',
				'warn'
			);
			return;
		}
		const query = getQueryToExecute();
		if (!query.trim()) {
			updateStatus('Enter or select one statement to explain', 'warn');
			return;
		}
		prepareQueryAction(query, 'explain');
	}

	async function executeExplain(query: string, variables: database.QueryVariable[]) {
		explainLoading = true;
		explainPlan = null;
		executedQuery = query;
		resultNotice = '';
		errorMessage = '';
		errorCode = '';
		errorHint = '';
		updateStatus('Building a safe estimated query plan…', 'info');
		try {
			const response = await ExplainQuery(
				new database.QueryRequest({
					connectionId: tab.connectionId,
					query,
					variables
				})
			);
			if (response.errors?.length) {
				const serviceError = response.errors[0];
				throw {
					message: serviceError.detail,
					code: serviceError.code,
					hint: serviceError.hint
				};
			}
			explainPlan = response.data || null;
			if (!explainPlan) throw new Error('The driver returned no explain plan.');
			updateStatus(
				`${explainPlan.engine} plan ready · estimates only, query was not executed`,
				'success'
			);
			addConsoleLog(`Explain plan ready: ${explainPlan.summary}`, 'info');
		} catch (error: any) {
			errorCode = error?.code || 'QUERY_FAILED';
			errorMessage = error?.message || 'Could not build explain plan';
			errorHint = error?.hint || '';
			updateStatus(errorMessage, 'error');
		} finally {
			explainLoading = false;
		}
	}

	function startQueryTimer() {
		if (queryElapsedTimer) globalThis.clearInterval(queryElapsedTimer);
		const startedAt = Date.now();
		queryElapsedSeconds = 0;
		queryElapsedTimer = globalThis.setInterval(() => {
			queryElapsedSeconds = Math.floor((Date.now() - startedAt) / TIME.millisecondsPerSecond);
		}, UI_RUNTIME.elapsedTimerTickMs);
	}

	function stopQueryTimer() {
		if (queryElapsedTimer) {
			globalThis.clearInterval(queryElapsedTimer);
			queryElapsedTimer = null;
		}
	}

	async function handleRun() {
		if (!editor || isRunning) return;
		if (transactionState === 'failed') {
			updateStatus('Roll back the failed transaction before running another query', 'warn');
			return;
		}
		if (transactionState !== 'idle' && transactionState !== 'active') {
			updateStatus('Wait for the current transaction action to finish', 'warn');
			return;
		}

		const query = getQueryToExecute();
		if (!query) {
			updateStatus('Please enter a valid SQL query', 'warn');
			return;
		}

		// Check if query is only comments
		const strippedQuery = query
			.replace(/--.*$/gm, '') // Remove line comments
			.replace(/\/\*[\s\S]*?\*\//g, '') // Remove block comments
			.trim();

		if (!strippedQuery) {
			updateStatus('Query contains only comments', 'warn');
			return;
		}

		prepareQueryAction(query, 'run');
	}

	async function executeQuery(
		query: string,
		allowUnfilteredMutation: boolean,
		variables: database.QueryVariable[]
	) {
		if (isRunning) return;

		const attemptID = crypto.randomUUID();
		const executionTransactionID = transactionID;
		if (executionTransactionID) {
			transactionHasActivity = true;
			transactionRelockWrites ||= temporaryWritesAreUnlocked();
		}
		const ddlMayAutoCommit = Boolean(
			executionTransactionID &&
				capabilities &&
				!capabilities.transactionalDDL &&
				containsDdlStatement(query)
		);
		isRunning = true;
		queryCancelling = false;
		queryAttemptID = attemptID;
		queryCancelled = false;
		resultNotice = '';
		startQueryTimer();
		errorMessage = '';
		errorCode = '';
		errorHint = '';
		queryResults = [];
		queryResultSets = [];
		activeResultSetIndex = 0;
		explainPlan = null;
		queryResultTruncated = false;
		queryResultLimit = 0;
		resultPage = 0;
		resultColumns = [];
		selectedRows = [];
		selectedRowIndexes = [];
		executedQuery = query;
		updateStatus(
			ddlMayAutoCommit
				? 'Executing DDL · this engine may auto-commit it, so Rollback may not undo the change'
				: executionTransactionID
					? 'Executing query inside transaction…'
					: 'Executing query in auto-commit mode…',
			ddlMayAutoCommit ? 'warn' : 'info'
		);

		if (ddlMayAutoCommit) {
			addConsoleLog(
				'This database reports non-transactional DDL. Verify the object after Rollback because the engine may have committed it automatically.',
				'warn'
			);
		}
		addConsoleLog(
			`${executionTransactionID ? '[TX] ' : ''}Executing: ${query.replace(/\n/g, ' ').substring(0, 100)}${query.length > 100 ? '...' : ''}`,
			'info'
		);

		const startTime = Date.now();

		try {
			const response = await ExecuteQuery(
				new database.QueryRequest({
					connectionId: tab.connectionId,
					query,
					attemptId: attemptID,
					transactionId: executionTransactionID || undefined,
					allowUnfilteredMutation,
					variables
				})
			);

			if (response.errors?.length) {
				const serviceError = response.errors[0];
				if (
					serviceError.code === 'UNFILTERED_MUTATION_REQUIRES_CONFIRMATION' &&
					!allowUnfilteredMutation
				) {
					unsafeQueryPending = query;
					unsafeQueryVariables = variables;
					unsafeMutationDetail = serviceError.detail;
					updateStatus(serviceError.detail, 'warn');
					addConsoleLog(`Safety check: ${serviceError.detail}`, 'warn');
					return;
				}
				throw {
					message: serviceError.detail,
					code: serviceError.code,
					hint: serviceError.hint
				};
			}

			const returnedSets = response.data?.resultSets || [];
			queryResultSets =
				returnedSets.length > 0
					? returnedSets
					: [
							new database.QueryResultSet({
								index: 0,
								statement: query,
								columns: response.data?.columns || [],
								rows: response.data?.rows || [],
								truncated: Boolean(response.data?.truncated),
								rowLimit: response.data?.rowLimit || 0
							})
						];
			let preferredSet = 0;
			queryResultSets.forEach((result, index) => {
				if (result.rows?.length > 0 || result.columns?.length > 0) preferredSet = index;
			});
			selectResultSet(preferredSet);

			const executionTime = Date.now() - startTime;
			if (queryResultTruncated) {
				const limit = queryResultLimit || queryResults.length;
				updateStatus(
					`Showing the first ${limit.toLocaleString()} rows in ${executionTime}ms (result limit reached)`,
					'warn'
				);
				addConsoleLog(
					`Query returned more than ${limit.toLocaleString()} rows; only the first ${limit.toLocaleString()} are shown`,
					'warn'
				);
			} else if (queryResultSets.length > 1) {
				const totalRows = queryResultSets.reduce(
					(total, result) => total + (result.rows?.length || 0),
					0
				);
				updateStatus(
					`${queryResultSets.length} statements completed · ${totalRows.toLocaleString()} loaded rows · ${executionTime}ms`,
					'success'
				);
				addConsoleLog(
					`✓ ${queryResultSets.length} statements completed in ${executionTime}ms`,
					'info'
				);
			} else {
				updateStatus(`Query returned ${queryResults.length} rows in ${executionTime}ms`, 'info');
				addConsoleLog(`✓ Query returned ${queryResults.length} rows in ${executionTime}ms`, 'info');
			}
			addQueryToHistory(
				query,
				'success',
				queryResultSets.reduce((total, result) => total + (result.rows?.length || 0), 0),
				undefined,
				executionTime
			);
		} catch (e: any) {
			const executionTime = Date.now() - startTime;
			errorCode = e?.code || 'QUERY_FAILED';
			errorHint = e?.hint || '';
			if (errorCode === 'QUERY_CANCELLED') {
				queryCancelled = true;
				errorMessage = '';
				if (executionTransactionID) {
					transactionState = 'failed';
				}
				updateStatus(
					executionTransactionID
						? 'Query cancelled. Roll back the current transaction before continuing.'
						: 'Query cancelled',
					'info'
				);
				addConsoleLog(`Query cancelled after ${executionTime}ms`, 'warn');
				return;
			}

			errorMessage = e?.message ?? 'Query execution failed';
			if (
				executionTransactionID &&
				errorCode !== 'UNFILTERED_MUTATION_REQUIRES_CONFIRMATION' &&
				errorCode !== 'TRANSACTION_CONTROL_REQUIRES_MODE'
			) {
				transactionState = 'failed';
			}
			updateStatus(errorMessage, 'error');
			addConsoleLog(
				`✗ ${errorCode}: ${errorMessage}${errorHint ? ` (${errorHint})` : ''}`,
				'error'
			);
			addQueryToHistory(query, 'error', undefined, errorMessage, executionTime);
		} finally {
			if (queryAttemptID === attemptID) {
				queryAttemptID = '';
			}
			stopQueryTimer();
			queryCancelling = false;
			isRunning = false;
		}
	}

	async function cancelRunningQuery() {
		if (!queryAttemptID || !isRunning || queryCancelling) return;
		queryCancelling = true;
		updateStatus('Cancelling query safely…', 'info');

		try {
			const response = await CancelQuery(queryAttemptID);
			if (response.errors?.length && response.errors[0].code !== 'QUERY_NOT_RUNNING') {
				throw new Error(response.errors[0].detail);
			}
		} catch (error: any) {
			queryCancelling = false;
			updateStatus(error?.message ?? 'Failed to cancel query', 'error');
		}
	}

	async function beginTransaction() {
		if (transactionID || transactionState !== 'idle' || isRunning) return;
		const requestedID = crypto.randomUUID();
		const shouldRelockWrites = temporaryWritesAreUnlocked();
		transactionState = 'starting';
		errorMessage = '';
		errorCode = '';
		errorHint = '';
		updateStatus('Starting explicit transaction…', 'info');

		try {
			const response = await BeginTransaction(tab.connectionId, requestedID);
			if (response.errors?.length) {
				const serviceError = response.errors[0];
				throw {
					message: serviceError.detail,
					code: serviceError.code,
					hint: serviceError.hint
				};
			}
			const startedID = response.data?.id || requestedID;
			if (destroyed) {
				void RollbackTransaction(startedID)
					.catch(() => {})
					.finally(() => {
						if (shouldRelockWrites) void relockTransactionWriteAccess(true);
					});
				return;
			}
			transactionID = startedID;
			transactionState = 'active';
			transactionHasActivity = false;
			transactionRelockWrites = shouldRelockWrites;
			updateStatus('Transaction started. Changes remain pending until Commit.', 'warn');
			addConsoleLog(`Transaction ${transactionID.slice(0, 8)} started`, 'info');
		} catch (error: any) {
			transactionState = 'idle';
			transactionHasActivity = false;
			transactionRelockWrites = false;
			errorCode = error?.code || 'TRANSACTION_FAILED';
			errorMessage = error?.message || 'Failed to start transaction';
			errorHint = error?.hint || '';
			updateStatus(errorMessage, 'error');
		}
	}

	async function commitTransaction() {
		if (!transactionID || transactionState !== 'active' || isRunning) return;
		const finishingID = transactionID;
		const hadActivity = transactionHasActivity;
		const shouldRelockWrites = transactionRelockWrites;
		let committed = false;
		transactionState = 'committing';
		updateStatus('Committing transaction…', 'info');

		try {
			const response = await CommitTransaction(finishingID);
			if (response.errors?.length) {
				const serviceError = response.errors[0];
				throw {
					message: serviceError.detail,
					code: serviceError.code,
					hint: serviceError.hint
				};
			}
			committed = true;
			errorMessage = '';
			errorCode = '';
			errorHint = '';
		} catch (error: any) {
			errorCode = error?.code || 'TRANSACTION_FAILED';
			errorMessage = error?.message || 'Failed to commit transaction';
			errorHint = error?.hint || '';
			updateStatus(errorMessage, 'error');
		} finally {
			transactionID = '';
			transactionHasActivity = false;
			transactionRelockWrites = false;
		}

		let relocked: boolean | null = null;
		try {
			if (hadActivity) invalidateConnectionViews();
			relocked = await relockTransactionWriteAccess(shouldRelockWrites);
		} finally {
			transactionState = 'idle';
		}
		if (committed) {
			const relockMessage =
				relocked === true
					? ' · writes relocked'
					: relocked === false
						? ' · write guard needs attention'
						: '';
			updateStatus(
				`Transaction committed${hadActivity ? ' · database views refreshed' : ''}${relockMessage}`,
				relocked === false ? 'warn' : 'success'
			);
			addConsoleLog(`Transaction ${finishingID.slice(0, 8)} committed`, 'success');
		}
	}

	async function rollbackTransaction() {
		if (!transactionID || isRunning) return;
		const finishingID = transactionID;
		const hadActivity = transactionHasActivity;
		const shouldRelockWrites = transactionRelockWrites;
		let rolledBack = false;
		transactionState = 'rolling_back';
		updateStatus('Rolling back transaction…', 'info');

		try {
			const response = await RollbackTransaction(finishingID);
			if (response.errors?.length && response.errors[0].code !== 'TRANSACTION_NOT_FOUND') {
				const serviceError = response.errors[0];
				throw {
					message: serviceError.detail,
					code: serviceError.code,
					hint: serviceError.hint
				};
			}
			rolledBack = true;
			errorMessage = '';
			errorCode = '';
			errorHint = '';
		} catch (error: any) {
			errorCode = error?.code || 'TRANSACTION_FAILED';
			errorMessage = error?.message || 'Failed to roll back transaction';
			errorHint = error?.hint || '';
			updateStatus(errorMessage, 'error');
		} finally {
			transactionID = '';
			transactionHasActivity = false;
			transactionRelockWrites = false;
		}

		let relocked: boolean | null = null;
		try {
			if (hadActivity) {
				discardTransactionOutput();
				invalidateConnectionViews();
			}
			relocked = await relockTransactionWriteAccess(shouldRelockWrites);
		} finally {
			transactionState = 'idle';
		}
		if (rolledBack) {
			const relockMessage =
				relocked === true
					? ' · writes relocked'
					: relocked === false
						? ' · write guard needs attention'
						: '';
			updateStatus(
				`Transaction rolled back${hadActivity ? ' · transaction results cleared' : ''}${relockMessage}`,
				relocked === false ? 'warn' : 'success'
			);
			addConsoleLog(`Transaction ${finishingID.slice(0, 8)} rolled back`, 'warn');
		}
	}

	function cancelUnsafeMutation() {
		unsafeQueryPending = '';
		unsafeQueryVariables = [];
		unsafeMutationDetail = '';
		updateStatus('Unfiltered mutation was not executed', 'info');
	}

	function confirmUnsafeMutation() {
		const query = unsafeQueryPending;
		const variables = unsafeQueryVariables;
		unsafeQueryPending = '';
		unsafeQueryVariables = [];
		unsafeMutationDetail = '';
		if (query) void executeQuery(query, true, variables);
	}

	function openExportDialog(preferredScope?: 'selected') {
		exportInitialScope =
			preferredScope === 'selected' && selectedRows.length > 0 ? 'selected' : 'loaded';
		exportDialogOpen = true;
	}

	function handleExportSelection(rows: Record<string, any>[], indexes: number[]) {
		selectedRows = rows;
		selectedRowIndexes = indexes;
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
		if (queryResults.length === 0 || exporting) return;

		const rows = settings.scope === 'selected' ? selectedRows : queryResults;
		const expectedRows =
			settings.scope === 'selected' ? selectedRowIndexes.length : queryResults.length;
		if (expectedRows === 0) {
			updateStatus('Select at least one query row to export', 'warn');
			return;
		}

		exporting = true;
		exportCancelling = false;
		const extension = getExportExtension(settings.format);
		const jobID = crypto.randomUUID();
		beginExportProgress(jobID, expectedRows);
		const request = new database.RowsExportRequest({
			columns: resultColumns.map((column) => column.name),
			rows,
			jobId: jobID,
			expectedRows,
			suggestedName:
				settings.scope === 'selected'
					? `query-results-selected.${extension}`
					: `query-results.${extension}`,
			options: new database.ExportOptions(buildExportOptions(settings))
		});

		try {
			updateStatus(
				`Exporting ${expectedRows.toLocaleString()} ${
					settings.scope === 'selected' ? 'selected' : 'loaded'
				} query rows as ${settings.format.toUpperCase()}…`,
				'info'
			);
			const response = await ExportQueryResults(request);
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
			updateStatus(error?.message ?? 'Failed to export query results', 'error');
		} finally {
			exporting = false;
			finishExportProgress();
		}
	}

	function loadQueryFromHistory(item: QueryHistoryItem) {
		if (editor) {
			editor.setValue(item.query);
			showHistory = false;
		}
	}

	function loadSavedQuery(query: SavedQuery) {
		editor?.setValue(query.query);
		tabsStore.updateTab(tab.id, {
			title: query.name,
			sql: query.query,
			savedQueryId: query.id
		});
		savedQueriesOpen = false;
		updateStatus(`Loaded named query “${query.name}”`, 'info');
	}

	function handleNamedQuerySaved(query: SavedQuery) {
		tabsStore.updateTab(tab.id, {
			title: query.name,
			savedQueryId: query.id,
			sql: editor?.getValue() || query.query
		});
		updateStatus(`Saved named query “${query.name}”`, 'success');
	}

	function formatTimestamp(date: Date): string {
		const now = new Date();
		const diff = now.getTime() - date.getTime();
		const mins = Math.floor(diff / 60000);
		if (mins < 1) return 'just now';
		if (mins < 60) return `${mins}m ago`;
		const hours = Math.floor(mins / 60);
		if (hours < 24) return `${hours}h ago`;
		return date.toLocaleDateString();
	}
</script>

<svelte:window
	onkeydown={(event) => {
		if (event.key === 'Escape' && unsafeQueryPending) cancelUnsafeMutation();
		if (tabsStore.activeTab?.id !== tab.id || !(event.metaKey || event.ctrlKey)) return;
		if (event.key.toLowerCase() === 's') {
			event.preventDefault();
			void saveSQLWorkspaceFile(event.shiftKey);
		} else if (event.key.toLowerCase() === 'o') {
			event.preventDefault();
			void openSQLWorkspaceFile();
		}
	}}
/>

<div
	class="query-editor-shell relative flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--surface-raised)] p-3"
>
	<!-- Toolbar -->
	<div class="query-editor-toolbar mb-2 flex min-h-9 shrink-0 items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-2">
			<Play class="text-primary h-3.5 w-3.5 shrink-0" fill="currentColor" />
			<div class="min-w-0">
				<h3 class="text-[12px] font-semibold">
					{connectionStore.activeConnection?.driver === 'redis'
						? 'Redis console'
						: connectionStore.activeConnection?.driver === 'mongodb'
							? 'MongoDB console'
							: connectionStore.activeConnection?.driver === 'dynamodb'
								? 'PartiQL console'
								: 'SQL editor'}
				</h3>
				<p
					class="truncate text-[11px] {autocompleteMetadata.error
						? 'text-danger-foreground'
						: 'text-muted-foreground'}"
					title={autocompleteMetadata.error ||
						(connectionStore.activeConnection?.driver === 'redis'
							? 'Run Redis commands line by line'
							: connectionStore.activeConnection?.driver === 'mongodb'
								? 'Run MongoDB find, aggregate, or JSON commands'
								: connectionStore.activeConnection?.driver === 'dynamodb'
									? 'Run AWS DynamoDB PartiQL queries'
									: 'Schema-aware SQL autocomplete')}
				>
					{#if connectionStore.activeConnection?.driver === 'redis'}
						Redis · Run commands line by line (PING, INFO, GET key, HGETALL, SCAN 0)
					{:else if connectionStore.activeConnection?.driver === 'mongodb'}
						MongoDB · db.&lt;collection&gt;.find(&#123;&#125;).limit(25), aggregate([...]), or JSON
						command
					{:else if connectionStore.activeConnection?.driver === 'dynamodb'}
						DynamoDB · Run PartiQL statements (SELECT * FROM "table")
					{:else if autocompleteRefreshing || autocompleteMetadata.isLoading}
						Refreshing autocomplete metadata…
					{:else if autocompleteMetadata.error}
						Autocomplete unavailable · focus editor to retry
					{:else}
						{autocompleteMetadata.engine} · {autocompleteMetadata.tables.length} tables indexed · Ctrl+Space
						for suggestions
					{/if}
				</p>
			</div>
		</div>
		<div class="query-editor-actions flex shrink-0 items-center gap-1">
			<button
				class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
				onclick={clearEditor}
				title={`Clear the ${consoleProfile.consoleLabel.toLowerCase()}. Undo with Ctrl/Cmd+Z.`}
				aria-label={`Clear ${consoleProfile.consoleLabel.toLowerCase()}`}
			>
				<Eraser class="h-3.5 w-3.5" />
				{consoleProfile.isNoSQL ? 'Clear' : 'Clear SQL'}
			</button>
			<button
				class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
				onclick={() => (showHistory = !showHistory)}
			>
				<History class="h-3.5 w-3.5" />
				History
			</button>
			<button
				class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
				onclick={() => (savedQueriesOpen = true)}
				title={consoleProfile.isNoSQL
					? 'Save or open a command snippet'
					: 'Save or open a named query'}
			>
				<Bookmark class="h-3.5 w-3.5" />
				Saved
			</button>
			{#if !consoleProfile.isNoSQL}
				<span class="bg-border mx-0.5 h-4 w-px"></span>
				<button
					class="rt-toolbar-button h-7 w-7 cursor-pointer"
					onclick={() => void openSQLWorkspaceFile()}
					disabled={sqlFileBusy}
					title="Open SQL file (Ctrl+O)"
					aria-label="Open SQL file"
				>
					<FolderOpen class="h-3.5 w-3.5" />
				</button>
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
					onclick={(event) => void saveSQLWorkspaceFile(event.shiftKey)}
					disabled={sqlFileBusy}
					title="Save SQL file (Ctrl+S). Shift-click for Save As."
				>
					{#if sqlFileBusy}
						<Loader2 class="h-3.5 w-3.5 animate-spin" />
					{:else}
						<Save class="h-3.5 w-3.5" />
					{/if}
					<span class="max-w-28 truncate">
						{sqlFileName ? `${sqlFileName}${sqlFileDirty ? ' •' : ''}` : 'Save file'}
					</span>
				</button>
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
					onclick={formatEditor}
					title="Format SQL (Shift+Alt+F)"
					aria-label="Format SQL"
				>
					<WandSparkles class="h-3.5 w-3.5" />
					Format
				</button>
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
					onclick={() => void jumpToIdentifier()}
					title="Open the table or column under the caret (F12)"
					aria-label="Open database object under the caret"
				>
					<LocateFixed class="h-3.5 w-3.5" />
					Open object
				</button>
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium"
					onclick={() => (toolingSettingsOpen = true)}
					title="Manual formatter preferences and live lint rules"
					aria-label={`Format and lint settings${lintIssues.length ? `, ${lintIssues.length} issues` : ''}`}
				>
					<Settings2 class="h-3.5 w-3.5" />
					Format & lint
					{#if lintIssues.length}
						<span
							class="border-warning-border bg-warning-soft text-warning-foreground inline-flex min-w-4 items-center justify-center rounded border px-1 text-[11px] font-semibold tabular-nums"
							>{lintIssues.length}</span
						>
					{/if}
				</button>
				<span class="bg-border mx-0.5 h-4 w-px"></span>

				{#if transactionID}
					<span
						class="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-[11px] font-semibold {transactionState ===
						'failed'
							? 'border-danger-border bg-danger-soft text-danger-foreground'
							: 'border-warning-border bg-warning-soft text-warning-foreground'}"
						title={`Transaction ${transactionID}`}
					>
						{#if transactionState === 'committing' || transactionState === 'rolling_back'}
							<Loader2 class="h-3 w-3 animate-spin" />
						{:else}
							<CircleDot class="h-3 w-3" />
						{/if}
						{#if transactionState === 'failed'}
							TX failed
						{:else if transactionState === 'committing'}
							Committing
						{:else if transactionState === 'rolling_back'}
							Rolling back
						{:else}
							TX active
						{/if}
					</span>
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium disabled:pointer-events-none disabled:opacity-35"
						onclick={commitTransaction}
						disabled={isRunning || transactionState !== 'active'}
						title={transactionState === 'failed'
							? 'A failed transaction must be rolled back'
							: 'Commit all pending changes'}
					>
						<CheckCheck class="h-3.5 w-3.5" />
						Commit
					</button>
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium disabled:pointer-events-none disabled:opacity-35"
						onclick={rollbackTransaction}
						disabled={isRunning ||
							transactionState === 'committing' ||
							transactionState === 'rolling_back'}
						title="Discard all pending changes"
					>
						<Undo2 class="h-3.5 w-3.5" />
						Rollback
					</button>
				{:else}
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium disabled:pointer-events-none disabled:opacity-35"
						onclick={beginTransaction}
						disabled={isRunning || transactionState !== 'idle'}
						title="Start an explicit transaction for this query tab"
					>
						{#if transactionState === 'starting'}
							<Loader2 class="h-3.5 w-3.5 animate-spin" />
							Starting
						{:else}
							<CircleDot class="h-3.5 w-3.5" />
							Begin
						{/if}
					</button>
				{/if}

				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2 text-[11px] font-medium disabled:pointer-events-none disabled:opacity-45"
					onclick={() => void handleExplain()}
					disabled={isRunning || explainLoading}
					title={transactionState === 'idle'
						? 'Build an estimated explain plan without executing the query'
						: 'Commit or roll back the current transaction before using Explain'}
				>
					{#if explainLoading}
						<Loader2 class="h-3.5 w-3.5 animate-spin" />
					{:else}
						<ChartNoAxesCombined class="h-3.5 w-3.5" />
					{/if}
					{explainLoading ? 'Explaining…' : 'Explain'}
				</button>
			{/if}

			{#if isRunning}
				<button
					class="border-danger-border bg-danger-soft text-danger-foreground hover:bg-danger-soft inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[12px] font-semibold transition-colors disabled:cursor-wait disabled:opacity-60"
					onclick={cancelRunningQuery}
					disabled={queryCancelling}
					title="Cancel the running query"
				>
					{#if queryCancelling}
						<Loader2 class="h-3.5 w-3.5 animate-spin" />
						Cancelling…
					{:else}
						<Square class="h-3 w-3" fill="currentColor" />
						Cancel <span class="font-mono text-[11px] opacity-80">{queryElapsedSeconds}s</span>
					{/if}
				</button>
			{:else}
				<button
					class="rt-primary-button inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold disabled:pointer-events-none disabled:opacity-50"
					onclick={handleRun}
					disabled={transactionState !== 'idle' && transactionState !== 'active'}
					title={transactionState === 'failed'
						? 'Roll back the failed transaction before running another query'
						: 'Run selected or current statement'}
				>
					<Play class="h-3 w-3" fill="currentColor" />
					Run <span class="text-primary-foreground/75 text-[11px]">Ctrl+↵</span>
				</button>
			{/if}
		</div>
	</div>

	{#if navigationNotice}
		<div
			class="border-warning-border bg-warning-soft text-warning-foreground mb-2 flex shrink-0 items-center gap-2 rounded-md border px-3 py-2"
			role="status"
			aria-live="polite"
		>
			<LocateFixed class="h-3.5 w-3.5 shrink-0" />
			<div class="min-w-0 flex-1 text-[12px]">
				<span class="font-semibold">{navigationNotice.title}</span>
				<span class="ml-1 opacity-90">{navigationNotice.detail}</span>
			</div>
			<button
				type="button"
				class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md hover:bg-[var(--surface-hover)]"
				onclick={() => (navigationNotice = null)}
				aria-label="Dismiss object navigation message"
			>
				<X class="h-3.5 w-3.5" />
			</button>
		</div>
	{/if}

	<!-- History Panel (slide-out) -->
	{#if showHistory}
		<div class="mb-2 max-h-52 overflow-auto rounded-md border bg-[var(--surface-raised)] p-2">
			<div class="mb-2 flex items-center justify-between px-1">
				<span class="text-[12px] font-semibold">Query history</span>
				<div class="flex items-center gap-1">
					{#if getQueryHistory().length > 0}
						<button
							class="hover:bg-danger-soft hover:text-danger-foreground rounded p-1 text-xs transition-colors"
							onclick={clearQueryHistory}
							title="Clear all history"
						>
							<Trash2 class="h-3.5 w-3.5" />
						</button>
					{/if}
					<button
						class="hover:bg-accent rounded p-1 transition-colors"
						onclick={() => (showHistory = false)}
					>
						<X class="h-3.5 w-3.5" />
					</button>
				</div>
			</div>
			{#if getQueryHistory().length === 0}
				<div class="text-muted-foreground py-4 text-center text-[12px]">No query history yet</div>
			{:else}
				<div class="space-y-1">
					{#each getQueryHistory() as item (item.id)}
						<div
							class="hover:bg-accent group flex w-full items-start gap-1 rounded-md p-1 transition-colors"
						>
							<button
								type="button"
								class="flex min-w-0 flex-1 cursor-pointer items-start gap-2 rounded p-1 text-left"
								onclick={() => loadQueryFromHistory(item)}
							>
								<div class="min-w-0 flex-1">
									<div class="flex items-center gap-1.5">
										<span
											class="shrink-0 rounded px-1 py-0.5 font-mono text-[10px] leading-none font-semibold {item.status ===
											'success'
												? 'bg-success-soft text-success-foreground'
												: 'bg-danger-soft text-danger-foreground'}"
										>
											{item.status === 'success' ? 'OK' : 'ERR'}
										</span>
										<span class="min-w-0 truncate font-mono text-[12px]">
											{item.query.substring(0, 80)}{item.query.length > 80 ? '...' : ''}
										</span>
									</div>
									<div class="text-muted-foreground mt-0.5 flex items-center gap-2 text-[11px]">
										<span class="flex items-center gap-1">
											<Clock class="h-3 w-3" aria-hidden="true" />
											{formatTimestamp(item.timestamp)}
										</span>
										{#if item.rowCount !== undefined}
											<span class="tabular-nums">{item.rowCount} rows</span>
										{/if}
										{#if item.executionTime !== undefined}
											<span class="tabular-nums">{item.executionTime}ms</span>
										{/if}
									</div>
								</div>
							</button>
							<button
								type="button"
								class="hover:bg-danger-soft hover:text-danger-foreground mt-1 shrink-0 cursor-pointer rounded p-1 opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
								onclick={() => deleteQueryHistoryItem(item.id)}
								title="Delete query history entry"
								aria-label="Delete query history entry"
							>
								<Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
							</button>
						</div>
					{/each}
				</div>
			{/if}
		</div>
	{/if}

	<!-- Editor -->
	<div class="h-52 flex-shrink-0 overflow-hidden rounded-md border bg-[var(--code-bg)]">
		<div bind:this={editorContainer} class="h-full w-full"></div>
	</div>

	<!-- Results -->
	<div class="mt-3 flex min-h-0 flex-1 flex-col">
		<div class="mb-2 flex h-7 items-center justify-between">
			<h4 class="flex items-center gap-1.5 text-[12px] font-semibold">
				{explainPlan ? 'Explain plan' : 'Results'}
				{#if !explainPlan && queryResults.length > 0}
					<span
						class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums"
						>{queryResults.length.toLocaleString()}{queryResultTruncated ? '+' : ''} rows</span
					>
					{#if queryResultTruncated}
						<span
							class="border-warning-border bg-warning-soft text-warning-foreground rounded border px-1.5 py-0.5 text-[11px] font-semibold"
							title={`${APPLICATION.name} caps interactive query results to keep the workspace responsive`}
						>
							Limited to {queryResultLimit.toLocaleString()}
						</span>
					{/if}
				{/if}
			</h4>
			<div class="flex min-w-0 items-center gap-2">
				{#if !explainPlan && queryResults.length > 0}
					<div class="flex h-7 items-center rounded-md border bg-[var(--surface-sunken)] p-0.5">
						<button
							type="button"
							class="flex h-6 items-center gap-1.5 rounded px-2 text-[11px] font-medium {resultView ===
							'grid'
								? 'text-foreground bg-[var(--surface-raised)] font-semibold'
								: 'text-muted-foreground hover:text-foreground'}"
							onclick={() => (resultView = 'grid')}
						>
							<Table2 class="h-3.5 w-3.5" />
							Grid
						</button>
						<button
							type="button"
							class="flex h-6 items-center gap-1.5 rounded px-2 text-[11px] font-medium {resultView ===
							'chart'
								? 'text-foreground bg-[var(--surface-raised)] font-semibold'
								: 'text-muted-foreground hover:text-foreground'}"
							onclick={() => (resultView = 'chart')}
						>
							<BarChart3 class="h-3.5 w-3.5" />
							Chart
						</button>
					</div>
				{/if}
				{#if executedQuery && !errorMessage}
					<span class="text-muted-foreground max-w-64 truncate font-mono text-[11px]">
						{executedQuery.split('\n')[0]}…
					</span>
				{/if}
			</div>
		</div>

		{#if !explainPlan && queryResultSets.length > 1}
			<nav
				class="mb-2 flex shrink-0 items-center gap-1 overflow-x-auto rounded-md border bg-[var(--surface-sunken)] p-1"
				aria-label="Query result sets"
			>
				{#each queryResultSets as result, index (`${result.index}-${index}`)}
					<button
						type="button"
						class="flex h-7 min-w-28 shrink-0 cursor-pointer items-center gap-1.5 rounded px-2.5 text-left text-[11px] transition-colors {activeResultSetIndex ===
						index
							? 'text-foreground bg-[var(--surface-raised)] font-semibold'
							: 'text-muted-foreground hover:text-foreground'}"
						onclick={() => selectResultSet(index)}
						title={result.statement}
					>
						<span
							class="bg-muted flex h-4 min-w-4 items-center justify-center rounded px-1 font-mono font-semibold"
						>
							{index + 1}
						</span>
						<span class="max-w-32 truncate font-mono">
							{result.statement.trim().split(/\s+/).slice(0, 3).join(' ')}
						</span>
						<span class="ml-auto font-mono tabular-nums">{result.rows?.length || 0}</span>
					</button>
				{/each}
			</nav>
		{/if}

		{#if errorMessage}
			<div
				class="border-danger-border bg-danger-soft text-danger-foreground flex items-start gap-2.5 rounded-md border p-3.5"
			>
				<TriangleAlert class="mt-0.5 h-4 w-4 shrink-0" />
				<div class="min-w-0">
					<div class="flex flex-wrap items-center gap-2">
						<strong class="text-[13px]">{errorMessage}</strong>
						{#if errorCode}
							<span
								class="border-danger-border bg-danger-soft rounded border px-1.5 py-0.5 font-mono text-[11px] font-semibold"
								>{errorCode}</span
							>
						{/if}
					</div>
					{#if errorHint}
						<p class="mt-1 text-[12px] leading-relaxed opacity-90">{errorHint}</p>
					{/if}
					{#if transactionState === 'failed'}
						<p class="mt-1.5 text-[12px] font-semibold">
							This transaction cannot continue. Roll it back before running another query.
						</p>
					{/if}
				</div>
			</div>
		{:else if explainPlan}
			<ExplainPlanViewer plan={explainPlan} />
		{:else if queryResults.length > 0}
			<div class="flex min-h-0 flex-1 flex-col gap-2 overflow-hidden">
				{#if queryResultTruncated}
					<div
						class="border-warning-border bg-warning-soft text-warning-foreground flex shrink-0 items-start gap-2 rounded-md border px-3 py-2 text-[12px]"
					>
						<TriangleAlert class="mt-0.5 h-3.5 w-3.5 shrink-0" />
						<span>
							Showing the first {queryResultLimit.toLocaleString()} rows. Add a smaller
							<code class="font-mono font-semibold">LIMIT</code> to the query for faster, deterministic
							exploration. Interactive results remain capped even if the SQL asks for more rows.
						</span>
					</div>
				{/if}
				<div class="min-h-0 flex-1 overflow-hidden rounded-md border">
					{#if resultView === 'chart'}
						<QueryResultChart data={queryResults} columns={resultColumns} />
					{:else}
						<DataGrid
							tabId={tab.id}
							columns={resultColumns}
							data={visibleQueryResults}
							totalRows={queryResults.length}
							currentPage={resultPage}
							pageSize={QUERY_RESULT_PAGE_SIZE}
							onPageChange={(page) => (resultPage = page)}
							onExport={openExportDialog}
							onSelectionChange={handleExportSelection}
							{exporting}
							gridTitle="Query results"
							detailTitle="Query result"
							readonly={true}
						/>
					{/if}
				</div>
			</div>
		{:else}
			<div
				class="text-muted-foreground flex h-32 items-center justify-center rounded-md border border-dashed bg-[var(--surface-raised)] text-[12px]"
			>
				<div class="flex flex-col items-center gap-2">
					{#if isRunning}
						<Loader2 class="h-4 w-4 animate-spin opacity-60" />
						<span>Query is running · {queryElapsedSeconds}s</span>
					{:else if queryCancelled}
						<Square class="h-4 w-4 opacity-60" />
						<span>Query cancelled after {queryElapsedSeconds}s</span>
					{:else if resultNotice}
						<Undo2 class="h-4 w-4 opacity-60" />
						<span class="max-w-md text-center">{resultNotice}</span>
					{:else}
						<Play class="h-4 w-4 opacity-60" />
						<span
							>{executedQuery ? 'Query completed with no rows' : 'Run a query to see results'}</span
						>
					{/if}
				</div>
			</div>
		{/if}
	</div>
</div>

{#if unsafeQueryPending}
	<div class="fixed inset-0 z-[90] flex items-center justify-center p-6">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={cancelUnsafeMutation}
			aria-label="Cancel unfiltered mutation"
		></button>
		<div
			use:focusTrap
			class="rt-popover relative w-full max-w-md rounded-lg p-4"
			role="dialog"
			aria-modal="true"
			aria-labelledby="unsafe-mutation-title"
		>
			<div class="flex items-start gap-3">
				<TriangleAlert class="text-danger-foreground mt-0.5 h-5 w-5 shrink-0" />
				<div class="min-w-0">
					<h3 id="unsafe-mutation-title" class="text-[14px] font-bold">Run unfiltered mutation?</h3>
					<p class="text-muted-foreground mt-1 text-[12px] leading-relaxed">
						{unsafeMutationDetail}
					</p>
				</div>
			</div>

			<pre
				class="bg-muted/60 mt-3 max-h-32 overflow-auto rounded-md border p-3 font-mono text-[12px] leading-relaxed whitespace-pre-wrap"><code
					>{unsafeQueryPending}</code
				></pre>

			<div
				class="border-warning-border bg-warning-soft text-warning-foreground mt-3 rounded-md border px-3 py-2 text-[12px] leading-relaxed"
			>
				{#if transactionID}
					The statement will run inside the active transaction. You can inspect the result and roll
					it back before committing.
				{:else}
					Auto-commit is active, so affected rows cannot be restored by {APPLICATION.name} after this
					statement succeeds.
				{/if}
			</div>

			<div class="mt-4 flex justify-end gap-2">
				<button
					type="button"
					class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
					onclick={cancelUnsafeMutation}
				>
					Cancel
				</button>
				<button
					type="button"
					class="bg-danger text-on-solid hover:bg-danger/90 inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold transition-colors"
					onclick={confirmUnsafeMutation}
				>
					<TriangleAlert class="h-3.5 w-3.5" />
					Run anyway
				</button>
			</div>
		</div>
	</div>
{/if}

<ExportDialog
	open={exportDialogOpen}
	source="query"
	pageRows={visibleQueryResults.length}
	totalRows={queryResults.length}
	selectedRows={selectedRows.length}
	initialScope={exportInitialScope}
	truncated={queryResultTruncated}
	{exporting}
	cancelling={exportCancelling}
	progress={exportProgress}
	onClose={() => (exportDialogOpen = false)}
	onCancelExport={cancelRunningExport}
	onExport={handleExport}
/>

<QueryVariablesDialog
	open={variableDialogOpen}
	names={variableNames}
	busy={isRunning || explainLoading}
	actionLabel={pendingQueryAction === 'explain' ? 'Explain query' : 'Run query'}
	onClose={closeVariableDialog}
	onSubmit={submitQueryVariables}
/>

<QueryToolingSettings
	open={toolingSettingsOpen}
	issues={lintIssues}
	onClose={() => (toolingSettingsOpen = false)}
	onChanged={scheduleLint}
	onFormat={formatEditor}
	onSelectIssue={selectLintIssue}
/>

<SavedQueriesDrawer
	open={savedQueriesOpen}
	currentSql={tab.sql || ''}
	engine={autocompleteMetadata.dialect}
	savedQueryId={tab.savedQueryId}
	onClose={() => (savedQueriesOpen = false)}
	onLoad={loadSavedQuery}
	onSaved={handleNamedQuerySaved}
/>

<style>
	.query-editor-shell {
		container-type: inline-size;
	}

	@container (max-width: 1040px) {
		.query-editor-toolbar {
			align-items: stretch;
			flex-direction: column;
			gap: 0.5rem;
		}

		.query-editor-actions {
			flex-wrap: wrap;
			justify-content: flex-start;
			width: 100%;
		}
	}
</style>
