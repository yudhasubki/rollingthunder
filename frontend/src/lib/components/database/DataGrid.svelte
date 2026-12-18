<script lang="ts">
	import type { SortingState } from '@tanstack/table-core';
	import {
		stageDataUpdate,
		stageDataDelete,
		stageDataInsert,
		updateStagedInsert,
		getStagedChanges
	} from '$lib/stores/staged.svelte';
	import {
		Plus,
		Trash2,
		Copy,
		ArrowUp,
		ArrowDown,
		ArrowUpDown,
		ChevronLeft,
		ChevronRight,
		ChevronDown,
		Filter,
		Loader2,
		PanelRightOpen,
		Rows3,
		X,
		Download,
		Columns3,
		RefreshCw,
		Code2,
		Table2,
		ListFilter,
		KeyRound,
		Link2
	} from 'lucide-svelte';
	import { database } from '$lib/bindings/models';
	import DataCellValue from '$lib/components/database/DataCellValue.svelte';
	import RowDetailDrawer from '$lib/components/database/RowDetailDrawer.svelte';
	import { getContextMenuPosition } from '$lib/utils/contextMenu';
	import { getColumnTypeLabel, getDefaultColumnWidth } from '$lib/table/cells';
	import { getForeignRelation } from '$lib/table/relations';
	import { getNextSortingState } from '$lib/table/sorting';
	import { getRowIdentity, STAGED_CHANGED_COLUMNS } from '$lib/table/changes';
	import {
		formatRowsAsInsertSQL,
		formatRowsAsMarkdown,
		formatRowsAsTsv,
		formatValuesAsSqlInClause
	} from '$lib/table/clipboard';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { updateStatus } from '$lib/stores/status.svelte';
	import { portal } from '$lib/actions/portal';

	interface Props {
		tabId: string;
		columns: database.Structure[];
		data: Record<string, any>[];
		totalRows: number;
		currentPage: number;
		pageSize: number;
		onPageChange: (page: number) => void;
		onPageSizeChange?: (pageSize: number) => void;
		defaultSchema?: string;
		onOpenReference?: (column: database.Structure, value: any) => void;
		sorting?: SortingState;
		onSortingChange?: (sorting: SortingState) => void;
		onRefresh?: () => void;
		onAddFilter?: () => void;
		onExport?: (preferredScope?: 'selected') => void;
		onSelectionChange?: (rows: Record<string, any>[], indexes: number[]) => void;
		exporting?: boolean;
		detailTitle?: string;
		gridTitle?: string;
		readonly?: boolean;
		loading?: boolean;
		loadingTitle?: string;
		loadingDescription?: string;
		hideFooter?: boolean;
	}

	let {
		tabId,
		columns,
		data,
		totalRows,
		currentPage,
		pageSize,
		onPageChange,
		onPageSizeChange,
		defaultSchema = '',
		onOpenReference,
		sorting = [],
		onSortingChange,
		onRefresh,
		onAddFilter,
		onExport,
		onSelectionChange,
		exporting = false,
		detailTitle = 'Table row',
		gridTitle = 'Data rows',
		readonly = false,
		loading = false,
		loadingTitle = 'Loading table data',
		loadingDescription = 'Waiting for the database…',
		hideFooter = false
	}: Props = $props();

	const stagedChanges = $derived(getStagedChanges(tabId));
	const primaryKeyColumns = $derived(
		columns.filter((column) => column.is_primary).map((column) => column.name)
	);
	const stagedChangeCount = $derived(
		stagedChanges.data.added.length +
			stagedChanges.data.updated.length +
			stagedChanges.data.deleted.length
	);

	// Track menu position for manual positioning
	let menuPosition = $state({ x: 0, y: 0 });
	let contextMenuOpen = $state(false);

	// Track which row is being right-clicked
	let contextRow = $state<Record<string, any> | null>(null);
	let contextRowIndex = $state<number | null>(null);
	let detailOpen = $state(false);
	let detailRow = $state<Record<string, any> | null>(null);
	let detailRowIndex = $state<number | null>(null);
	let detailTrigger: HTMLElement | null = null;

	let limitOpen = $state(false);
	let limitTriggerEl = $state<HTMLButtonElement | null>(null);
	let limitMenuPos = $state({ top: 0, right: 0 });

	function toggleLimitMenu() {
		if (limitOpen) {
			limitOpen = false;
			return;
		}
		if (limitTriggerEl) {
			const rect = limitTriggerEl.getBoundingClientRect();
			limitMenuPos = {
				top: rect.bottom + 6,
				right: Math.max(8, window.innerWidth - rect.right)
			};
		}
		limitOpen = true;
	}

	// Merge staged values into the current page so the grid previews what will
	// actually be reviewed and applied. Short-circuit in O(1) when nothing is staged.
	const displayData = $derived.by(() => {
		if (stagedChangeCount === 0) return data;
		return [
			...stagedChanges.data.added.filter((row: any) => row._isNew),
			...data.map((row) => {
				const identity = getRowIdentity(row, primaryKeyColumns);
				return (
					stagedChanges.data.updated.find(
						(candidate) =>
							identity !== null && getRowIdentity(candidate, primaryKeyColumns) === identity
					) ?? row
				);
			})
		];
	});

	// Editing state
	let editingCell = $state<{ rowIndex: number; colName: string } | null>(null);
	let editValue = $state<string>('');
	let selectedRowIndex = $state<number | null>(null);
	let exportSelectedRowIndexes = $state<number[]>([]);
	let selectAllCheckbox = $state<HTMLInputElement | null>(null);
	let previousData = data;
	let columnWidths = $state<Record<string, number>>({});
	let resizingColumn = $state<string | null>(null);
	let resizeStartX = 0;
	let resizeStartWidth = 0;
	let resizePointerId: number | null = null;
	let hiddenColumns = $state<Set<string>>(new Set());
	let columnMenuOpen = $state(false);
	let gridSurface = $state<HTMLDivElement | null>(null);
	let selectingCells = false;
	let selectionAnchor = $state<{ row: number; column: number } | null>(null);
	let selectionFocus = $state<{ row: number; column: number } | null>(null);

	// Virtual row windowing for smooth 60fps scrolling on large pages (LIMIT 250/500)
	const ROW_HEIGHT = 36;
	const VIRTUAL_OVERSCAN = 10;
	let scrollTop = $state(0);
	let viewportHeight = $state(640);
	let scrollRafId: number | null = null;
	let resizeRafId: number | null = null;
	let pendingResize: { column: database.Structure; width: number } | null = null;
	let selectionRafId: number | null = null;
	let pendingSelection: { row: number; column: number } | null = null;

	const exportSelectedRowSet = $derived(new Set(exportSelectedRowIndexes));
	const virtualRange = $derived.by(() => {
		const total = displayData.length;
		if (total <= 60) {
			return { start: 0, end: total, topPadding: 0, bottomPadding: 0 };
		}
		const visibleCount = Math.max(1, Math.ceil(viewportHeight / ROW_HEIGHT));
		const start = Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - VIRTUAL_OVERSCAN);
		const end = Math.min(total, start + visibleCount + VIRTUAL_OVERSCAN * 2);
		return {
			start,
			end,
			topPadding: start * ROW_HEIGHT,
			bottomPadding: Math.max(0, (total - end) * ROW_HEIGHT)
		};
	});
	const visibleRows = $derived(displayData.slice(virtualRange.start, virtualRange.end));

	function handleGridScroll() {
		if (!gridSurface || scrollRafId !== null) return;
		scrollRafId = requestAnimationFrame(() => {
			scrollRafId = null;
			if (gridSurface) {
				scrollTop = gridSurface.scrollTop;
			}
		});
	}

	function ensureRowVisible(rowIndex: number) {
		if (!gridSurface) return;
		const rowTop = rowIndex * ROW_HEIGHT;
		const rowBottom = rowTop + ROW_HEIGHT;
		const headerOffset = ROW_HEIGHT;
		const visibleTop = gridSurface.scrollTop;
		const visibleBottom =
			visibleTop + Math.max(ROW_HEIGHT, gridSurface.clientHeight - headerOffset);
		if (rowTop < visibleTop) {
			gridSurface.scrollTop = rowTop;
			scrollTop = rowTop;
		} else if (rowBottom > visibleBottom) {
			const nextScrollTop = Math.max(0, rowBottom - (gridSurface.clientHeight - headerOffset));
			gridSurface.scrollTop = nextScrollTop;
			scrollTop = nextScrollTop;
		}
	}

	$effect(() => {
		const el = gridSurface;
		if (!el) return;
		viewportHeight = el.clientHeight || 640;
		const observer = new ResizeObserver((entries) => {
			const nextHeight = entries[0]?.contentRect?.height;
			if (nextHeight && Math.abs(nextHeight - viewportHeight) > 2) {
				viewportHeight = nextHeight;
			}
		});
		observer.observe(el);
		return () => {
			observer.disconnect();
			if (scrollRafId !== null) {
				cancelAnimationFrame(scrollRafId);
				scrollRafId = null;
			}
			if (resizeRafId !== null) {
				cancelAnimationFrame(resizeRafId);
				resizeRafId = null;
			}
			if (selectionRafId !== null) {
				cancelAnimationFrame(selectionRafId);
				selectionRafId = null;
			}
		};
	});

	const rowNumberWidth = 64;
	const actionColumnWidth = 36;
	const visibleColumns = $derived(columns.filter((column) => !hiddenColumns.has(column.name)));
	const selectedCellRange = $derived.by(() => {
		if (!selectionAnchor || !selectionFocus) return null;
		return {
			startRow: Math.min(selectionAnchor.row, selectionFocus.row),
			endRow: Math.max(selectionAnchor.row, selectionFocus.row),
			startColumn: Math.min(selectionAnchor.column, selectionFocus.column),
			endColumn: Math.max(selectionAnchor.column, selectionFocus.column)
		};
	});
	const allDisplayRowsSelected = $derived(
		displayData.length > 0 && exportSelectedRowIndexes.length === displayData.length
	);
	const someDisplayRowsSelected = $derived(
		exportSelectedRowIndexes.length > 0 && !allDisplayRowsSelected
	);
	const selectedRow = $derived(
		selectedRowIndex === null ? null : (displayData[selectedRowIndex] ?? null)
	);
	const canDeleteSelectedRow = $derived(
		Boolean(selectedRow && (selectedRow._isNew || primaryKeyColumns.length > 0))
	);
	const tablePixelWidth = $derived(
		rowNumberWidth +
			actionColumnWidth +
			visibleColumns.reduce((total, column) => total + getColumnWidth(column), 0)
	);

	function handleSortClick(event: MouseEvent, column: string) {
		if (!onSortingChange) return;
		onSortingChange(getNextSortingState(sorting, column, event.shiftKey));
	}

	function getSortIndex(column: string): number {
		return sorting.findIndex((sort) => sort.id === column);
	}

	function getColumnWidth(column: database.Structure): number {
		return (
			columnWidths[column.name] ?? getDefaultColumnWidth(column.name, getColumnTypeLabel(column))
		);
	}

	function getColumnMetadataTitle(column: database.Structure): string {
		const relation = getForeignRelation(column);
		const metadata = [getColumnTypeLabel(column)];

		if (column.is_primary) metadata.push('Primary key');
		if (relation) {
			const target = `${relation.schema ? `${relation.schema}.` : ''}${relation.table}${
				relation.column ? `.${relation.column}` : ''
			}`;
			metadata.push(`Foreign key → ${target}`);
		}
		if (!column.nullable) metadata.push('Required');

		return `${column.name}\n${metadata.join(' · ')}`;
	}

	function setColumnWidth(column: database.Structure, width: number) {
		columnWidths = {
			...columnWidths,
			[column.name]: Math.min(560, Math.max(96, Math.round(width)))
		};
	}

	function startColumnResize(event: PointerEvent, column: database.Structure) {
		event.preventDefault();
		event.stopPropagation();
		resizingColumn = column.name;
		resizeStartX = event.clientX;
		resizeStartWidth = getColumnWidth(column);
		resizePointerId = event.pointerId;
		(event.currentTarget as HTMLElement).setPointerCapture?.(event.pointerId);
	}

	function handleResizePointerMove(event: PointerEvent) {
		if (!resizingColumn || event.pointerId !== resizePointerId) return;
		const column = columns.find((candidate) => candidate.name === resizingColumn);
		if (!column) return;
		pendingResize = { column, width: resizeStartWidth + event.clientX - resizeStartX };
		if (resizeRafId !== null) return;
		resizeRafId = requestAnimationFrame(() => {
			resizeRafId = null;
			if (pendingResize) {
				setColumnWidth(pendingResize.column, pendingResize.width);
				pendingResize = null;
			}
		});
	}

	function finishColumnResize(event: PointerEvent) {
		if (event.pointerId !== resizePointerId) return;
		if (resizeRafId !== null) {
			cancelAnimationFrame(resizeRafId);
			resizeRafId = null;
		}
		if (pendingResize) {
			setColumnWidth(pendingResize.column, pendingResize.width);
			pendingResize = null;
		}
		resizingColumn = null;
		resizePointerId = null;
	}

	function resetColumnWidth(event: MouseEvent, column: database.Structure) {
		event.preventDefault();
		event.stopPropagation();
		const nextWidths = { ...columnWidths };
		delete nextWidths[column.name];
		columnWidths = nextWidths;
	}

	function handleResizeKeydown(event: KeyboardEvent, column: database.Structure) {
		if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
		event.preventDefault();
		event.stopPropagation();
		setColumnWidth(column, getColumnWidth(column) + (event.key === 'ArrowRight' ? 16 : -16));
	}

	$effect(() => {
		const currentData = data;
		if (currentData === previousData) return;

		previousData = currentData;
		selectedRowIndex = null;
		selectionAnchor = null;
		selectionFocus = null;
		scrollTop = 0;
		if (gridSurface) gridSurface.scrollTop = 0;
		updateExportSelection([]);
		closeRowDetails(false);
	});

	$effect(() => {
		if (selectAllCheckbox) {
			selectAllCheckbox.indeterminate = someDisplayRowsSelected;
		}
	});

	function getRowClass(row: Record<string, any>, rowIndex: number): string {
		if (stagedChangeCount === 0) return '';
		const identity = getRowIdentity(row, primaryKeyColumns);
		if (row._isNew || stagedChanges.data.added.some((candidate: any) => candidate === row))
			return 'row-added';
		if (
			Array.isArray(row[STAGED_CHANGED_COLUMNS]) ||
			stagedChanges.data.updated.some(
				(candidate) =>
					identity !== null && getRowIdentity(candidate, primaryKeyColumns) === identity
			)
		) {
			return 'row-updated';
		}
		if (
			stagedChanges.data.deleted.some(
				(candidate) =>
					identity !== null && getRowIdentity(candidate, primaryKeyColumns) === identity
			)
		) {
			return 'row-deleted';
		}
		return '';
	}

	function focusEditInput(node: HTMLInputElement) {
		queueMicrotask(() => {
			if (!node.isConnected) return;
			node.focus({ preventScroll: true });
			node.select();
		});
	}

	function startEdit(row: Record<string, any>, rowIndex: number, colName: string) {
		const column = columns.find((candidate) => candidate.name === colName);
		if (column?.is_generated) {
			updateStatus('Generated columns are computed by the database and cannot be edited.', 'warn');
			return;
		}
		if (!row._isNew && primaryKeyColumns.length === 0) {
			updateStatus(
				'This table has no primary key, so existing rows cannot be edited safely.',
				'warn'
			);
			return;
		}
		if (getRowClass(row, rowIndex) === 'row-deleted') {
			updateStatus('Discard staged changes before editing a deleted row.', 'warn');
			return;
		}
		selectingCells = false;
		editingCell = { rowIndex, colName };
		const rawValue = row[colName];
		if (rawValue === null || rawValue === undefined) {
			editValue = '';
		} else if (typeof rawValue === 'object') {
			try {
				editValue = JSON.stringify(rawValue);
			} catch {
				editValue = String(rawValue);
			}
		} else {
			editValue = String(rawValue);
		}
	}

	function saveEdit(row: Record<string, any>, rowIndex: number, expectedColName?: string) {
		if (!editingCell) return;
		if (
			editingCell.rowIndex !== rowIndex ||
			(expectedColName && editingCell.colName !== expectedColName)
		) {
			return;
		}

		const { colName } = editingCell;
		const newValue = editValue;

		// Always update the row with new value
		const updatedRow = { ...row, [colName]: newValue };

		// For new rows (_isNew), update the staged insert directly
		if (row._isNew) {
			updateStagedInsert(tabId, row, updatedRow);
		} else {
			// For existing rows, stage as update if value changed
			const oldValue = row[colName];
			const normalizedOld =
				oldValue === null || oldValue === undefined
					? ''
					: typeof oldValue === 'object'
						? JSON.stringify(oldValue)
						: String(oldValue);
			if (newValue !== normalizedOld) {
				stageDataUpdate(tabId, row, updatedRow, primaryKeyColumns);
			}
		}

		editingCell = null;
	}

	function cancelEdit() {
		editingCell = null;
		editValue = '';
		gridSurface?.focus({ preventScroll: true });
	}

	function handleKeydown(e: KeyboardEvent, row: Record<string, any>, rowIndex: number) {
		if (e.key === 'Enter') {
			e.preventDefault();
			e.stopPropagation();
			saveEdit(row, rowIndex);
			gridSurface?.focus({ preventScroll: true });
		} else if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			cancelEdit();
		} else if (e.key === 'Tab') {
			e.preventDefault();
			e.stopPropagation();
			const currentColIndex = visibleColumns.findIndex((col) => col.name === editingCell?.colName);
			saveEdit(row, rowIndex);
			if (currentColIndex >= 0) {
				const step = e.shiftKey ? -1 : 1;
				const nextCol = visibleColumns[currentColIndex + step];
				if (nextCol && !readonly && !nextCol.is_generated) {
					selectionAnchor = { row: rowIndex, column: currentColIndex + step };
					selectionFocus = { row: rowIndex, column: currentColIndex + step };
					startEdit(row, rowIndex, nextCol.name);
					return;
				}
			}
			gridSurface?.focus({ preventScroll: true });
		}
	}

	function addNewRow() {
		const newRow: Record<string, any> = { _isNew: true };
		columns.forEach((col) => {
			newRow[col.name] = col.is_autoinc || col.is_generated || col.default ? undefined : null;
		});
		updateExportSelection([]);
		stageDataInsert(tabId, newRow);
	}

	function toggleColumnVisibility(columnName: string) {
		const next = new Set(hiddenColumns);
		if (next.has(columnName)) {
			next.delete(columnName);
		} else {
			if (visibleColumns.length <= 1) {
				updateStatus('Keep at least one column visible.', 'warn');
				return;
			}
			next.add(columnName);
		}
		hiddenColumns = next;
		selectionAnchor = null;
		selectionFocus = null;
	}

	function showAllColumns() {
		hiddenColumns = new Set();
	}

	function isCellSelected(row: number, column: number): boolean {
		const range = selectedCellRange;
		return Boolean(
			range &&
				row >= range.startRow &&
				row <= range.endRow &&
				column >= range.startColumn &&
				column <= range.endColumn
		);
	}

	function selectCell(event: PointerEvent, row: number, column: number) {
		if (event.button !== 0) return;
		event.stopPropagation();
		gridSurface?.focus({ preventScroll: true });
		if (event.shiftKey && selectionAnchor) {
			selectionFocus = { row, column };
		} else {
			selectionAnchor = { row, column };
			selectionFocus = { row, column };
		}
		selectedRowIndex = row;
		selectingCells = true;
	}

	function extendCellSelection(row: number, column: number) {
		if (!selectingCells || !selectionAnchor) return;
		pendingSelection = { row, column };
		if (selectionRafId !== null) return;
		selectionRafId = requestAnimationFrame(() => {
			selectionRafId = null;
			if (pendingSelection) {
				selectionFocus = pendingSelection;
				selectedRowIndex = pendingSelection.row;
				pendingSelection = null;
			}
		});
	}

	function finishCellSelection() {
		selectingCells = false;
		if (selectionRafId !== null) {
			cancelAnimationFrame(selectionRafId);
			selectionRafId = null;
		}
		if (pendingSelection) {
			selectionFocus = pendingSelection;
			selectedRowIndex = pendingSelection.row;
			pendingSelection = null;
		}
	}

	function handleGridKeydown(event: KeyboardEvent) {
		if (editingCell || !selectionFocus || visibleColumns.length === 0 || displayData.length === 0)
			return;
		if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
			event.preventDefault();
			selectionAnchor = { row: 0, column: 0 };
			selectionFocus = {
				row: displayData.length - 1,
				column: visibleColumns.length - 1
			};
			return;
		}
		const movement: Record<string, [number, number]> = {
			ArrowUp: [-1, 0],
			ArrowDown: [1, 0],
			ArrowLeft: [0, -1],
			ArrowRight: [0, 1]
		};
		const delta = movement[event.key];
		if (delta) {
			event.preventDefault();
			const next = {
				row: Math.max(0, Math.min(displayData.length - 1, selectionFocus.row + delta[0])),
				column: Math.max(0, Math.min(visibleColumns.length - 1, selectionFocus.column + delta[1]))
			};
			if (!event.shiftKey) selectionAnchor = next;
			selectionFocus = next;
			selectedRowIndex = next.row;
			ensureRowVisible(next.row);
			return;
		}
		if (event.key === 'Enter' && !readonly) {
			event.preventDefault();
			const column = visibleColumns[selectionFocus.column];
			const row = displayData[selectionFocus.row];
			if (column && row) startEdit(row, selectionFocus.row, column.name);
		} else if (event.key === 'Escape') {
			selectionAnchor = null;
			selectionFocus = null;
		}
	}

	function clipboardCellValue(value: unknown): string {
		if (value === null || value === undefined) return '';
		const rendered = typeof value === 'object' ? JSON.stringify(value) : String(value);
		return rendered.replaceAll('\t', ' ').replaceAll('\r', ' ').replaceAll('\n', ' ');
	}

	function handleGridCopy(event: ClipboardEvent) {
		if (editingCell || !selectedCellRange || !event.clipboardData) return;
		const range = selectedCellRange;
		const lines: string[] = [];
		for (let rowIndex = range.startRow; rowIndex <= range.endRow; rowIndex++) {
			const row = displayData[rowIndex];
			if (!row) continue;
			const values: string[] = [];
			for (let columnIndex = range.startColumn; columnIndex <= range.endColumn; columnIndex++) {
				const column = visibleColumns[columnIndex];
				values.push(column ? clipboardCellValue(row[column.name]) : '');
			}
			lines.push(values.join('\t'));
		}
		event.preventDefault();
		event.clipboardData.setData('text/plain', lines.join('\n'));
		updateStatus(
			`Copied ${range.endRow - range.startRow + 1} × ${range.endColumn - range.startColumn + 1} cells`,
			'success'
		);
	}

	function createBlankRow(): Record<string, any> {
		const row: Record<string, any> = { _isNew: true };
		for (const column of columns) {
			row[column.name] =
				column.is_autoinc || column.is_generated || column.default ? undefined : null;
		}
		return row;
	}

	function handleGridPaste(event: ClipboardEvent) {
		if (editingCell || !event.clipboardData || !selectionAnchor) return;
		event.preventDefault();
		if (readonly) {
			updateStatus('This result is read-only, so pasted cells were not staged.', 'warn');
			return;
		}
		const text = event.clipboardData.getData('text/plain').replaceAll('\r\n', '\n');
		const lines = text.split('\n');
		if (lines.at(-1) === '') lines.pop();
		const matrix = lines.map((line) => line.split('\t'));
		if (matrix.length === 0) return;
		const start = selectedCellRange
			? { row: selectedCellRange.startRow, column: selectedCellRange.startColumn }
			: selectionAnchor;

		let skippedUnsafeRow = false;
		for (let rowOffset = 0; rowOffset < matrix.length; rowOffset++) {
			const targetRowIndex = start.row + rowOffset;
			const sourceValues = matrix[rowOffset];
			const current = displayData[targetRowIndex];
			if (current && !current._isNew && primaryKeyColumns.length === 0) {
				skippedUnsafeRow = true;
				continue;
			}
			const next = current ? { ...current } : createBlankRow();
			let changed = false;
			for (let columnOffset = 0; columnOffset < sourceValues.length; columnOffset++) {
				const column = visibleColumns[start.column + columnOffset];
				if (!column || column.is_generated) continue;
				next[column.name] = sourceValues[columnOffset];
				changed = true;
			}
			if (!changed) continue;
			if (!current) {
				stageDataInsert(tabId, next);
			} else if (current._isNew) {
				updateStagedInsert(tabId, current, next);
			} else {
				stageDataUpdate(tabId, current, next, primaryKeyColumns);
			}
		}
		selectionFocus = {
			row: start.row + matrix.length - 1,
			column: Math.min(
				visibleColumns.length - 1,
				start.column + Math.max(...matrix.map((row) => row.length)) - 1
			)
		};
		if (skippedUnsafeRow) {
			updateStatus('Existing rows without a primary key were skipped during paste.', 'warn');
			return;
		}
		updateStatus(
			`Pasted ${matrix.length} row${matrix.length === 1 ? '' : 's'} as staged changes`,
			'success'
		);
	}

	function getContextTargetRows(): Record<string, any>[] {
		if (
			contextRowIndex !== null &&
			exportSelectedRowIndexes.includes(contextRowIndex) &&
			exportSelectedRowIndexes.length > 1
		) {
			return exportSelectedRowIndexes
				.map((index) => displayData[index])
				.filter((row): row is Record<string, any> => Boolean(row));
		}
		return contextRow ? [contextRow] : [];
	}

	async function copyContextRows(format: 'json' | 'insert' | 'markdown' | 'tsv') {
		const targetRows = getContextTargetRows();
		if (targetRows.length === 0) return;
		const colNames = visibleColumns.map((col) => col.name);
		const driver = connectionStore.activeConnection?.driver || 'postgres';
		let text = '';
		let label = '';

		switch (format) {
			case 'json':
				text = JSON.stringify(targetRows.length === 1 ? targetRows[0] : targetRows, null, 2);
				label = 'JSON';
				break;
			case 'insert':
				text = formatRowsAsInsertSQL(detailTitle, colNames, targetRows, driver);
				label = 'SQL INSERT';
				break;
			case 'markdown':
				text = formatRowsAsMarkdown(colNames, targetRows);
				label = 'Markdown';
				break;
			case 'tsv':
				text = formatRowsAsTsv(colNames, targetRows);
				label = 'TSV';
				break;
		}
		if (text) {
			try {
				await navigator.clipboard.writeText(text);
				updateStatus(
					`Copied ${targetRows.length} row${targetRows.length === 1 ? '' : 's'} as ${label}`,
					'success'
				);
			} catch {
				updateStatus('Could not write to clipboard', 'error');
			}
		}
		closeContextMenu();
	}

	async function copyColumnAsInClause() {
		const colIndex = selectionAnchor?.column ?? 0;
		const column = visibleColumns[colIndex];
		if (!column) return;
		const targetRows =
			selectedCellRange && selectedCellRange.endRow > selectedCellRange.startRow
				? displayData.slice(selectedCellRange.startRow, selectedCellRange.endRow + 1)
				: getContextTargetRows();
		const values = targetRows.map((row) => row[column.name]);
		const clause = formatValuesAsSqlInClause(values);
		try {
			await navigator.clipboard.writeText(clause);
			updateStatus(
				`Copied "${column.name}" as SQL IN ${clause.length > 48 ? '(...)' : clause}`,
				'success'
			);
		} catch {
			updateStatus('Could not write to clipboard', 'error');
		}
		closeContextMenu();
	}

	function deleteSelectedRow() {
		if (selectedRowIndex !== null && displayData[selectedRowIndex]) {
			const row = displayData[selectedRowIndex];
			if (!row._isNew && primaryKeyColumns.length === 0) {
				updateStatus(
					'This table has no primary key, so existing rows cannot be deleted safely.',
					'warn'
				);
				return;
			}
			stageDataDelete(tabId, row, primaryKeyColumns);
			selectedRowIndex = null;
		}
	}

	function selectRow(rowIndex: number) {
		selectedRowIndex = selectedRowIndex === rowIndex ? null : rowIndex;
	}

	function updateExportSelection(indexes: number[]) {
		exportSelectedRowIndexes = indexes;
		onSelectionChange?.(indexes.map((index) => displayData[index]).filter(Boolean), [...indexes]);
	}

	function toggleExportRow(rowIndex: number) {
		updateExportSelection(
			exportSelectedRowIndexes.includes(rowIndex)
				? exportSelectedRowIndexes.filter((index) => index !== rowIndex)
				: [...exportSelectedRowIndexes, rowIndex].sort((left, right) => left - right)
		);
	}

	function toggleAllDisplayRows() {
		updateExportSelection(allDisplayRowsSelected ? [] : displayData.map((_, index) => index));
	}

	function openRowDetails(
		row: Record<string, any>,
		rowIndex: number,
		trigger?: HTMLElement | null
	) {
		detailRow = row;
		detailRowIndex = rowIndex;
		detailTrigger = trigger || null;
		detailOpen = true;
		closeContextMenu();
	}

	function openSelectedRowDetails(trigger: HTMLElement) {
		if (selectedRowIndex === null || !displayData[selectedRowIndex]) return;
		openRowDetails(displayData[selectedRowIndex], selectedRowIndex, trigger);
	}

	function shortColumnType(col: database.Structure): string {
		const raw = getColumnTypeLabel(col).trim();
		if (!raw) return '';
		const lower = raw.toLowerCase();
		if (lower.startsWith('character varying')) {
			return raw.replace(/character varying/i, 'varchar');
		}
		if (lower.startsWith('timestamp with time zone')) return 'timestamptz';
		if (lower.startsWith('timestamp without time zone')) return 'timestamp';
		if (lower === 'double precision') return 'float8';
		if (lower === 'integer') return 'int4';
		if (lower === 'bigint') return 'int8';
		if (lower === 'smallint') return 'int2';
		if (lower === 'boolean') return 'bool';
		return raw.length > 18 ? `${raw.slice(0, 16)}…` : raw;
	}

	function stepRowDetails(delta: number) {
		if (detailRowIndex === null) return;
		const nextIndex = detailRowIndex + delta;
		if (nextIndex < 0 || nextIndex >= displayData.length) return;
		selectedRowIndex = nextIndex;
		detailRowIndex = nextIndex;
		detailRow = displayData[nextIndex];
	}

	function closeRowDetails(restoreFocus = true) {
		detailOpen = false;
		detailRow = null;
		detailRowIndex = null;

		const trigger = detailTrigger;
		detailTrigger = null;
		if (restoreFocus && trigger?.isConnected) {
			requestAnimationFrame(() => trigger.focus());
		}
	}

	function handleContextMenu(e: MouseEvent, row: Record<string, any>, rowIndex: number) {
		e.preventDefault();
		contextRow = row;
		contextRowIndex = rowIndex;
		selectedRowIndex = rowIndex;
		menuPosition = getContextMenuPosition(e, 236, readonly ? 164 : 248);
		contextMenuOpen = true;
	}

	function closeContextMenu() {
		contextMenuOpen = false;
		contextRow = null;
		contextRowIndex = null;
	}

	const totalPages = $derived(Math.ceil(totalRows / pageSize) || 1);
	const firstVisibleRow = $derived(totalRows === 0 ? 0 : currentPage * pageSize + 1);
	const lastVisibleRow = $derived(Math.min((currentPage + 1) * pageSize, totalRows));
