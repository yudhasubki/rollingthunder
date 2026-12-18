import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import test from 'node:test';

async function readSource(path) {
	return readFile(new URL(`../${path}`, import.meta.url), 'utf8');
}

async function listSourceFiles(directory = new URL('../src/', import.meta.url)) {
	const entries = await readdir(directory, { withFileTypes: true });
	const files = [];
	for (const entry of entries) {
		const child = new URL(`${entry.name}${entry.isDirectory() ? '/' : ''}`, directory);
		if (entry.isDirectory()) {
			if (child.pathname.includes('/lib/bindings/')) continue;
			files.push(...(await listSourceFiles(child)));
		} else if (entry.name.endsWith('.svelte') || entry.name.endsWith('.ts')) {
			files.push(child);
		}
	}
	return files;
}

test('connection manager supports SSH config import and native SSH file pickers', async () => {
	const manager = await readSource('src/lib/components/ConnectionManagerModal.svelte');
	assert.match(manager, /ListSSHConfigHosts/);
	assert.match(manager, /ChooseSSHPrivateKeyFile/);
	assert.match(manager, /ChooseSSHKnownHostsFile/);
	assert.match(manager, /Import from ~\/\.ssh\/config/);
	assert.match(manager, /Browse for SSH private key/);
	assert.match(manager, /Browse for SSH known_hosts file/);
});

test('connections sidebar, welcome canvas, and workspace chrome surface SSH tunnel status clearly', async () => {
	const [connectionsSidebar, welcomeCanvas, header, statusBar, rail] = await Promise.all([
		readSource('src/lib/components/layout/ConnectionsSidebar.svelte'),
		readSource('src/lib/components/layout/WelcomeCanvas.svelte'),
		readSource('src/lib/components/layout/AppHeader.svelte'),
		readSource('src/lib/components/layout/AppStatusBar.svelte'),
		readSource('src/lib/components/layout/ConnectionPanel.svelte')
	]);

	assert.match(connectionsSidebar, /profile\.config\.sshEnabled/);
	assert.match(welcomeCanvas, /profile\.config\.sshEnabled/);
	assert.match(header, /activeConnection\.sshTunnel/);
	assert.match(statusBar, /activeConnection\?\.sshTunnel/);
	assert.match(rail, /connection\.sshTunnel/);
});

test('antislop hygiene: no em dashes, decorative grid, or missing base interactive cursors', async () => {
	const styles = await readSource('src/app.css');
	assert.match(styles, /button:not\(:disabled\)[\s\S]*?cursor:\s*pointer;/);
	assert.match(styles, /button:disabled[\s\S]*?cursor:\s*not-allowed;/);
	assert.doesNotMatch(styles, /\.rt-empty-grid/);
	assert.doesNotMatch(styles, /\/\*\s*={3,}/);

	for (const file of await listSourceFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(content, /—/, `${file.pathname} contains a forbidden em dash`);
	}
});
