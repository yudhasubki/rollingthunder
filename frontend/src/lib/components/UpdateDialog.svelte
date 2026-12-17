<script lang="ts">
	import { onDestroy, onMount, tick } from 'svelte';
	import {
		AlertCircle,
		ArrowRight,
		CheckCircle2,
		Download,
		ExternalLink,
		Loader2,
		RefreshCw,
		X
	} from 'lucide-svelte';
	import {
		CancelUpdate,
		CheckForUpdates,
		GetUpdateProgress,
		InstallUpdate
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { Browser } from '@wailsio/runtime';
	import { focusTrap } from '$lib/actions/focusTrap';
	import { hasBackendMethod } from '$lib/wails/backendCompatibility';
	import {
		UPDATE_DOWNLOAD_DELAY_MS,
		UPDATE_REMINDER_DELAY_MS,
		UPDATE_SNOOZE_STORAGE_KEY,
		canCancelUpdateStage,
		createUpdateSnooze,
		displayVersion,
		formatUpdateBytes,
		isUpdateSnoozed
	} from '$lib/update/notification';
	import { APPLICATION } from '$lib/config/application';
	import { updateStatus } from '$lib/stores/status.svelte';

	interface UpdateInfo {
		currentVersion: string;
		latestVersion: string;
		name: string;
		releaseNotes: string;
		releaseUrl: string;
		publishedAt: string;
		canInstall: boolean;
		assetName: string;
		assetSize: number;
	}

	type InstallPhase = 'ready' | 'installing' | 'restarting' | 'error';

	interface InstallProgressState {
		stage: string;
		message: string;
		downloadedBytes: number;
		totalBytes: number;
		percent: number;
	}

	interface InstallErrorState {
		title: string;
		detail: string;
		hint: string;
	}

	let open = $state(false);
	let update = $state<UpdateInfo | null>(null);
	let heading = $state<HTMLHeadingElement | null>(null);
	let phase = $state<InstallPhase>('ready');
	let progress = $state<InstallProgressState>({
		stage: 'idle',
		message: '',
		downloadedBytes: 0,
		totalBytes: 0,
		percent: 0
	});
	let installMessage = $state('');
	let relaunched = $state(true);
	let installError = $state<InstallErrorState | null>(null);
	let cancelling = $state(false);
	let pollTimer: ReturnType<typeof setInterval> | null = null;

	const canAutoInstall = $derived(Boolean(update?.canInstall) && hasBackendMethod('InstallUpdate'));
	const canDismiss = $derived(phase !== 'installing');
	const canCancel = $derived(
		phase === 'installing' && !cancelling && canCancelUpdateStage(progress.stage)
	);

	let checkingManual = $state(false);

	onMount(() => {
		if (hasBackendMethod('CheckForUpdates')) {
			void checkForUpdates(false);
		}
		const handleManualCheck = () => {
			if (hasBackendMethod('CheckForUpdates')) {
				void checkForUpdates(true);
			}
		};
		window.addEventListener('check-for-updates', handleManualCheck);
		return () => window.removeEventListener('check-for-updates', handleManualCheck);
	});

	onDestroy(() => {
		stopProgressPolling();
	});

	function stopProgressPolling(): void {
		if (pollTimer !== null) {
			clearInterval(pollTimer);
			pollTimer = null;
		}
	}

	async function pollUpdateProgress(): Promise<void> {
		if (!hasBackendMethod('GetUpdateProgress')) return;
		try {
			const response = await GetUpdateProgress();
			const state = response.data;
			if (!state) return;
			progress = {
				stage: state.stage || 'downloading',
				message: state.message || '',
				downloadedBytes: state.downloadedBytes || 0,
				totalBytes: state.totalBytes || update?.assetSize || 0,
				percent: Math.max(0, Math.min(100, state.percent || 0))
			};
		} catch {
			// Best-effort UI progress poll.
		}
	}

	async function checkForUpdates(manual = false): Promise<void> {
		if (manual && checkingManual) return;
		if (manual) {
			checkingManual = true;
			updateStatus('Checking for updates...', 'info');
		}
		try {
			const response = await CheckForUpdates();
			const result = response.data;
			if (response.errors?.length) {
				if (manual) {
					updateStatus(response.errors[0]?.detail || 'Could not check for updates', 'error');
				}
				return;
			}
			if (!result?.available || !result.latestVersion || !result.releaseUrl) {
				if (manual) {
					const ver = result?.currentVersion ? ` ${displayVersion(result.currentVersion)}` : '';
					updateStatus(`${APPLICATION.name}${ver} is up to date`, 'success');
				}
				return;
			}
			if (!manual && isUpdateSnoozed(storedSnooze(), result.latestVersion)) {
				return;
			}

			update = {
				currentVersion: result.currentVersion || '',
				latestVersion: result.latestVersion,
				name: result.name || `${APPLICATION.name} ${displayVersion(result.latestVersion)}`,
				releaseNotes: result.releaseNotes || '',
				releaseUrl: result.releaseUrl,
				publishedAt: result.publishedAt || '',
				canInstall: Boolean(result.canInstall),
				assetName: result.assetName || '',
				assetSize: result.assetSize || 0
			};
			phase = 'ready';
			installError = null;
			open = true;
			await tick();
			heading?.focus();
		} catch (error) {
			if (manual) {
				updateStatus(
					error instanceof Error ? error.message : 'Could not check for updates',
					'error'
				);
			}
			// Automatic update checks are best-effort and must never interrupt the database workflow.
		} finally {
			if (manual) {
				checkingManual = false;
			}
		}
	}

	async function startInstall(): Promise<void> {
		if (!update || phase === 'installing') return;
		phase = 'installing';
		installError = null;
		cancelling = false;
		progress = {
			stage: 'checking',
			message: 'Preparing update...',
			downloadedBytes: 0,
			totalBytes: update.assetSize || 0,
			percent: 0
		};

		stopProgressPolling();
		pollTimer = setInterval(() => {
			void pollUpdateProgress();
		}, 200);

		try {
			const response = await InstallUpdate();
			stopProgressPolling();
			if (response.errors?.length) {
				const firstError = response.errors[0];
				if (firstError?.title === 'Update cancelled') {
					phase = 'ready';
					installError = null;
					return;
				}
				phase = 'error';
				installError = {
					title: firstError?.title || 'Could not install update',
					detail: firstError?.detail || 'The update did not complete.',
					hint: firstError?.hint || 'Retry or download the release manually in your browser.'
				};
				return;
			}

			const result = response.data;
			progress = {
				stage: 'completed',
				message: result?.message || 'Update installed. Restarting...',
				downloadedBytes: update.assetSize || progress.downloadedBytes,
				totalBytes: update.assetSize || progress.totalBytes,
				percent: 100
			};
			installMessage =
				result?.message ||
				`Updated to ${displayVersion(update.latestVersion)}. Restarting ${APPLICATION.name}...`;
			relaunched = result?.relaunched ?? true;
			phase = 'restarting';
		} catch (error) {
			stopProgressPolling();
			phase = 'error';
			installError = {
				title: 'Could not install update',
				detail: error instanceof Error ? error.message : 'Unexpected update error.',
				hint: 'Retry or download the release manually in your browser.'
			};
		} finally {
			cancelling = false;
			stopProgressPolling();
		}
	}

	async function cancelInstall(): Promise<void> {
		if (!canCancel || !hasBackendMethod('CancelUpdate')) return;
		cancelling = true;
		try {
			await CancelUpdate();
		} catch {
			cancelling = false;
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
		if (!canDismiss) return;
		if (update) {
			saveSnooze(update.latestVersion, delay);
		}
		open = false;
	}

	function openRelease(): void {
		if (!update) return;
		saveSnooze(update.latestVersion, UPDATE_DOWNLOAD_DELAY_MS);
		void Browser.OpenURL(update.releaseUrl);
		if (canDismiss) {
			open = false;
		}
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
		if (open && canDismiss && event.key === 'Escape') {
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
			disabled={!canDismiss}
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
					{#if phase === 'restarting'}
						<CheckCircle2 class="text-success mt-0.5 h-5 w-5 shrink-0" />
					{:else if phase === 'error'}
						<AlertCircle class="text-destructive mt-0.5 h-5 w-5 shrink-0" />
					{:else if phase === 'installing'}
						<Loader2 class="text-primary mt-0.5 h-5 w-5 shrink-0 animate-spin" />
					{:else}
						<Download class="text-primary mt-0.5 h-5 w-5 shrink-0" />
					{/if}
					<div class="min-w-0 flex-1">
						<div class="text-primary text-[11px] font-semibold">
							{#if phase === 'installing'}
								Installing update
							{:else if phase === 'restarting'}
								Update ready
							{:else if phase === 'error'}
								Update failed
							{:else}
								Update available
							{/if}
						</div>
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
							{#if phase === 'installing'}
								Verified with SHA-256 before replacing your installed build.
							{:else if phase === 'restarting'}
								{installMessage}
							{:else}
								A newer {APPLICATION.name} build is ready on GitHub Releases.
							{/if}
						</p>
					</div>
					{#if canDismiss}
						<button
							type="button"
							class="rt-toolbar-button h-8 w-8 cursor-pointer"
							onclick={() => snooze()}
							aria-label="Remind me tomorrow"
						>
							<X class="h-4 w-4" />
						</button>
					{/if}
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
						<div class="text-primary text-[11px] font-medium">
							Available{#if update.assetSize > 0}
								<span class="text-muted-foreground font-normal">
									({formatUpdateBytes(update.assetSize)})
								</span>
							{/if}
						</div>
						<div class="text-primary mt-0.5 font-mono text-[13px] font-semibold">
							{displayVersion(update.latestVersion)}
						</div>
					</div>
				</div>

				{#if phase === 'installing'}
					<div
						class="space-y-2 rounded-md border bg-[var(--surface-sunken)] p-4"
						aria-live="polite"
					>
						<div class="flex items-center justify-between gap-2 text-[12px]">
							<span class="font-medium">
								{progress.message || 'Downloading update...'}
							</span>
							<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
								{#if progress.totalBytes > 0}
									{formatUpdateBytes(progress.downloadedBytes)} / {formatUpdateBytes(
										progress.totalBytes
									)}
								{:else}
									{progress.percent}%
								{/if}
							</span>
						</div>
						<div
							class="bg-muted h-2 overflow-hidden rounded-full"
							role="progressbar"
							aria-label="Update installation progress"
							aria-valuemin={0}
							aria-valuemax={100}
							aria-valuenow={progress.percent}
						>
							<div
								class="bg-primary h-full transition-[width] duration-150"
								style={`width: ${progress.percent}%`}
							></div>
						</div>
					</div>
				{:else if phase === 'restarting'}
					<div
						class="bg-success-soft text-success-foreground border-success/30 rounded-md border px-4 py-3 text-[12px] leading-relaxed"
						aria-live="polite"
					>
						{installMessage}
					</div>
				{:else if phase === 'error' && installError}
					<div
						class="bg-destructive-soft text-destructive-foreground border-destructive/30 space-y-1 rounded-md border px-4 py-3 text-[12px] leading-relaxed"
						role="alert"
					>
						<div class="font-semibold">{installError.title}</div>
						<div>{installError.detail}</div>
						{#if installError.hint}
							<div class="opacity-85">{installError.hint}</div>
						{/if}
					</div>
				{/if}

				{#if update.releaseNotes && phase !== 'restarting'}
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
					{#if phase === 'installing'}
						<p class="text-muted-foreground max-w-64 text-[11px] leading-relaxed">
							{#if canCancel}
								You can cancel while downloading. Your current app stays untouched.
							{:else}
								Applying verified update. Please wait a moment.
							{/if}
						</p>
						<div class="flex shrink-0 items-center gap-2">
							<button
								type="button"
								class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium disabled:cursor-not-allowed disabled:opacity-50"
								onclick={cancelInstall}
								disabled={!canCancel}
							>
								{cancelling ? 'Cancelling...' : 'Cancel'}
							</button>
						</div>
					{:else if phase === 'restarting'}
						<p class="text-muted-foreground text-[11px] leading-relaxed">
							{relaunched
								? 'Closing this window to launch the new version.'
								: 'Close and reopen the app to use the updated version.'}
						</p>
						{#if !relaunched}
							<button
								type="button"
								class="rt-primary-button inline-flex h-8 cursor-pointer items-center rounded-md px-3.5 text-[12px] font-semibold"
								onclick={() => (open = false)}
							>
								Close
							</button>
						{/if}
					{:else if phase === 'error'}
						<button
							type="button"
							class="rt-toolbar-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
							onclick={openRelease}
						>
							Download in browser
							<ExternalLink class="h-3 w-3 opacity-75" />
						</button>
						<div class="flex shrink-0 items-center gap-2">
							<button
								type="button"
								class="rt-toolbar-button h-8 cursor-pointer px-3 text-[12px] font-medium"
								onclick={() => snooze()}
							>
								Later
							</button>
							{#if canAutoInstall}
								<button
									type="button"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold"
									onclick={startInstall}
								>
									<RefreshCw class="h-3.5 w-3.5" />
									Try again
								</button>
							{/if}
						</div>
					{:else if canAutoInstall}
						<button
							type="button"
							class="text-muted-foreground hover:text-foreground inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium underline-offset-4 hover:underline"
							onclick={openRelease}
						>
							View on GitHub
							<ExternalLink class="h-3 w-3" />
						</button>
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
								onclick={startInstall}
							>
								<Download class="h-3.5 w-3.5" />
								Install &amp; restart
							</button>
						</div>
					{:else}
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
					{/if}
				</div>
			</div>
		</div>
	</div>
{/if}
