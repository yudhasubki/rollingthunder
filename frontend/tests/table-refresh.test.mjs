import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

async function source(path) {
	return readFile(new URL(`../${path}`, import.meta.url), 'utf8');
}

test('table data refresh reloads the active view without resetting its query state', async () => {
	const content = await source('src/lib/components/TableContent.svelte');

	assert.match(content, /let dataRefreshRevision = \$state\(0\)/);
	assert.match(content, /const refreshRevision = dataRefreshRevision/);
	assert.match(content, /const loadKey = `[^`]*\$\{refreshRevision\}`/);
	assert.match(content, /function refreshData\(\)\s*\{[^}]*dataRefreshRevision \+= 1/s);
	assert.match(content, /onRefresh=\{refreshData\}/);
});

test('data grid exposes an accessible refresh action with loading feedback', async () => {
	const grid = await source('src/lib/components/database/DataGrid.svelte');

	assert.match(grid, /onRefresh\?: \(\) => void/);
	assert.match(grid, /aria-label=\{loading \? 'Refreshing table data' : 'Refresh table data'\}/);
	assert.match(grid, /disabled=\{loading\}/);
	assert.match(grid, /<RefreshCw class="h-3 w-3 \{loading \? 'animate-spin' : ''\}" \/>/);
	assert.match(grid, /Staged edits are preserved/);
});
