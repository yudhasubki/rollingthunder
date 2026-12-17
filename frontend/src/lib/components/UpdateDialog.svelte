<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { ArrowRight, Download, ExternalLink, X } from 'lucide-svelte';
	import { CheckForUpdates } from '$lib/bindings/rollingthunder/internal/db/service';
	import { Browser } from '@wailsio/runtime';
	import { focusTrap } from '$lib/actions/focusTrap';
	import { hasBackendMethod } from '$lib/wails/backendCompatibility';
	import {
		UPDATE_DOWNLOAD_DELAY_MS,
		UPDATE_REMINDER_DELAY_MS,
		UPDATE_SNOOZE_STORAGE_KEY,
		createUpdateSnooze,
		displayVersion,
		isUpdateSnoozed
	} from '$lib/update/notification';
	import { APPLICATION } from '$lib/config/application';

	interface UpdateInfo {
		currentVersion: string;
		latestVersion: string;
		name: string;
		releaseNotes: string;
		releaseUrl: string;
		publishedAt: string;
	}

	let open = $state(false);
	let update = $state<UpdateInfo | null>(null);
	let heading = $state<HTMLHeadingElement | null>(null);

	onMount(() => {
		if (hasBackendMethod('CheckForUpdates')) {
			void checkForUpdates();
		}
	});

	async function checkForUpdates(): Promise<void> {
		try {
			const response = await CheckForUpdates();
			const result = response.data;
			if (
				response.errors?.length ||
				!result?.available ||
				!result.latestVersion ||
				!result.releaseUrl
			) {
				return;
			}
			if (isUpdateSnoozed(storedSnooze(), result.latestVersion)) {
				return;
			}

			update = {
				currentVersion: result.currentVersion || '',
				latestVersion: result.latestVersion,
				name: result.name || `${APPLICATION.name} ${displayVersion(result.latestVersion)}`,
				releaseNotes: result.releaseNotes || '',
				releaseUrl: result.releaseUrl,
				publishedAt: result.publishedAt || ''
			};
			open = true;
			await tick();
			heading?.focus();
		} catch {
			// Update checks are best-effort and must never interrupt the database workflow.
		}
	}

	function storedSnooze(): string | null {
		try {
			return localStorage.getItem(UPDATE_SNOOZE_STORAGE_KEY);
		} catch {
			return null;
		}
	}

	function saveSnooze(version: string, delay: number): void {
		try {
			localStorage.setItem(UPDATE_SNOOZE_STORAGE_KEY, createUpdateSnooze(version, delay));
		} catch {
			// Storage availability must not prevent closing or downloading an update.
		}
	}

	function snooze(delay = UPDATE_REMINDER_DELAY_MS): void {
		if (update) {
			saveSnooze(update.latestVersion, delay);
		}
		open = false;
	}

	function openRelease(): void {
		if (!update) return;
		saveSnooze(update.latestVersion, UPDATE_DOWNLOAD_DELAY_MS);
		void Browser.OpenURL(update.releaseUrl);
		open = false;
	}

	function publishedLabel(value: string): string {
		if (!value) return '';
		const publishedAt = new Date(value);
		if (Number.isNaN(publishedAt.getTime())) return '';
		return new Intl.DateTimeFormat(undefined, {
			year: 'numeric',
			month: 'short',
			day: 'numeric'
		}).format(publishedAt);
	}

	function handleKeydown(event: KeyboardEvent): void {
		if (open && event.key === 'Escape') {
			snooze();
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open && update}
	<div class="fixed inset-0 z-[170] flex items-center justify-center p-5">
		<button
			type="button"
			class="bg-overlay/50 absolute inset-0 cursor-default"
			onclick={() => snooze()}
			aria-label="Remind me about this update tomorrow"
		></button>

		<div
			use:focusTrap
			class="rt-popover relative w-full max-w-[540px] overflow-hidden rounded-lg"
			role="dialog"
			aria-modal="true"
			aria-labelledby="update-dialog-title"
			aria-describedby="update-dialog-description"
		>
			<header class="border-b px-5 py-4">
				<div class="flex items-start gap-3">
					<Download class="text-primary mt-0.5 h-5 w-5 shrink-0" />
					<div class="min-w-0 flex-1">
						<div class="text-primary text-[11px] font-semibold">Update available</div>
						<h2
							id="update-dialog-title"
							bind:this={heading}
							tabindex="-1"
							class="mt-0.5 text-[15px] font-bold tracking-[-0.01em] outline-none"
						>
							{update.name}
						</h2>
						<p
							id="update-dialog-description"
							class="text-muted-foreground mt-1 text-[12px] leading-relaxed"
						>
							A newer {APPLICATION.name} build is ready on GitHub Releases.
						</p>
					</div>
					<button
						type="button"
						class="rt-toolbar-button h-8 w-8 cursor-pointer"
						onclick={() => snooze()}
						aria-label="Remind me tomorrow"
					>
						<X class="h-4 w-4" />
					</button>
				</div>
			</header>

			<div class="space-y-4 p-5">
				<div class="flex items-center gap-3 rounded-md border bg-[var(--surface-sunken)] px-4 py-3">
					<div class="min-w-0 flex-1">
						<div class="text-muted-foreground text-[11px] font-medium">Installed</div>
						<div class="mt-0.5 font-mono text-[13px] font-semibold">
							{displayVersion(update.currentVersion)}
						</div>
					</div>
					<ArrowRight class="text-muted-foreground h-4 w-4 shrink-0" />
					<div class="min-w-0 flex-1 text-right">
						<div class="text-primary text-[11px] font-medium">Available</div>
						<div class="text-primary mt-0.5 font-mono text-[13px] font-semibold">
							{displayVersion(update.latestVersion)}
						</div>
					</div>
				</div>

				{#if update.releaseNotes}
					<section class="overflow-hidden rounded-md border">
						<div class="flex items-center justify-between border-b px-3.5 py-2.5">
							<span class="text-[12px] font-semibold">Release notes</span>
							{#if publishedLabel(update.publishedAt)}
								<span class="text-muted-foreground text-[11px]">
									{publishedLabel(update.publishedAt)}
								</span>
							{/if}
						</div>
						<div
							class="text-muted-foreground max-h-36 overflow-y-auto px-3.5 py-3 text-[12px] leading-relaxed whitespace-pre-wrap"
						>
							{update.releaseNotes}
						</div>
					</section>
				{/if}

				<div class="flex items-center justify-between gap-3">
					<p class="text-muted-foreground max-w-64 text-[11px] leading-relaxed">
						The download opens in your browser. Installation stays under your control.
					</p>
					<div class="flex shrink-0 items-center gap-2">
						<button
							type="button"
							class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
							onclick={() => snooze()}
						>
							Remind me tomorrow
						</button>
						<button
							type="button"
							class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold"
							onclick={openRelease}
						>
							<Download class="h-3.5 w-3.5" />
							Download update
							<ExternalLink class="h-3 w-3 opacity-75" />
						</button>
					</div>
				</div>
			</div>
		</div>
	</div>
{/if}
