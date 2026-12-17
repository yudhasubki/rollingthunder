import { APPLICATION } from '../config/application.ts';

type WailsService = Record<string, unknown>;

type WailsWindow = Window & {
	_wails?: {
		invoke?: unknown;
	};
	wails?: {
		invokeAsync?: unknown;
	};
	go?: {
		db?: {
			Service?: WailsService;
		};
	};
};

export const BACKEND_RESTART_MESSAGE = `${APPLICATION.name} was updated while this window was open. Quit the app completely, stop the old Wails process, and start it again.`;

export function hasBackendMethod(method: string): boolean {
	if (typeof window === 'undefined') return false;
	const runtimeWindow = window as WailsWindow;
	if (
		typeof runtimeWindow._wails?.invoke === 'function' ||
		typeof runtimeWindow.wails?.invokeAsync === 'function'
	) {
		return Boolean(method);
	}
	return typeof runtimeWindow.go?.db?.Service?.[method] === 'function';
}

export function isBackendVersionMismatch(error: unknown): boolean {
	const message =
		error instanceof Error
			? error.message
			: typeof error === 'string'
				? error
				: String(error || '');
	const lower = message.toLowerCase();
	return (
		message.includes('is not a function') ||
		message.includes('cannot unmarshal object into Go value of type []db.SavedConnection') ||
		lower.includes('method not found') ||
		lower.includes('unknown method') ||
		lower.includes('binding not found')
	);
}
