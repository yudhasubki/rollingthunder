import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import test from 'node:test';

const sourceRoot = new URL('../src/', import.meta.url);

async function svelteFiles(directory = sourceRoot) {
	const entries = await readdir(directory, { withFileTypes: true });
	const files = [];
	for (const entry of entries) {
		const child = new URL(`${entry.name}${entry.isDirectory() ? '/' : ''}`, directory);
		if (entry.isDirectory()) {
			if (child.pathname.includes('/lib/bindings/')) continue;
			files.push(...(await svelteFiles(child)));
		} else if (entry.name.endsWith('.svelte')) {
			files.push(child);
		}
	}
	return files;
}

test('UI components avoid glassmorphism blur and ambient blur orbs', async () => {
	for (const file of await svelteFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(content, /backdrop-blur/, `${file.pathname} uses backdrop-blur`);
		assert.doesNotMatch(content, /\bblur-(?:xl|2xl|3xl)\b/, `${file.pathname} uses ambient blur`);
	}
});

test('UI typography enforces an accessible minimum size floor of 10px+', async () => {
	for (const file of await svelteFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(
			content,
			/text-\[[6-9]px\]/,
			`${file.pathname} contains microscopic text under 10px`
		);
	}
});

test('soft status surfaces always pair with high-contrast -foreground text tokens', async () => {
	const lowContrastSoft =
		/bg-(?:success|warning|danger|info)-soft[^"'`]*\btext-(?:success|warning|danger|info)(?!-foreground)\b/;
	for (const file of await svelteFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(
			content,
			lowContrastSoft,
			`${file.pathname} pairs a soft status background with a non-foreground status text token`
		);
	}
});

test('UI components avoid wide-tracked uppercase headers, em dashes, and removed empty-grid classes', async () => {
	const wideTrackedCaps =
		/tracking-\[0\.(?:0[89]|1[0-9])em\][^"'`]*\buppercase\b|\buppercase\b[^"'`]*tracking-\[0\.(?:0[89]|1[0-9])em\]/;
	for (const file of await svelteFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(
			content,
			wideTrackedCaps,
			`${file.pathname} uses decorative wide-tracked uppercase text`
		);
		assert.doesNotMatch(content, /—/, `${file.pathname} contains an em dash`);
		assert.doesNotMatch(
			content,
			/rt-empty-grid/,
			`${file.pathname} references removed rt-empty-grid`
		);
	}
});

test('UI components avoid generic AI Bot icons, decorative BrandWordmark dots, and div role="button"', async () => {
	for (const file of await svelteFiles()) {
		const content = await readFile(file, 'utf8');
		assert.doesNotMatch(content, /\bBot\b/, `${file.pathname} uses generic AI Bot icon`);
		assert.doesNotMatch(content, /role="button"/, `${file.pathname} uses non-native role="button"`);
	}
	const wordmark = await readFile(
		new URL('../src/lib/components/ui/BrandWordmark.svelte', import.meta.url),
		'utf8'
	);
	assert.doesNotMatch(wordmark, /rounded-full/, 'BrandWordmark must not render a decorative dot');
});
