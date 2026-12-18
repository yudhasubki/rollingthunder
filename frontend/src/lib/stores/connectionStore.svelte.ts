import {
	SwitchConnection,
	GetActiveConnections,
	DisconnectConnection
} from '$lib/bindings/rollingthunder/internal/db/service';
import { tabsStore } from '$lib/stores/tabs.svelte';
import { resetSchemaInfo } from '$lib/stores/schema.svelte';
import { clearCachedCapabilities } from '$lib/stores/capabilities.svelte';
import { getConnectionWorkspaceKey } from '$lib/tabs/persistence';
import type { database } from '$lib/bindings/models';

// Types
export interface ConnectionInfo {
	id: string;
	name: string;
	driver: string;
	database: string;
	host: string;
	profileId?: string;
	environment: string;
	accessMode: string;
	readOnly: boolean;
	writeUnlocked: boolean;
	sshTunnel: boolean;
	isActive: boolean;
	health?: database.ConnectionHealth;
}

// State - exported for direct reactive access
export const connectionState = $state({
	connections: [] as ConnectionInfo[],
	activeConnection: null as ConnectionInfo | null,
	isLoaded: false
});

// Functions
export async function refreshConnections() {
	try {
		const res = await GetActiveConnections();
		// Always update - use empty array if no data
		connectionState.connections = res.data || [];
		connectionState.activeConnection = connectionState.connections.find((c) => c.isActive) || null;
		tabsStore.setActiveConnection(
			connectionState.activeConnection?.id ?? null,
			connectionState.activeConnection
				? getConnectionWorkspaceKey(connectionState.activeConnection)
				: undefined
		);
		connectionState.isLoaded = true;
	} catch (e) {
		console.error('Failed to get active connections:', e);
		connectionState.isLoaded = true;
	}
}

export async function switchToConnection(connectionId: string) {
	try {
		const res = await SwitchConnection(connectionId);
		if (res.data) {
			await refreshConnections();
			return true;
		}
	} catch (e) {
		console.error('Failed to switch connection:', e);
	}
	return false;
}

export async function removeConnection(connectionId: string) {
	try {
		const res = await DisconnectConnection(connectionId);
		if (res.data) {
			tabsStore.removeWorkspace(connectionId);
			resetSchemaInfo(connectionId);
			clearCachedCapabilities(connectionId);
			await refreshConnections();
			return true;
		}
	} catch (e) {
		console.error('Failed to disconnect:', e);
	}
	return false;
}

// Convenience export for backward compatibility
export const connectionStore = {
	get connections() {
		return connectionState.connections;
	},
	get activeConnection() {
		return connectionState.activeConnection;
	},
	get isLoaded() {
		return connectionState.isLoaded;
	},
	refreshConnections,
	switchToConnection,
	removeConnection,
	disconnectConnection: removeConnection
};
