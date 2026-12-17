import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';

async function repoFile(path) {
	return readFile(new URL(`../../${path}`, import.meta.url), 'utf8');
}

test('install scripts match GitHub Release artifact names and verify SHA256SUMS', async () => {
	const [sh, ps1, cmd, workflow] = await Promise.all([
		repoFile('scripts/install.sh'),
		repoFile('scripts/install.ps1'),
		repoFile('scripts/install.cmd'),
		repoFile('.github/workflows/release.yml')
	]);

	assert.match(
		workflow,
		/rollingthunder_\$\{VERSION\}_linux_\$\{\{ matrix\.arch \}\}|rollingthunder_\$\{VERSION\}_linux_amd64\.tar\.gz/
	);
	assert.match(workflow, /rollingthunder_\$\{VERSION\}_darwin_\$\{\{ matrix\.arch \}\}\.zip/);
	assert.match(workflow, /rollingthunder_\$\{version\}_windows_amd64_installer\.exe/);

	assert.match(sh, /rollingthunder_\$\{version\}_linux_\$\{arch\}\.tar\.gz/);
	assert.match(sh, /rollingthunder_\$\{version\}_darwin_\$\{arch\}\.zip/);
	assert.match(sh, /SHA256SUMS/);
	assert.match(sh, /sha256sum|shasum -a 256/);

	assert.match(ps1, /rollingthunder_\$\{Version\}_windows_amd64_installer\.exe/);
	assert.match(ps1, /SHA256SUMS/);
	assert.match(ps1, /Get-FileHash -Path \$InstallerPath -Algorithm SHA256/);

	assert.match(cmd, /scripts\/install\.ps1/);
	assert.match(cmd, /powershell -NoProfile -ExecutionPolicy Bypass/);
});
