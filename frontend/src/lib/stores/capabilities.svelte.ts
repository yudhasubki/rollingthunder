import { GetCapabilities } from '$lib/bindings/rollingthunder/internal/db/service';
import type { database, response } from '$lib/bindings/models';

const cache = new Map<string, database.Capabilities>();
const inFlight = new Map<string, Promise<response.BaseResponse<database.Capabilities>>>();

export async function getCachedCapabilities(
	connectionId: string,
	force = false
): Promise<response.BaseResponse<database.Capabilities>> {
	if (!connectionId) {
		return { errors: [], data: null } as unknown as response.BaseResponse<database.Capabilities>;
	}
	if (!force) {
		const cached = cache.get(connectionId);
		if (cached) {
			return { errors: [], data: cached } as response.BaseResponse<database.Capabilities>;
		}
		const pending = inFlight.get(connectionId);
		if (pending) return pending;
	}

	const promise = GetCapabilities(connectionId)
		.then((res) => {
			if (!res.errors?.length && res.data) {
				cache.set(connectionId, res.data);
			}
			return res;
		})
		.finally(() => {
			inFlight.delete(connectionId);
		});

	inFlight.set(connectionId, promise);
	return promise;
}

export function clearCachedCapabilities(connectionId?: string): void {
	if (!connectionId) {
		cache.clear();
		inFlight.clear();
		return;
	}
	cache.delete(connectionId);
	inFlight.delete(connectionId);
}