</script>

<svelte:window
	onkeydown={(event) => {
		if (event.key === 'Escape') {
			if (limitOpen) limitOpen = false;
			if (columnMenuOpen) columnMenuOpen = false;
		}
	}}
	onresize={() => {
		if (limitOpen) limitOpen = false;
	}}
	onpointermove={handleResizePointerMove}
	onpointerup={(event) => {
		finishColumnResize(event);
		finishCellSelection();
	}}
	onpointercancel={(event) => {
		finishColumnResize(event);
		finishCellSelection();
	}}
/>

<div class="flex h-full min-h-0 flex-col">
	<div class="flex min-h-0 flex-1 flex-col overflow-hidden bg-[var(--surface-raised)]">
		<!-- Toolbar -->
		<div
			class="flex min-h-11 flex-shrink-0 items-center justify-between gap-4 overflow-x-auto border-b bg-[var(--surface-raised)] px-3.5"
		>
			<div class="flex shrink-0 items-center gap-2.5">
				<Rows3 class="text-muted-foreground h-3.5 w-3.5 shrink-0" />
				<span class="text-foreground text-[12px] font-semibold">{gridTitle}</span>
				<span
					class="bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums"
				>
					{totalRows.toLocaleString()} rows
				</span>
				{#if stagedChangeCount > 0}
					<span
						class="border-warning-border bg-warning-soft text-warning-foreground inline-flex h-6 items-center rounded border px-2 text-[11px] font-semibold tabular-nums"
						title={`${stagedChanges.data.added.length} inserts · ${stagedChanges.data.updated.length} updates · ${stagedChanges.data.deleted.length} deletes`}
					>
						{stagedChangeCount} staged
					</span>
				{/if}
				{#if onSortingChange && sorting.length > 0}
					<span
						class="bg-muted text-foreground inline-flex h-6 max-w-60 items-center gap-1.5 rounded px-2 text-[11px] font-medium"
						title={sorting
							.map((sort, index) => `${index + 1}. ${sort.id} ${sort.desc ? 'DESC' : 'ASC'}`)
							.join('\n')}
					>
						<span class="truncate font-mono">
							{sorting.length === 1
								? `${sorting[0].id} ${sorting[0].desc ? 'DESC' : 'ASC'}`
								: `${sorting.length} sort levels`}
						</span>
						<button
							type="button"
							class="text-muted-foreground hover:text-foreground -mr-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded"
							onclick={() => onSortingChange?.([])}
							title="Clear sorting"
							aria-label="Clear sorting"
						>
							<X class="h-3 w-3" />
						</button>
					</span>
				{/if}
			</div>

			<div class="flex shrink-0 items-center gap-1">
				{#if onPageSizeChange}
					<button
						bind:this={limitTriggerEl}
						type="button"
						aria-expanded={limitOpen}
						aria-haspopup="menu"
						onclick={toggleLimitMenu}
						class="rt-secondary-button h-7 cursor-pointer gap-1 px-2.5 font-mono text-[11px] font-medium"
						aria-label="Rows per page"
						title="Rows per page"
					>
						<span>LIMIT {pageSize}</span>
						<ChevronDown class="text-muted-foreground h-3 w-3" aria-hidden="true" />
					</button>
					{#if limitOpen}
						<button
							use:portal
							type="button"
							class="fixed inset-0 z-[85] cursor-default"
							onclick={() => (limitOpen = false)}
							aria-label="Close rows per page menu"
						></button>
						<div
							use:portal
							role="menu"
							class="rt-popover text-popover-foreground fixed z-[90] w-28 rounded-lg p-1"
							style="top: {limitMenuPos.top}px; right: {limitMenuPos.right}px;"
						>
							{#each [50, 100, 250, 500] as option (option)}
								<button
									type="button"
									role="menuitem"
									class="flex h-7 w-full cursor-pointer items-center justify-between rounded-md px-2 font-mono text-[11px] transition-colors outline-none {pageSize ===
									option
										? 'text-foreground bg-[var(--surface-sunken)] font-semibold'
										: 'text-muted-foreground hover:text-foreground hover:bg-[var(--surface-hover)]'}"
									onclick={() => {
										limitOpen = false;
										onPageSizeChange?.(option);
									}}
								>
									<span>LIMIT {option}</span>
								</button>
							{/each}
						</div>
					{/if}
				{/if}
				{#if onRefresh}
					<button
						type="button"
						class="rt-primary-button inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[11.5px] font-semibold disabled:pointer-events-none disabled:opacity-40"
						onclick={() => onRefresh?.()}
						disabled={loading}
						title="Reload the current page from the database (F5). Staged edits are preserved."
						aria-label={loading ? 'Refreshing table data' : 'Refresh table data'}
					>
						<RefreshCw class="h-3 w-3 {loading ? 'animate-spin' : ''}" />
						<span>Refresh</span>
						<kbd
							class="hidden rounded bg-[var(--on-solid)]/15 px-1 py-0.5 font-mono text-[10px] leading-none sm:inline"
							>F5</kbd
						>
					</button>
				{/if}
				{#if onExport}
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium disabled:pointer-events-none disabled:opacity-40"
						onclick={() => onExport?.(exportSelectedRowIndexes.length > 0 ? 'selected' : undefined)}
						disabled={exporting || loading}
					>
						{#if exporting}
							<Loader2 class="h-3.5 w-3.5 animate-spin" />
						{:else}
							<Download class="h-3.5 w-3.5" />
						{/if}
						Export
						{#if exportSelectedRowIndexes.length > 0}
							<span
								class="bg-primary/15 text-primary inline-flex min-w-4 items-center justify-center rounded px-1 text-[11px] font-semibold tabular-nums"
							>
								{exportSelectedRowIndexes.length}
							</span>
						{/if}
					</button>
				{/if}
				{#if onAddFilter}
					<button
						class="rt-secondary-button h-7 cursor-pointer gap-1.5 px-2.5 text-[11.5px] font-medium"
						onclick={onAddFilter}
					>
						<Filter class="h-3 w-3" />
						Filter
					</button>
				{/if}
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
					onclick={() => (columnMenuOpen = !columnMenuOpen)}
					aria-expanded={columnMenuOpen}
					title="Choose visible columns"
				>
					<Columns3 class="h-3.5 w-3.5" />
					Columns
					<span class="text-muted-foreground font-mono text-[11px] tabular-nums"
						>{visibleColumns.length}/{columns.length}</span
					>
				</button>
				<button
					class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium disabled:pointer-events-none disabled:opacity-40"
					disabled={selectedRowIndex === null}
					onclick={(event) => openSelectedRowDetails(event.currentTarget)}
					title={selectedRowIndex === null ? 'Select a row to inspect it' : 'Open row details'}
				>
					<PanelRightOpen class="h-3.5 w-3.5" />
					Details
				</button>
				{#if !readonly}
					<span class="bg-border mx-1 h-4 w-px"></span>
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium"
						onclick={addNewRow}
					>
						<Plus class="h-3.5 w-3.5" />
						Add row
					</button>
					<button
						class="rt-toolbar-button h-7 cursor-pointer gap-1.5 px-2.5 text-[12px] font-medium disabled:pointer-events-none disabled:opacity-40"
						disabled={!canDeleteSelectedRow}
						onclick={deleteSelectedRow}
						title={selectedRow && !selectedRow._isNew && primaryKeyColumns.length === 0
							? 'A primary key is required to delete an existing row'
							: 'Stage selected row for deletion'}
					>
						<Trash2 class="h-3.5 w-3.5" />
						Delete
					</button>
				{/if}
			</div>
		</div>

		{#if columnMenuOpen}
			<div
				class="flex shrink-0 items-center gap-2 overflow-x-auto border-b bg-[var(--surface-sunken)] px-3.5 py-2"
			>
				<span class="text-muted-foreground shrink-0 text-[11px] font-semibold"> Visible </span>
				{#each columns as column (column.name)}
					<label
						class="flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded border px-2 text-[11px] font-medium {hiddenColumns.has(
							column.name
						)
							? 'text-muted-foreground bg-[var(--surface-sunken)]'
							: 'text-foreground bg-[var(--surface-raised)]'}"
					>
						<input
							type="checkbox"
							checked={!hiddenColumns.has(column.name)}
							onchange={() => toggleColumnVisibility(column.name)}
						/>
						<span class="font-mono">{column.name}</span>
					</label>
				{/each}
				{#if hiddenColumns.size > 0}
					<button
						type="button"
						class="rt-toolbar-button h-7 shrink-0 px-2.5 text-[11px] font-semibold"
						onclick={showAllColumns}
					>
						Show all
					</button>
				{/if}
			</div>
		{/if}

		<!-- Data Grid -->
		<div
			bind:this={gridSurface}
			class="data-grid-scroll min-h-0 flex-1 overflow-auto outline-none"
			tabindex="0"
			role="grid"
			aria-label={`${gridTitle}. Use arrow keys to move, Shift plus arrows to select, and copy or paste tab-separated cells.`}
			onscroll={handleGridScroll}
			onkeydown={handleGridKeydown}
			oncopy={handleGridCopy}
			onpaste={handleGridPaste}
		>
			<table
				class="data-grid-table caption-bottom border-separate border-spacing-0 text-xs"
				style="width: max(100%, {tablePixelWidth}px); table-layout: fixed;"
			>
				<thead>
					<tr>
						<th
							class="column-header-cell frozen-edge frozen-edge--left row-number-cell text-muted-foreground h-9 border-r border-b px-0 text-center align-middle font-mono text-[11px] font-semibold"
							style="width: {rowNumberWidth}px; min-width: {rowNumberWidth}px; max-width: {rowNumberWidth}px;"
							aria-label="Select rows and row number"
						>
							<span class="flex h-full items-center justify-center gap-2 px-2">
								<input
									bind:this={selectAllCheckbox}
									type="checkbox"
									checked={allDisplayRowsSelected}
									disabled={displayData.length === 0 || loading}
									onchange={toggleAllDisplayRows}
									aria-label={allDisplayRowsSelected
										? 'Clear selected rows'
										: 'Select all rows on this page'}
								/>
								<span aria-hidden="true">#</span>
							</span>
						</th>
						{#each visibleColumns as col (col.name)}
							{@const sortIndex = getSortIndex(col.name)}
							{@const colRelation = getForeignRelation(col, defaultSchema)}
							{@const colTypeShort = shortColumnType(col)}
							<th
								class="column-header-cell text-muted-foreground relative h-9 border-r border-b p-0 text-left align-middle tracking-normal normal-case"
								style="width: {getColumnWidth(col)}px;"
								aria-sort={sortIndex < 0
									? 'none'
									: sorting[sortIndex]?.desc
										? 'descending'
										: 'ascending'}
							>
								<div class="flex h-full min-w-0 items-center px-3 pr-4">
									{#if onSortingChange}
										<button
											type="button"
											class="group/sort flex h-full min-w-0 flex-1 items-center gap-1.5 text-left"
											onclick={(event) => handleSortClick(event, col.name)}
											title={`${getColumnMetadataTitle(col)}\nClick to sort · Shift-click to add another column`}
											aria-label={`Sort by ${col.name}`}
											aria-pressed={sortIndex >= 0}
										>
											{#if col.is_primary}
												<KeyRound class="text-primary h-3 w-3 shrink-0" aria-hidden="true" />
											{:else if colRelation}
												<Link2 class="text-info-foreground h-3 w-3 shrink-0" aria-hidden="true" />
											{/if}
											<span
												class="text-foreground min-w-0 truncate font-mono text-[12px] font-semibold"
											>
												{col.name}
											</span>
											{#if colTypeShort}
												<span
													class="text-muted-foreground/75 shrink-0 font-mono text-[10.5px] font-normal"
												>
													{colTypeShort}
												</span>
											{/if}
											{#if sortIndex >= 0}
												{#if sorting[sortIndex]?.desc}
													<ArrowDown class="text-primary ml-auto h-3.5 w-3.5 shrink-0" />
												{:else}
													<ArrowUp class="text-primary ml-auto h-3.5 w-3.5 shrink-0" />
												{/if}
												{#if sorting.length > 1}
													<span
														class="bg-primary/15 text-primary inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded px-1 font-sans text-[10px] font-semibold"
													>
														{sortIndex + 1}
													</span>
												{/if}
											{:else}
												<ArrowUpDown
													class="ml-auto h-3 w-3 shrink-0 opacity-0 transition-opacity group-hover/sort:opacity-45"
												/>
											{/if}
										</button>
									{:else}
										<span
											class="flex min-w-0 flex-1 items-center gap-1.5"
											title={getColumnMetadataTitle(col)}
										>
											{#if col.is_primary}
												<KeyRound class="text-primary h-3 w-3 shrink-0" aria-hidden="true" />
											{:else if colRelation}
												<Link2 class="text-info-foreground h-3 w-3 shrink-0" aria-hidden="true" />
											{/if}
											<span
												class="text-foreground min-w-0 truncate font-mono text-[12px] font-semibold"
											>
												{col.name}
											</span>
											{#if colTypeShort}
												<span
													class="text-muted-foreground/75 shrink-0 font-mono text-[10.5px] font-normal"
												>
													{colTypeShort}
												</span>
											{/if}
										</span>
									{/if}
								</div>
								<button
									type="button"
									class="hover:bg-primary/40 focus:bg-primary/50 absolute inset-y-1 right-0 z-10 w-1.5 cursor-col-resize rounded-full transition-colors focus:outline-none {resizingColumn ===
									col.name
										? 'bg-primary/60'
										: 'bg-transparent'}"
									onpointerdown={(event) => startColumnResize(event, col)}
									ondblclick={(event) => resetColumnWidth(event, col)}
									onkeydown={(event) => handleResizeKeydown(event, col)}
									aria-label={`Resize ${col.name} column`}
									title="Drag to resize · Double-click to reset"
								></button>
							</th>
						{/each}
						<th
							class="column-header-cell frozen-edge frozen-edge--right detail-action-cell text-muted-foreground h-9 border-b px-0 text-center align-middle"
							style="width: {actionColumnWidth}px; min-width: {actionColumnWidth}px; max-width: {actionColumnWidth}px;"
							aria-label="Row actions"
						>
							<PanelRightOpen class="mx-auto h-3.5 w-3.5 opacity-65" />
						</th>
					</tr>
				</thead>
				<tbody>
					{#if loading}
						<tr class="hover:bg-transparent">
							<td colspan={visibleColumns.length + 2} class="h-44 px-6 text-center">
								<div class="mx-auto flex max-w-sm flex-col items-center">
									<Loader2 class="text-primary h-5 w-5 animate-spin" />
									<p class="mt-3 text-[13px] font-semibold">{loadingTitle}</p>
									<p class="text-muted-foreground mt-1 text-[12px]">{loadingDescription}</p>
									<div
										class="rt-loading-progress bg-muted mt-4 h-1 w-full max-w-56 overflow-hidden rounded-full"
									></div>
								</div>
							</td>
						</tr>
					{:else if displayData.length === 0}
						<tr>
							<td
								colspan={visibleColumns.length + 2}
								class="text-muted-foreground h-36 text-center"
							>
								<div class="mx-auto flex max-w-xs flex-col items-center">
									<Rows3 class="text-muted-foreground h-5 w-5 opacity-60" />
									<p class="text-foreground mt-2.5 text-[13px] font-semibold">No rows to display</p>
									<p class="mt-1 text-[12px]">The current result set is empty.</p>
								</div>
							</td>
						</tr>
					{:else}
						{#if virtualRange.topPadding > 0}
							<tr aria-hidden="true" class="pointer-events-none hover:bg-transparent">
								<td
									colspan={visibleColumns.length + 2}
									style="height: {virtualRange.topPadding}px; padding: 0; border: 0;"
								></td>
							</tr>
						{/if}
						{#each visibleRows as row, offset (virtualRange.start + offset)}
							{@const rowIndex = virtualRange.start + offset}
							{@const rowClass = getRowClass(row, rowIndex)}
							{@const isExportSelected = exportSelectedRowSet.has(rowIndex)}
							<tr
								class="data-row group cursor-pointer {rowClass}"
								data-selected={selectedRowIndex === rowIndex}
								data-export-selected={isExportSelected}
								aria-selected={selectedRowIndex === rowIndex}
								onclick={() => selectRow(rowIndex)}
								oncontextmenu={(event) => handleContextMenu(event, row, rowIndex)}
							>
								<td
									class="frozen-edge frozen-edge--left row-number-cell text-muted-foreground relative h-9 border-r border-b p-0 text-center align-middle text-[11px]"
									style="width: {rowNumberWidth}px; min-width: {rowNumberWidth}px; max-width: {rowNumberWidth}px;"
								>
									{#if selectedRowIndex === rowIndex}
										<span
											class="bg-primary absolute inset-y-1 left-0 w-0.5 rounded-r"
											aria-hidden="true"
										></span>
									{/if}
									<span class="flex h-full items-center justify-center gap-1 px-1">
										<input
											type="checkbox"
											checked={isExportSelected}
											onclick={(event) => event.stopPropagation()}
											onchange={() => toggleExportRow(rowIndex)}
											aria-label={`Select row ${currentPage * pageSize + rowIndex + 1} for export`}
										/>
										<button
											type="button"
											class="hover:bg-accent hover:text-foreground inline-flex h-6 min-w-6 items-center justify-center rounded px-1 font-mono text-[11px] tabular-nums transition-colors"
											onclick={(event) => {
												event.stopPropagation();
												selectedRowIndex = rowIndex;
												openRowDetails(row, rowIndex, event.currentTarget);
											}}
											title="Open row details"
											aria-label={`Open details for row ${currentPage * pageSize + rowIndex + 1}`}
										>
											{currentPage * pageSize + rowIndex + 1}
										</button>
									</span>
								</td>
								{#each visibleColumns as col, columnIndex (col.name)}
									<td
										class="h-9 overflow-hidden border-r border-b p-0 align-middle {isCellSelected(
											rowIndex,
											columnIndex
										)
											? 'cell-selected'
											: ''}"
										style="width: {getColumnWidth(col)}px;"
										onpointerenter={() => extendCellSelection(rowIndex, columnIndex)}
									>
										{#if editingCell?.rowIndex === rowIndex && editingCell?.colName === col.name}
											<input
												use:focusEditInput
												class="bg-background focus:ring-primary h-9 w-full border-0 px-3 font-mono text-[12px] outline-none focus:ring-2 focus:ring-inset"
												value={editValue}
												onpointerdown={(event) => event.stopPropagation()}
												onclick={(event) => event.stopPropagation()}
												oninput={(event) => (editValue = event.currentTarget.value)}
												onblur={() => saveEdit(row, rowIndex, col.name)}
												onkeydown={(event) => handleKeydown(event, row, rowIndex)}
											/>
										{:else}
											<button
												type="button"
												class="hover:bg-accent/40 flex h-9 w-full min-w-0 items-center overflow-hidden px-3 text-left {isCellSelected(
													rowIndex,
													columnIndex
												)
													? 'bg-primary/10'
													: ''}"
												onpointerdown={(event) => selectCell(event, rowIndex, columnIndex)}
												onclick={(event) => event.stopPropagation()}
												ondblclick={() =>
													!readonly && !col.is_generated && startEdit(row, rowIndex, col.name)}
												title={readonly
													? 'Read-only result'
													: col.is_generated
														? 'Generated by the database'
														: !row._isNew && primaryKeyColumns.length === 0
															? 'A primary key is required to edit this row safely'
															: rowClass === 'row-deleted'
																? 'This row is staged for deletion'
																: 'Double-click to edit'}
											>
												{#if row._isNew && row[col.name] === undefined}
													<span
														class="border-border/80 bg-muted/50 text-muted-foreground inline-flex rounded border border-dashed px-1.5 py-0.5 font-mono text-[11px] leading-none italic"
														title="The database will generate this value"
													>
														DEFAULT
													</span>
												{:else}
													<DataCellValue value={row[col.name]} dataType={getColumnTypeLabel(col)} />
												{/if}
											</button>
										{/if}
									</td>
								{/each}
								<td
									class="frozen-edge frozen-edge--right detail-action-cell h-9 border-b p-0 text-center align-middle"
									style="width: {actionColumnWidth}px; min-width: {actionColumnWidth}px; max-width: {actionColumnWidth}px;"
								>
									<button
										type="button"
										class="hover:bg-accent hover:text-foreground inline-flex h-6 w-6 items-center justify-center rounded transition-opacity {selectedRowIndex ===
										rowIndex
											? 'opacity-100'
											: 'opacity-40 group-hover:opacity-100 focus:opacity-100'}"
										onclick={(event) => {
											event.stopPropagation();
											selectedRowIndex = rowIndex;
											openRowDetails(row, rowIndex, event.currentTarget);
										}}
										title="Open row details"
										aria-label={`Open details for row ${currentPage * pageSize + rowIndex + 1}`}
									>
										<PanelRightOpen class="h-3.5 w-3.5" />
									</button>
								</td>
							</tr>
						{/each}
						{#if virtualRange.bottomPadding > 0}
							<tr aria-hidden="true" class="pointer-events-none hover:bg-transparent">
								<td
									colspan={visibleColumns.length + 2}
									style="height: {virtualRange.bottomPadding}px; padding: 0; border: 0;"
								></td>
							</tr>
						{/if}
					{/if}
				</tbody>
			</table>
		</div>

		<!-- Pagination -->
		{#if !hideFooter}
			<div
				class="flex min-h-10 flex-shrink-0 items-center justify-between gap-3 border-t bg-[var(--surface-raised)] px-3.5"
			>
				<span class="text-muted-foreground text-[11px]">
					Showing
					<span class="text-foreground font-mono font-medium tabular-nums"
						>{firstVisibleRow.toLocaleString()}-{lastVisibleRow.toLocaleString()}</span
					>
					of <span class="font-mono tabular-nums">{totalRows.toLocaleString()}</span>
				</span>
				<div class="flex items-center gap-1.5">
					<span class="text-muted-foreground mr-1 text-[11px] tabular-nums">
						Page <span class="text-foreground font-semibold">{currentPage + 1}</span> of {totalPages}
					</span>
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
						disabled={currentPage === 0}
						onclick={() => onPageChange(currentPage - 1)}
						title="Previous page"
						aria-label="Previous page"
					>
						<ChevronLeft class="h-3.5 w-3.5" />
					</button>
					<button
						type="button"
						class="rt-toolbar-button h-7 w-7 cursor-pointer p-0 disabled:pointer-events-none disabled:opacity-35"
						disabled={currentPage + 1 >= totalPages}
						onclick={() => onPageChange(currentPage + 1)}
						title="Next page"
						aria-label="Next page"
					>
						<ChevronRight class="h-3.5 w-3.5" />
					</button>
				</div>
			</div>
		{/if}
	</div>

	<!-- Context Menu -->
	{#if contextMenuOpen && contextRow && contextRowIndex !== null}
		<div
			class="rt-context-menu fixed z-50"
			style="left: {menuPosition.x}px; top: {menuPosition.y}px;"
			role="menu"
			data-context-menu="row"
		>
			<div class="rt-context-header">
				<span class="rt-context-header-icon">
					<Rows3 class="h-3.5 w-3.5" />
				</span>
				<span class="min-w-0">
					<span class="rt-context-title">Row {currentPage * pageSize + contextRowIndex + 1}</span>
					<span class="rt-context-meta">Data row actions</span>
				</span>
			</div>
			<button
				type="button"
				class="rt-context-item"
				onclick={(event) => openRowDetails(contextRow, contextRowIndex, event.currentTarget)}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<PanelRightOpen class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">View row details</span>
				<span class="text-muted-foreground text-[11px] font-medium">Drawer</span>
			</button>
			<button
				type="button"
				class="rt-context-item"
				onclick={() => void copyContextRows('json')}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<Copy class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">
					{contextRowIndex !== null &&
					exportSelectedRowIndexes.includes(contextRowIndex) &&
					exportSelectedRowIndexes.length > 1
						? `Copy ${exportSelectedRowIndexes.length} rows as JSON`
						: 'Copy as JSON'}
				</span>
				<span class="text-muted-foreground text-[11px] font-medium">JSON</span>
			</button>
			<button
				type="button"
				class="rt-context-item"
				onclick={() => void copyContextRows('insert')}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<Code2 class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">Copy as SQL INSERT</span>
				<span class="text-muted-foreground text-[11px] font-medium">SQL</span>
			</button>
			<button
				type="button"
				class="rt-context-item"
				onclick={() => void copyColumnAsInClause()}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<ListFilter class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">
					Copy {visibleColumns[selectionAnchor?.column ?? 0]?.name || 'column'} as IN (...)
				</span>
				<span class="text-muted-foreground text-[11px] font-medium">SQL</span>
			</button>
			<button
				type="button"
				class="rt-context-item"
				onclick={() => void copyContextRows('markdown')}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<Table2 class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">Copy as Markdown</span>
				<span class="text-muted-foreground text-[11px] font-medium">MD</span>
			</button>
			<button
				type="button"
				class="rt-context-item"
				onclick={() => void copyContextRows('tsv')}
				role="menuitem"
			>
				<span class="rt-context-item-icon">
					<Copy class="h-3.5 w-3.5" />
				</span>
				<span class="rt-context-label">Copy as TSV (spreadsheet)</span>
				<span class="text-muted-foreground text-[11px] font-medium">TSV</span>
			</button>
			{#if !readonly}
				<button
					type="button"
					class="rt-context-item"
					onclick={() => {
						addNewRow();
						closeContextMenu();
					}}
					role="menuitem"
				>
					<span class="rt-context-item-icon">
						<Plus class="h-3.5 w-3.5" />
					</span>
					<span class="rt-context-label">Add new row</span>
				</button>
				<div class="rt-context-divider"></div>
				<button
					type="button"
					class="rt-context-item rt-context-item--danger"
					onclick={() => {
						stageDataDelete(tabId, contextRow, primaryKeyColumns);
						closeContextMenu();
					}}
					disabled={!contextRow._isNew && primaryKeyColumns.length === 0}
					title={!contextRow._isNew && primaryKeyColumns.length === 0
						? 'A primary key is required to delete this row safely'
						: 'Stage row for deletion'}
					role="menuitem"
				>
					<span class="rt-context-item-icon">
						<Trash2 class="h-3.5 w-3.5" />
					</span>
					<span class="rt-context-label">Delete row</span>
				</button>
			{/if}
		</div>
	{/if}

	<!-- Click outside to close -->
	{#if contextMenuOpen}
		<button
			type="button"
			class="fixed inset-0 z-40 cursor-default"
			aria-label="Close row menu"
			onclick={closeContextMenu}
			oncontextmenu={(e) => {
				e.preventDefault();
				closeContextMenu();
			}}
		></button>
	{/if}

	<RowDetailDrawer
		open={detailOpen}
		row={detailRow}
		{columns}
		rowNumber={detailRowIndex === null ? null : currentPage * pageSize + detailRowIndex + 1}
		title={detailTitle}
		{defaultSchema}
		canPrev={detailRowIndex !== null && detailRowIndex > 0}
		canNext={detailRowIndex !== null && detailRowIndex < displayData.length - 1}
		onPrev={() => stepRowDetails(-1)}
		onNext={() => stepRowDetails(1)}
		{onOpenReference}
		onClose={closeRowDetails}
	/>
</div>

<style>
	.data-grid-scroll {
		isolation: isolate;
		scrollbar-gutter: stable;
	}

	.data-grid-table th {
		letter-spacing: normal;
		text-transform: none;
	}

	.data-grid-table thead {
		position: -webkit-sticky;
		position: sticky;
		top: 0;
		z-index: 30;
		background: color-mix(in oklab, var(--surface-sunken) 62%, var(--surface-raised));
	}

	.data-grid-table .column-header-cell {
		background: color-mix(in oklab, var(--surface-sunken) 62%, var(--surface-raised));
	}

	.data-grid-table td.cell-selected {
		box-shadow: inset 0 0 0 1px color-mix(in oklab, var(--primary) 72%, transparent);
	}

	.data-grid-table .frozen-edge {
		position: -webkit-sticky;
		position: sticky;
		background: var(--surface-raised);
		background-clip: padding-box;
	}

	.data-grid-table .frozen-edge--left {
		left: 0;
		box-shadow: 1px 0 0 var(--border);
	}

	.data-grid-table .frozen-edge--right {
		right: 0;
		box-shadow: -1px 0 0 var(--border);
	}

	.data-grid-table thead .frozen-edge {
		z-index: 2;
		background: color-mix(in oklab, var(--surface-sunken) 62%, var(--surface-raised));
	}

	.data-grid-table tbody .frozen-edge {
		z-index: 3;
	}

	.data-grid-table tbody tr.data-row:not(.row-added):not(.row-updated):not(.row-deleted) {
		background: var(--surface-raised);
	}

	.data-grid-table
		tbody
		tr.data-row:nth-child(even):not(.row-added):not(.row-updated):not(.row-deleted) {
		background: color-mix(in oklab, var(--surface-sunken) 45%, var(--surface-raised));
	}

	.data-grid-table
		tbody
		tr.data-row:not(.row-added):not(.row-updated):not(.row-deleted)
		.frozen-edge {
		background: var(--surface-raised);
	}

	.data-grid-table
		tbody
		tr.data-row:nth-child(even):not(.row-added):not(.row-updated):not(.row-deleted)
		.frozen-edge {
		background: color-mix(in oklab, var(--surface-sunken) 45%, var(--surface-raised));
	}

	.data-grid-table tbody tr.row-added .frozen-edge {
		background: color-mix(in oklab, var(--success) 10%, var(--surface-raised));
	}

	.data-grid-table tbody tr.row-updated .frozen-edge {
		background: color-mix(in oklab, var(--warning) 10%, var(--surface-raised));
	}

	.data-grid-table tbody tr.row-deleted .frozen-edge {
		background: color-mix(in oklab, var(--danger) 10%, var(--surface-raised));
	}

	.data-grid-table tbody tr.data-row:hover {
		background: var(--surface-hover);
	}

	.data-grid-table tbody tr.data-row:hover .frozen-edge {
		background: var(--surface-hover);
	}

	.data-grid-table tbody tr.data-row[data-export-selected='true'] {
		background: color-mix(in srgb, var(--primary) 4%, var(--surface-raised));
	}

	.data-grid-table tbody tr.data-row[data-export-selected='true'] .frozen-edge {
		background: color-mix(in srgb, var(--primary) 4%, var(--surface-raised));
	}

	.data-grid-table tbody tr.data-row[data-selected='true'] {
		background: color-mix(in srgb, var(--primary) 8%, var(--surface-raised));
	}

	.data-grid-table tbody tr.data-row[data-selected='true'] .frozen-edge {
		background: color-mix(in srgb, var(--primary) 8%, var(--surface-raised));
	}
</style>
