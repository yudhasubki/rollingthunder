import { GetMCPGovernanceState } from '$lib/bindings/rollingthunder/internal/db/service';

let pendingCount = $state(0);
let subscribers = 0;
let pollTimer: ReturnType<typeof setInterval> | null = null;
let inFlight: Promise<void> | null = null;

async function refresh(): Promise<void> {
	if (inFlight) return inFlight;
	inFlight = (async () => {
		try {
			const res = await GetMCPGovernanceState();
			if (!res.errors?.length && res.data) {
				pendingCount = res.data.pendingCount || 0;
			}
		} catch {
			// Ignore polling errors when backend is unavailable
		} finally {
			inFlight = null;
		}
	})();
	return inFlight;
}

function subscribe(): () => void {
	subscribers += 1;
	if (subscribers === 1) {
		void refresh();
		pollTimer = globalThis.setInterval(() => {
			if (typeof document !== 'undefined' && document.hidden) return;
			void refresh();
		}, 8000);
	}
	return () => {
		subscribers = Math.max(0, subscribers - 1);
		if (subscribers === 0 && pollTimer !== null) {
			globalThis.clearInterval(pollTimer);
			pollTimer = null;
		}
	};
}

export const mcpStatusStore = {
	get pendingCount() {
		return pendingCount;
	},
	refresh,
	subscribe
};
