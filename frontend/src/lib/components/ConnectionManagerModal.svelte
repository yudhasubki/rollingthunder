<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Connect,
		ConnectWithProfile,
		TestConnection,
		ChooseOracleTNSFile,
		ChooseOracleWalletDirectory,
		ChooseSQLiteDatabaseFile,
		ChooseSSHKnownHostsFile,
		ChooseSSHPrivateKeyFile,
		ClearConnectionOracleWalletPassword,
		ClearConnectionPassword,
		ClearConnectionSSHCredentials,
		DeleteConnection,
		GetSavedConnections,
		ListSSHConfigHosts,
		SaveConnection,
		UpdateConnection
	} from '$lib/bindings/rollingthunder/internal/db/service';
	import { hasBackendMethod } from '$lib/wails/backendCompatibility';
	import {
		CONNECTION_TIMEOUT_SECONDS,
		cancelConnectionAttempt,
		createConnectionAttemptID,
		startConnectionElapsedTimer
	} from '$lib/connection/attempt';
	import { parseConnectionURL } from '$lib/connection/urlParser';
	import { createServiceError } from '$lib/errors/service';
	import FilterCombobox from '$lib/components/ui/FilterCombobox.svelte';
	import FolderCombobox from '$lib/components/ui/FolderCombobox.svelte';
	import TagChipInput from '$lib/components/ui/TagChipInput.svelte';
	import DatabaseIcon from '$lib/components/ui/DatabaseIcon.svelte';
	import { database, db } from '$lib/bindings/models';
	import { connectionStore } from '$lib/stores/connectionStore.svelte';
	import { tabsStore } from '$lib/stores/tabs.svelte';
	import { updateStatus } from '$lib/stores/status.svelte';
	import { focusTrap } from '$lib/actions/focusTrap';
	import {
		APPLICATION,
		CONNECTION_ACCESS_MODES,
		CONNECTION_DEFAULTS,
		CONNECTION_ENVIRONMENTS,
		DATABASE_PROVIDERS,
		ORACLE_CONNECTION_MODES,
		SQL_SERVER_AUTH_MODES,
		SSH_AUTH_OPTIONS,
		SSL_OPTIONS,
		normalizeConnectionAccessMode,
		normalizeConnectionEnvironment,
		normalizeTLSModeForProvider,
		tlsModeAvailableForProvider,
		tlsModeVerifiesServerCertificate,
		type ConnectionAccessMode,
		type ConnectionEnvironment,
		type OracleConnectionMode,
		type ProviderId,
		type SQLServerAuthMode,
		type TLSMode
	} from '$lib/config/application';
	import {
		Activity,
		AlertCircle,
		ArrowLeft,
		Check,
		Eye,
		EyeOff,
		FilePlus2,
		FolderOpen,
		Link2,
		Loader2,
		Network,
		Play,
		Save,
		ShieldCheck,
		Trash2,
		Unplug,
		X
	} from 'lucide-svelte';

	type FormTab = 'general' | 'ssh' | 'tls' | 'safety';

	interface Props {
		open: boolean;
		onClose: () => void;
		onConnected?: () => void;
		initialProfileId?: string | null;
		startNew?: boolean;
		initialDriver?: ProviderId | null;
		initialShowUrlImport?: boolean;
	}

	let {
		open,
		onClose,
		onConnected = () => {},
		initialProfileId = null,
		startNew = false,
		initialDriver = null,
		initialShowUrlImport = false
	}: Props = $props();

	const providers = DATABASE_PROVIDERS;
	const sshAuthOptions = SSH_AUTH_OPTIONS.map((option) => ({ ...option }));
	const oracleConnectionModeOptions = ORACLE_CONNECTION_MODES.map((option) => ({ ...option }));
	const sqlServerAuthModeOptions = SQL_SERVER_AUTH_MODES.map(({ value, label }) => ({
		value,
		label
	}));

	let profiles = $state<db.SavedConnection[]>([]);
	let editingId = $state<string | null>(null);
	let activeTab = $state<FormTab>('general');
	let action = $state<'save' | 'test' | 'connect' | 'delete' | null>(null);
	let message = $state('');
	let messageLevel = $state<'info' | 'error' | 'success'>('info');
	let deleteConfirm = $state(false);
	let showPassword = $state(false);
	let hasStoredPassword = $state(false);
	let clearPasswordConfirm = $state(false);
	let sshEnabled = $state(false);
	let sshHost = $state('');
	let sshPort = $state(CONNECTION_DEFAULTS.sshPort);
	let sshUser = $state('');
	let sshAuthMode = $state('agent');
	let sshPrivateKeyPath = $state('');
	let sshKnownHostsPath = $state('');
	let sshHostKeyFingerprint = $state('');
	let sshPassword = $state('');
	let sshKeyPassphrase = $state('');
	let hasStoredSSHPassword = $state(false);
	let hasStoredSSHKeyPassphrase = $state(false);
	let showSSHSecret = $state(false);
	let clearSSHCredentialsConfirm = $state(false);
	let sshConfigHosts = $state<database.SSHConfigHost[]>([]);
	let selectedSSHConfigAlias = $state('');
	let oracleConnectionMode = $state<OracleConnectionMode>(CONNECTION_DEFAULTS.oracleConnectionMode);
	let oracleTnsConfigPath = $state('');
	let oracleTnsAlias = $state('');
	let oracleTnsAliases = $state<string[]>([]);
	let oracleWalletPath = $state('');
	let oracleWalletHasAutoLogin = $state(false);
	let oracleWalletPasswordRequired = $state(false);
	let oracleWalletPassword = $state('');
	let hasStoredOracleWalletPassword = $state(false);
	let showOracleWalletPassword = $state(false);
	let clearOracleWalletPasswordConfirm = $state(false);
	let sqlServerAuthMode = $state<SQLServerAuthMode>(CONNECTION_DEFAULTS.sqlServerAuthMode);
	let loadedSQLServerAuthMode = $state<SQLServerAuthMode>(CONNECTION_DEFAULTS.sqlServerAuthMode);
	let loadedProvider = $state<ProviderId | ''>('');
	let sqlServerEntraClientId = $state('');
	let sqlServerEntraTenantId = $state('');
	let loadedForOpen = $state(false);
	let connectionAttemptID = $state<string | null>(null);
	let connectionElapsedSeconds = $state(0);
	let cancellingConnection = $state(false);
	let stopConnectionElapsedTimer: (() => void) | null = null;

	let connectionName = $state('');
	let connectionEnvironment = $state<ConnectionEnvironment>(CONNECTION_DEFAULTS.environment);
	let accessMode = $state<ConnectionAccessMode>(CONNECTION_DEFAULTS.accessMode);
	let accessModeTouched = $state(false);
	let folder = $state('');
	let tags = $state<string[]>([]);
	let host = $state(CONNECTION_DEFAULTS.host);
	let port = $state(
		DATABASE_PROVIDERS.find((item) => item.id === CONNECTION_DEFAULTS.provider)?.defaultPort ?? ''
	);
	let username = $state('');
	let password = $state('');
	let databaseName = $state('');
	let sslMode = $state<TLSMode>(CONNECTION_DEFAULTS.sslMode);
	let sslRootCert = $state('');
	let sslCert = $state('');
	let sslKey = $state('');
	let provider = $state<ProviderId | ''>('');
	let importUrlText = $state('');
	let showUrlImport = $state(false);

	const existingFolders = $derived.by(() => {
		const list: string[] = [];
		for (const p of profiles) {
			if (p.config.folder?.trim()) list.push(p.config.folder.trim());
		}
		return list;
	});

	const existingTags = $derived.by(() => {
		const list: string[] = [];
		for (const p of profiles) {
			for (const tag of p.config.tags || []) {
				if (tag.trim()) list.push(tag.trim());
			}
		}
		return list;
	});

	const oracleUsesTNS = $derived(provider === 'oracle' && oracleConnectionMode === 'tns');
	const oracleUsesWallet = $derived(provider === 'oracle' && Boolean(oracleWalletPath.trim()));
	const sqlServerIntegrated = $derived(
		provider === 'sqlserver' && sqlServerAuthMode === 'integrated'
	);
	const sqlServerUsesUsername = $derived(
		provider !== 'sqlserver' ||
			sqlServerAuthMode === 'sql' ||
			sqlServerAuthMode === 'entra-password'
	);
	const sqlServerUsesPassword = $derived(
		provider !== 'sqlserver' ||
			sqlServerAuthMode === 'sql' ||
			sqlServerAuthMode === 'entra-password' ||
			sqlServerAuthMode === 'entra-service-principal'
	);
	const sqlServerUsesClientId = $derived(
		provider === 'sqlserver' &&
			(sqlServerAuthMode === 'entra-password' ||
				sqlServerAuthMode === 'entra-service-principal' ||
				sqlServerAuthMode === 'entra-managed-identity')
	);
	const sqlServerUsesTenantId = $derived(
		provider === 'sqlserver' && sqlServerAuthMode === 'entra-service-principal'
	);
	const selectedSQLServerAuth = $derived(
		SQL_SERVER_AUTH_MODES.find((option) => option.value === sqlServerAuthMode) ??
			SQL_SERVER_AUTH_MODES[0]
	);
	const storedPasswordMatchesAuth = $derived(
		hasStoredPassword &&
			loadedProvider === provider &&
			(provider !== 'sqlserver' || loadedSQLServerAuthMode === sqlServerAuthMode)
	);
	const sslOptions = $derived(
		SSL_OPTIONS.filter(
			(option) =>
				tlsModeAvailableForProvider(option.value, provider) &&
				(!oracleUsesWallet || option.value !== 'verify-ca') &&
				!(
					provider === 'sqlserver' &&
					sqlServerAuthMode.startsWith('entra-') &&
					option.value === 'disable'
				)
		).map((option) => ({ ...option }))
	);
	const oracleTnsAliasOptions = $derived(
		oracleTnsAliases.map((alias) => ({ value: alias, label: alias }))
	);
	const sshConfigHostOptions = $derived(
		sshConfigHosts.map((entry) => {
			const target = `${entry.user ? `${entry.user}@` : ''}${entry.hostName || entry.alias}:${entry.port || CONNECTION_DEFAULTS.sshPort}`;
			return {
				value: entry.alias,
				label: `${entry.alias} (${target})`
			};
		})
	);
	const endpoint = $derived.by(() => {
		if (provider === 'sqlite') return databaseName || 'Choose a local database file';
		if (provider === 'dynamodb') {
			return host.trim()
				? `${host.trim()}${port.trim() ? `:${port.trim()}` : ''} · ${databaseName || 'us-east-1'}`
				: `AWS · ${databaseName || 'us-east-1'}`;
		}
		if (provider === 'mongodb' && host.trim().startsWith('mongodb')) {
			return host.trim();
		}
		if (oracleUsesTNS) {
			const file = oracleTnsConfigPath.split(/[\\/]/).pop() || 'tnsnames.ora';
			return `${oracleTnsAlias || 'TNS alias'} · ${file}`;
		}
		return `${host || 'host'}:${port || 'port'} / ${databaseName || 'database'}`;
	});
	const selectedProvider = $derived(providers.find((item) => item.id === provider) ?? null);
	const sshUnavailableReason = $derived.by(() => {
		if (sqlServerIntegrated) {
			return 'Windows Integrated authentication must preserve the SQL Server identity for SSPI and cannot be routed through an SSH tunnel.';
		}
		if (oracleUsesTNS) {
			return 'TNS descriptors define their own endpoints. Switch Oracle to Direct mode to route through an SSH tunnel.';
		}
		if (oracleUsesWallet) {
			return 'Oracle Wallet certificate verification targets the configured Oracle endpoint directly.';
		}
		return '';
	});
	const visibleTabs = $derived.by<{ id: FormTab; label: string; hint?: string }[]>(() => {
		const envHint =
			connectionEnvironment === 'production'
				? 'Prod'
				: connectionEnvironment === 'staging'
					? 'Staging'
					: connectionEnvironment === 'development'
						? 'Dev'
						: '';
		if (provider === 'sqlite') {
			return [
				{ id: 'general', label: 'General' },
				{ id: 'safety', label: 'Safety & Tags', hint: envHint || undefined }
			];
		}
		return [
			{ id: 'general', label: 'General' },
			{ id: 'ssh', label: 'SSH Tunnel', hint: sshEnabled ? 'On' : undefined },
			{
				id: 'tls',
				label: 'TLS / SSL',
				hint: sslMode !== 'disable' ? sslMode : oracleUsesWallet ? 'Wallet' : undefined
			},
			{ id: 'safety', label: 'Safety & Tags', hint: envHint || undefined }
		];
	});

	$effect(() => {
		if (!visibleTabs.some((t) => t.id === activeTab)) {
			activeTab = 'general';
		}
	});

	$effect(() => {
		if (open && !loadedForOpen) {
			loadedForOpen = true;
			activeTab = 'general';
			void loadProfiles(initialProfileId, startNew);
			void loadSSHConfigHosts();
		} else if (!open) {
			loadedForOpen = false;
			deleteConfirm = false;
			message = '';
		}
	});

	onMount(() => {
		const handleKeydown = (event: KeyboardEvent) => {
			if (open && event.key === 'Escape' && !action) onClose();
		};
		window.addEventListener('keydown', handleKeydown);
		return () => {
			window.removeEventListener('keydown', handleKeydown);
			stopConnectionElapsedTimer?.();
			if (connectionAttemptID) {
				void cancelConnectionAttempt(connectionAttemptID).catch(() => {});
			}
		};
	});

	async function loadProfiles(selectId?: string | null, createNew = false) {
		try {
			const response = await GetSavedConnections();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not load saved connections');
			}
			profiles = response.data || [];

			if (createNew) {
				newProfile();
				if (initialDriver) {
					const found = providers.find((item) => item.id === initialDriver);
					if (found) selectProvider(found);
				}
				if (initialShowUrlImport) {
					showUrlImport = true;
				}
				return;
			}

			const requestedProfile = profiles.find((profile) => profile.id === selectId);
			const currentProfile = profiles.find((profile) => profile.id === editingId);
			if (requestedProfile) {
				selectProfile(requestedProfile);
			} else if (currentProfile) {
				selectProfile(currentProfile);
			} else if (profiles.length > 0 && editingId === null && !connectionName) {
				selectProfile(profiles[0]);
			} else if (profiles.length === 0) {
				newProfile();
			}
		} catch (error: any) {
			showMessage(error?.message || 'Could not load saved connections', 'error');
		}
	}

	function showMessage(text: string, level: 'info' | 'error' | 'success' = 'info') {
		message = text;
		messageLevel = level;
	}

	function closeModal() {
		if (!action) onClose();
	}

	function selectProfile(profile: db.SavedConnection) {
		const config = profile.config;
		editingId = profile.id;
		connectionName = config.name || '';
		connectionEnvironment = normalizeConnectionEnvironment(config.environment);
		accessMode = normalizeConnectionAccessMode(config.accessMode, config.environment);
		accessModeTouched = true;
		folder = config.folder || '';
		tags = [...(config.tags || [])];
		host = config.host || '';
		port = config.port || '';
		username = config.user || '';
		password = '';
		hasStoredPassword = Boolean(profile.hasPassword);
		clearPasswordConfirm = false;
		showPassword = false;
		databaseName = config.db || '';
		const rawDriver = (config.driver || CONNECTION_DEFAULTS.provider).toLowerCase();
		const profileProvider = (rawDriver === 'mariadb' ? 'mysql' : rawDriver) as ProviderId;
		sslMode = normalizeTLSModeForProvider(
			config.sslMode || CONNECTION_DEFAULTS.sslMode,
			profileProvider
		);
		sslRootCert = config.sslRootCert || '';
		sslCert = config.sslCert || '';
		sslKey = config.sslKey || '';
		sshEnabled = Boolean(config.sshEnabled);
		sshHost = config.sshHost || '';
		sshPort = config.sshPort || CONNECTION_DEFAULTS.sshPort;
		sshUser = config.sshUser || '';
		sshAuthMode = config.sshAuthMode || 'agent';
		sshPrivateKeyPath = config.sshPrivateKeyPath || '';
		sshKnownHostsPath = config.sshKnownHostsPath || '';
		sshHostKeyFingerprint = config.sshHostKeyFingerprint || '';
		sshPassword = '';
		sshKeyPassphrase = '';
		hasStoredSSHPassword = Boolean(profile.hasSshPassword);
		hasStoredSSHKeyPassphrase = Boolean(profile.hasSshKeyPassphrase);
		showSSHSecret = false;
		clearSSHCredentialsConfirm = false;
		selectedSSHConfigAlias = '';
		oracleConnectionMode =
			config.oracleConnectionMode === 'tns' ? 'tns' : CONNECTION_DEFAULTS.oracleConnectionMode;
		oracleTnsConfigPath = config.oracleTnsConfigPath || '';
		oracleTnsAlias = config.oracleTnsAlias || '';
		oracleTnsAliases = oracleTnsAlias ? [oracleTnsAlias] : [];
		oracleWalletPath = config.oracleWalletPath || '';
		if (oracleWalletPath && sslMode === 'verify-ca') sslMode = 'verify-full';
		hasStoredOracleWalletPassword = Boolean(profile.hasOracleWalletPassword);
		oracleWalletHasAutoLogin = Boolean(oracleWalletPath) && !hasStoredOracleWalletPassword;
		oracleWalletPasswordRequired = Boolean(oracleWalletPath) && hasStoredOracleWalletPassword;
		oracleWalletPassword = '';
		showOracleWalletPassword = false;
		clearOracleWalletPasswordConfirm = false;
		sqlServerAuthMode =
			profileProvider === 'sqlserver' &&
			SQL_SERVER_AUTH_MODES.some((option) => option.value === config.sqlServerAuthMode)
				? (config.sqlServerAuthMode as SQLServerAuthMode)
				: CONNECTION_DEFAULTS.sqlServerAuthMode;
		loadedSQLServerAuthMode = sqlServerAuthMode;
		loadedProvider = profileProvider;
		sqlServerEntraClientId = config.sqlServerEntraClientId || '';
		sqlServerEntraTenantId = config.sqlServerEntraTenantId || '';
		provider = profileProvider;
		activeTab = 'general';
		deleteConfirm = false;
		showUrlImport = false;
		message = '';
	}

	function newProfile() {
		editingId = null;
		connectionName = '';
		connectionEnvironment = CONNECTION_DEFAULTS.environment;
		accessMode = CONNECTION_DEFAULTS.accessMode;
		accessModeTouched = false;
		folder = '';
		tags = [];
		host = CONNECTION_DEFAULTS.host;
		port =
			DATABASE_PROVIDERS.find((item) => item.id === CONNECTION_DEFAULTS.provider)?.defaultPort ??
			'';
		username = '';
		password = '';
		hasStoredPassword = false;
		clearPasswordConfirm = false;
		databaseName = '';
		sslMode = CONNECTION_DEFAULTS.sslMode;
		sslRootCert = '';
		sslCert = '';
		sslKey = '';
		sshEnabled = false;
		sshHost = '';
		sshPort = CONNECTION_DEFAULTS.sshPort;
		sshUser = '';
		sshAuthMode = 'agent';
		sshPrivateKeyPath = '';
		selectedSSHConfigAlias = '';
		sshKnownHostsPath = '';
		sshHostKeyFingerprint = '';
		sshPassword = '';
		sshKeyPassphrase = '';
		hasStoredSSHPassword = false;
		hasStoredSSHKeyPassphrase = false;
		showSSHSecret = false;
		clearSSHCredentialsConfirm = false;
		oracleConnectionMode = CONNECTION_DEFAULTS.oracleConnectionMode;
		oracleTnsConfigPath = '';
		oracleTnsAlias = '';
		oracleTnsAliases = [];
		oracleWalletPath = '';
		oracleWalletHasAutoLogin = false;
		oracleWalletPasswordRequired = false;
		oracleWalletPassword = '';
		hasStoredOracleWalletPassword = false;
		showOracleWalletPassword = false;
		clearOracleWalletPasswordConfirm = false;
		sqlServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
		loadedSQLServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
		loadedProvider = '';
		sqlServerEntraClientId = '';
		sqlServerEntraTenantId = '';
		provider = '';
		activeTab = 'general';
		deleteConfirm = false;
		showPassword = false;
		importUrlText = '';
		showUrlImport = false;
		message = '';
	}

	function applyConnectionURL() {
		try {
			const parsed = parseConnectionURL(importUrlText);
			provider = parsed.provider;
			host = parsed.host;
			port = parsed.port;
			username = parsed.username;
			password = parsed.password;
			databaseName = parsed.database;
			sslMode = parsed.sslMode;
			if (parsed.provider === 'oracle') {
				oracleConnectionMode = 'direct';
			}
			if (!connectionName.trim()) {
				connectionName =
					parsed.provider === 'sqlite'
						? parsed.database.split(/[\\/]/).pop() || 'SQLite'
						: parsed.database || parsed.host || 'Imported connection';
			}
			showUrlImport = false;
			importUrlText = '';
			activeTab = 'general';
			const providerLabel =
				providers.find((item) => item.id === parsed.provider)?.name || parsed.provider;
			showMessage(`Imported ${providerLabel} connection details from URL.`, 'success');
		} catch (error: any) {
			showMessage(error?.message || 'Could not parse connection URL', 'error');
		}
	}

	function findActiveConnection(profile: db.SavedConnection) {
		return connectionStore.connections.find(
			(connection) =>
				connection.profileId === profile.id ||
				(connection.name === profile.config.name &&
					connection.driver === (profile.config.driver || CONNECTION_DEFAULTS.provider) &&
					connection.host === profile.config.host &&
					connection.database === profile.config.db)
		);
	}

	const editingProfile = $derived(
		editingId ? (profiles.find((item) => item.id === editingId) ?? null) : null
	);
	const activeEditingSession = $derived(
		editingProfile ? (findActiveConnection(editingProfile) ?? null) : null
	);

	async function disconnectEditingProfile() {
		if (!editingProfile || !activeEditingSession) return;
		const disconnected = await connectionStore.disconnectConnection(activeEditingSession.id);
		if (disconnected) {
			tabsStore.closeConnectionTabs(activeEditingSession.id);
			window.dispatchEvent(new CustomEvent('connection-switched'));
			showMessage(
				`Disconnected from "${editingProfile.config.name || editingProfile.config.db}".`,
				'info'
			);
		}
	}

	function buildConfig() {
		const sqlite = provider === 'sqlite';
		const oracle = provider === 'oracle';
		const sqlServer = provider === 'sqlserver';
		const oracleTNS = oracle && oracleConnectionMode === 'tns';
		const wallet = oracle && Boolean(oracleWalletPath.trim());
		const allowSSH = !sqlite && !oracleTNS && !wallet && !(sqlServer && sqlServerIntegrated);
		return new database.Config({
			name: connectionName.trim(),
			environment: connectionEnvironment,
			accessMode,
			folder: folder.trim(),
			tags: tags.map((tag) => tag.trim()).filter(Boolean),
			driver: provider || CONNECTION_DEFAULTS.provider,
			host: sqlite || oracleTNS ? '' : host.trim(),
			port: sqlite || oracleTNS ? '' : port.trim(),
			user: sqlite || (sqlServer && !sqlServerUsesUsername) ? '' : username.trim(),
			password: sqlite || (sqlServer && !sqlServerUsesPassword) ? '' : password,
			db: oracleTNS ? oracleTnsAlias.trim() : databaseName.trim(),
			sslMode: sqlite ? CONNECTION_DEFAULTS.sslMode : sslMode,
			sslRootCert: sqlite || wallet ? '' : sslRootCert.trim(),
			sslCert: sqlite || wallet ? '' : sslCert.trim(),
			sslKey: sqlite || wallet ? '' : sslKey.trim(),
			oracleConnectionMode: oracle ? oracleConnectionMode : '',
			oracleTnsConfigPath: oracleTNS ? oracleTnsConfigPath.trim() : '',
			oracleTnsAlias: oracleTNS ? oracleTnsAlias.trim() : '',
			oracleWalletPath: oracle ? oracleWalletPath.trim() : '',
			oracleWalletPassword: oracle && wallet ? oracleWalletPassword : '',
			sqlServerAuthMode: sqlServer ? sqlServerAuthMode : '',
			sqlServerEntraClientId:
				sqlServer && sqlServerUsesClientId ? sqlServerEntraClientId.trim() : '',
			sqlServerEntraTenantId:
				sqlServer && sqlServerUsesTenantId ? sqlServerEntraTenantId.trim() : '',
			sshEnabled: allowSSH && sshEnabled,
			sshHost: allowSSH && sshEnabled ? sshHost.trim() : '',
			sshPort: allowSSH && sshEnabled ? sshPort.trim() || CONNECTION_DEFAULTS.sshPort : '',
			sshUser: allowSSH && sshEnabled ? sshUser.trim() : '',
			sshAuthMode: allowSSH && sshEnabled ? sshAuthMode : '',
			sshPrivateKeyPath:
				allowSSH && sshEnabled && sshAuthMode === 'private-key' ? sshPrivateKeyPath.trim() : '',
			sshKnownHostsPath: allowSSH && sshEnabled ? sshKnownHostsPath.trim() : '',
			sshHostKeyFingerprint: allowSSH && sshEnabled ? sshHostKeyFingerprint.trim() : '',
			sshPassword: allowSSH && sshEnabled && sshAuthMode === 'password' ? sshPassword : '',
			sshKeyPassphrase:
				allowSSH && sshEnabled && sshAuthMode === 'private-key' ? sshKeyPassphrase : ''
		});
	}

	function validate(requireName = true) {
		if (requireName && !connectionName.trim()) {
			activeTab = 'general';
			showMessage('Add a profile name before saving.', 'error');
			return false;
		}
		if (!provider) {
			showMessage('Choose a database provider first.', 'error');
			return false;
		}
		if (!tlsModeAvailableForProvider(sslMode, provider)) {
			activeTab = 'tls';
			showMessage('Strict (TDS 8.0) TLS is available only for SQL Server.', 'error');
			return false;
		}
		if (provider === 'sqlite' && !databaseName.trim()) {
			activeTab = 'general';
			showMessage('Choose an existing SQLite file or a path for a new database.', 'error');
			return false;
		}
		if (
			provider === 'oracle' &&
			oracleConnectionMode === 'tns' &&
			(!oracleTnsConfigPath.trim() || !oracleTnsAlias.trim())
		) {
			activeTab = 'general';
			showMessage('Choose a tnsnames.ora file and TNS alias.', 'error');
			return false;
		}
		if (provider === 'dynamodb') {
			if (!databaseName.trim()) {
				activeTab = 'general';
				showMessage('Enter an AWS region (for example us-east-1 or ap-southeast-1).', 'error');
				return false;
			}
		} else if (
			provider === 'mongodb' &&
			(host.trim().startsWith('mongodb://') || host.trim().startsWith('mongodb+srv://'))
		) {
			if (!databaseName.trim()) {
				activeTab = 'general';
				showMessage('Database name is required.', 'error');
				return false;
			}
		} else if (
			provider !== 'sqlite' &&
			!(provider === 'oracle' && oracleConnectionMode === 'tns') &&
			(!host.trim() || !port.trim() || !databaseName.trim())
		) {
			activeTab = 'general';
			showMessage(
				`Host, port, and ${selectedProvider?.databaseLabel.toLowerCase() || 'database'} are required.`,
				'error'
			);
			return false;
		}
		if (provider === 'sqlserver') {
			if (
				(sqlServerAuthMode === 'sql' || sqlServerAuthMode === 'entra-password') &&
				!username.trim()
			) {
				activeTab = 'general';
				showMessage(
					'Enter the username required by the selected SQL Server authentication.',
					'error'
				);
				return false;
			}
			if (sqlServerUsesPassword && !password && !(editingId && storedPasswordMatchesAuth)) {
				activeTab = 'general';
				showMessage(
					sqlServerAuthMode === 'entra-service-principal'
						? 'Enter the Microsoft Entra client secret.'
						: 'Enter the password required by the selected authentication.',
					'error'
				);
				return false;
			}
			if (
				sqlServerUsesClientId &&
				sqlServerAuthMode !== 'entra-managed-identity' &&
				!sqlServerEntraClientId.trim()
			) {
				activeTab = 'general';
				showMessage('Enter the Microsoft Entra application client ID.', 'error');
				return false;
			}
			if (sqlServerUsesTenantId && !sqlServerEntraTenantId.trim()) {
				activeTab = 'general';
				showMessage('Enter the Microsoft Entra tenant ID.', 'error');
				return false;
			}
			if (sqlServerAuthMode.startsWith('entra-') && sslMode === 'disable') {
				activeTab = 'tls';
				showMessage('Microsoft Entra authentication requires encrypted SQL Server TLS.', 'error');
				return false;
			}
		}
		if (
			provider === 'oracle' &&
			oracleWalletPasswordRequired &&
			!oracleWalletPassword &&
			!(editingId && hasStoredOracleWalletPassword)
		) {
			activeTab = 'tls';
			showMessage('Enter the password for the selected Oracle Wallet.', 'error');
			return false;
		}
		if (provider !== 'sqlite' && sshEnabled) {
			if (!sshHost.trim() || !sshUser.trim()) {
				activeTab = 'ssh';
				showMessage('SSH host and username are required when the tunnel is enabled.', 'error');
				return false;
			}
			if (sshAuthMode === 'password' && !sshPassword && !(editingId && hasStoredSSHPassword)) {
				activeTab = 'ssh';
				showMessage('Enter the SSH password or choose another authentication method.', 'error');
				return false;
			}
			if (sshAuthMode === 'private-key' && !sshPrivateKeyPath.trim()) {
				activeTab = 'ssh';
				showMessage('Choose an SSH private key for private-key authentication.', 'error');
				return false;
			}
		}
		return true;
	}

	function selectProvider(nextProvider: (typeof providers)[number]) {
		if (!nextProvider.available) return;

		const currentProvider = providers.find((item) => item.id === provider);
		const isDefaultPort =
			!port ||
			port === currentProvider?.defaultPort ||
			DATABASE_PROVIDERS.some((item) => item.defaultPort && item.defaultPort === port);
		if (isDefaultPort) {
			port = nextProvider.id === 'dynamodb' ? '' : nextProvider.defaultPort;
		}
		const isDefaultDatabase =
			!databaseName.trim() ||
			databaseName === currentProvider?.defaultDatabase ||
			DATABASE_PROVIDERS.some(
				(item) => item.defaultDatabase && item.defaultDatabase === databaseName
			);
		if (isDefaultDatabase && nextProvider.id !== 'sqlite') {
			databaseName = nextProvider.defaultDatabase;
		}
		sslMode = normalizeTLSModeForProvider(sslMode, nextProvider.id);
		provider = nextProvider.id;
		activeTab = 'general';
		if (nextProvider.id !== 'oracle') {
			oracleConnectionMode = CONNECTION_DEFAULTS.oracleConnectionMode;
			oracleTnsConfigPath = '';
			oracleTnsAlias = '';
			oracleTnsAliases = [];
			oracleWalletPath = '';
			oracleWalletHasAutoLogin = false;
			oracleWalletPasswordRequired = false;
			oracleWalletPassword = '';
			hasStoredOracleWalletPassword = false;
			showOracleWalletPassword = false;
			clearOracleWalletPasswordConfirm = false;
		}
		if (nextProvider.id !== 'sqlserver') {
			sqlServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
			loadedSQLServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
			sqlServerEntraClientId = '';
			sqlServerEntraTenantId = '';
		} else if (currentProvider?.id !== 'sqlserver') {
			sqlServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
			loadedSQLServerAuthMode = CONNECTION_DEFAULTS.sqlServerAuthMode;
		}
		if (nextProvider.id === 'sqlite') {
			host = '';
			port = '';
			username = '';
			password = '';
			sslMode = CONNECTION_DEFAULTS.sslMode;
			sshEnabled = false;
		} else if (nextProvider.id === 'dynamodb') {
			if (host === CONNECTION_DEFAULTS.host) host = '';
			if (
				!port ||
				port === currentProvider?.defaultPort ||
				port === nextProvider.defaultPort ||
				port === '5432'
			) {
				port = '';
			}
			if (!databaseName.trim()) databaseName = nextProvider.defaultDatabase;
			if (!nextProvider.supportsClientCertificates) {
				sslCert = '';
				sslKey = '';
			}
		} else {
			host ||= CONNECTION_DEFAULTS.host;
			if (!databaseName.trim() && nextProvider.defaultDatabase) {
				databaseName = nextProvider.defaultDatabase;
			}
			if (!nextProvider.supportsClientCertificates) {
				sslCert = '';
				sslKey = '';
			}
		}
		message = '';
	}

	function selectEnvironment(value: string) {
		connectionEnvironment = normalizeConnectionEnvironment(value);
		if (!accessModeTouched) {
			accessMode = connectionEnvironment === 'production' ? 'read-only' : 'read-write';
		}
	}

	function selectSQLServerAuthMode(value: string) {
		const nextMode = value as SQLServerAuthMode;
		sqlServerAuthMode = nextMode;
		password = '';
		clearPasswordConfirm = false;
		if (nextMode !== 'sql' && nextMode !== 'entra-password') username = '';
		if (
			nextMode !== 'entra-password' &&
			nextMode !== 'entra-service-principal' &&
			nextMode !== 'entra-managed-identity'
		) {
			sqlServerEntraClientId = '';
		}
		if (nextMode !== 'entra-service-principal') sqlServerEntraTenantId = '';
		if (nextMode.startsWith('entra-') && sslMode === 'disable') {
			sslMode = 'verify-full';
		}
		if (nextMode === 'integrated') {
			sshEnabled = false;
		}
		message = '';
	}

	async function loadSSHConfigHosts() {
		if (!hasBackendMethod('ListSSHConfigHosts')) return;
		try {
			const response = await ListSSHConfigHosts();
			if (!response.errors?.length && Array.isArray(response.data)) {
				sshConfigHosts = response.data;
			}
		} catch {
			sshConfigHosts = [];
		}
	}

	function applySSHConfigHost(alias: string) {
		const entry = sshConfigHosts.find((item) => item.alias === alias);
		if (!entry) return;
		selectedSSHConfigAlias = alias;
		sshEnabled = true;
		sshHost = entry.hostName || entry.alias;
		sshPort = entry.port || CONNECTION_DEFAULTS.sshPort;
		if (entry.user) sshUser = entry.user;
		if (entry.identityFile) {
			sshAuthMode = 'private-key';
			sshPrivateKeyPath = entry.identityFile;
		}
		if (entry.knownHostsFile) {
			sshKnownHostsPath = entry.knownHostsFile;
		}
		clearSSHCredentialsConfirm = false;
		showMessage(`Loaded SSH host "${entry.alias}" from ~/.ssh/config.`, 'info');
	}

	async function chooseSSHPrivateKeyFile() {
		if (action !== null || !sshEnabled) return;
		if (!hasBackendMethod('ChooseSSHPrivateKeyFile')) {
			showMessage('Restart the desktop app to use the SSH key file picker.', 'error');
			return;
		}
		try {
			const response = await ChooseSSHPrivateKeyFile();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not choose SSH private key');
			}
			if (response.data) {
				sshPrivateKeyPath = response.data;
				showMessage('SSH private key selected.', 'info');
			}
		} catch (error: any) {
			showMessage(error?.message || 'Could not choose SSH private key', 'error');
		}
	}

	async function chooseSSHKnownHostsFile() {
		if (action !== null || !sshEnabled) return;
		if (!hasBackendMethod('ChooseSSHKnownHostsFile')) {
			showMessage('Restart the desktop app to use the known_hosts file picker.', 'error');
			return;
		}
		try {
			const response = await ChooseSSHKnownHostsFile();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not choose SSH known_hosts file');
			}
			if (response.data) {
				sshKnownHostsPath = response.data;
				showMessage('SSH known_hosts file selected.', 'info');
			}
		} catch (error: any) {
			showMessage(error?.message || 'Could not choose SSH known_hosts file', 'error');
		}
	}

	async function chooseSQLiteFile(create: boolean) {
		if (action !== null) return;
		try {
			const response = await ChooseSQLiteDatabaseFile(create);
			if (response.errors?.length) {
				throw createServiceError(
					response.errors[0],
					create ? 'Could not choose a new SQLite file' : 'Could not open SQLite file'
				);
			}
			if (response.data) {
				databaseName = response.data;
				if (!connectionName.trim()) {
					const leaf = response.data.split(/[\\/]/).pop() || 'SQLite';
					connectionName = leaf.replace(/\.(sqlite3?|db)$/i, '') || 'SQLite';
				}
				showMessage(
					create
						? 'The database file will be created when you connect.'
						: 'SQLite database selected.',
					'info'
				);
			}
		} catch (error: any) {
			showMessage(error?.message || 'Could not choose SQLite database', 'error');
		}
	}

	async function chooseOracleTNSFile() {
		if (action !== null) return;
		try {
			const response = await ChooseOracleTNSFile();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not choose tnsnames.ora');
			}
			if (!response.data?.path) return;
			oracleTnsConfigPath = response.data.path;
			oracleTnsAliases = response.data.aliases || [];
			if (!oracleTnsAliases.includes(oracleTnsAlias)) {
				oracleTnsAlias = oracleTnsAliases[0] || '';
			}
			sshEnabled = false;
			if (!connectionName.trim() && oracleTnsAlias) connectionName = oracleTnsAlias;
			showMessage(
				`Loaded ${oracleTnsAliases.length} TNS ${oracleTnsAliases.length === 1 ? 'alias' : 'aliases'}.`,
				'info'
			);
		} catch (error: any) {
			showMessage(error?.message || 'Could not choose tnsnames.ora', 'error');
		}
	}

	async function chooseOracleWallet() {
		if (action !== null) return;
		try {
			const response = await ChooseOracleWalletDirectory();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not choose Oracle Wallet');
			}
			if (!response.data?.path) return;
			const changed = response.data.path !== oracleWalletPath;
			oracleWalletPath = response.data.path;
			oracleWalletHasAutoLogin = Boolean(response.data.hasAutoLogin);
			oracleWalletPasswordRequired = Boolean(response.data.passwordRequired);
			if (changed) {
				oracleWalletPassword = '';
				hasStoredOracleWalletPassword = false;
			}
			if (sslMode === 'disable' || sslMode === 'verify-ca') sslMode = 'verify-full';
			sslRootCert = '';
			sslCert = '';
			sslKey = '';
			sshEnabled = false;
			showMessage(
				oracleWalletHasAutoLogin
					? 'Oracle Wallet selected. Auto-login credentials are available.'
					: 'Oracle Wallet selected. Enter its password before connecting.',
				'info'
			);
		} catch (error: any) {
			showMessage(error?.message || 'Could not choose Oracle Wallet', 'error');
		}
	}

	function removeOracleWallet() {
		oracleWalletPath = '';
		oracleWalletHasAutoLogin = false;
		oracleWalletPasswordRequired = false;
		oracleWalletPassword = '';
		hasStoredOracleWalletPassword = false;
		showOracleWalletPassword = false;
		clearOracleWalletPasswordConfirm = false;
	}

	async function testProfileConnection() {
		if (!validate(false)) return;
		const attemptID = createConnectionAttemptID();
		action = 'test';
		connectionAttemptID = attemptID;
		connectionElapsedSeconds = 0;
		cancellingConnection = false;
		stopConnectionElapsedTimer?.();
		stopConnectionElapsedTimer = startConnectionElapsedTimer((seconds) => {
			connectionElapsedSeconds = seconds;
		});
		showMessage(`Testing connection to ${endpoint}…`, 'info');

		try {
			const response = await TestConnection(
				new db.TestConnectionRequest({
					profileId: editingId || '',
					driver: provider || CONNECTION_DEFAULTS.provider,
					config: buildConfig(),
					attemptId: attemptID
				})
			);
			if (response.errors?.length || !response.data?.reachable) {
				throw createServiceError(response.errors?.[0], 'Connection test failed');
			}
			const engineInfo = [response.data.engine, response.data.version].filter(Boolean).join(' ');
			const summary = engineInfo
				? `Connection verified · ${engineInfo} · ${response.data.latencyMs}ms`
				: `Connection verified · ${response.data.latencyMs}ms`;
			showMessage(summary, 'success');
		} catch (error: any) {
			const detail = error?.message || 'Connection test failed';
			showMessage(
				detail,
				error?.code === 'CONNECTION_CANCELLED' || detail.toLowerCase().includes('cancelled')
					? 'info'
					: 'error'
			);
		} finally {
			if (connectionAttemptID === attemptID) {
				connectionAttemptID = null;
				stopConnectionElapsedTimer?.();
				stopConnectionElapsedTimer = null;
			}
			cancellingConnection = false;
			action = null;
		}
	}

	async function saveProfile() {
		if (!validate()) return;
		action = 'save';
		showMessage(editingId ? 'Updating connection profile…' : 'Saving new connection profile…');

		try {
			const response = editingId
				? await UpdateConnection(editingId, buildConfig())
				: await SaveConnection(buildConfig());
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not save connection profile');
			}

			const savedId = response.data?.id || editingId;
			await loadProfiles(savedId);
			showMessage('Connection profile saved.', 'success');
			updateStatus(`Saved connection profile "${connectionName}"`, 'success');
		} catch (error: any) {
			showMessage(error?.message || 'Could not save connection profile', 'error');
		} finally {
			action = null;
		}
	}

	async function connectProfile() {
		if (!validate(false)) return;
		const attemptID = createConnectionAttemptID();
		action = 'connect';
		connectionAttemptID = attemptID;
		connectionElapsedSeconds = 0;
		cancellingConnection = false;
		stopConnectionElapsedTimer?.();
		stopConnectionElapsedTimer = startConnectionElapsedTimer((seconds) => {
			connectionElapsedSeconds = seconds;
		});
		showMessage(
			`Saving & connecting to ${endpoint}. Timeout after ${CONNECTION_TIMEOUT_SECONDS}s.`
		);

		try {
			if (!connectionName.trim()) {
				connectionName =
					provider === 'sqlite'
						? databaseName.split(/[\\/]/).pop() || 'SQLite'
						: `${databaseName || host || 'Database'}${sshEnabled ? ' (SSH)' : ''}`;
			}
			const config = buildConfig();
			let profileId = editingId;
			const persistResponse = profileId
				? await UpdateConnection(profileId, config)
				: await SaveConnection(config);
			if (persistResponse.errors?.length) {
				throw createServiceError(persistResponse.errors[0], 'Could not save connection profile');
			}
			profileId = persistResponse.data?.id || profileId;
			if (profileId) {
				editingId = profileId;
			}

			const response = profileId
				? await ConnectWithProfile(profileId, config, attemptID)
				: await Connect(
						new db.ConnectRequest({
							driver: provider || CONNECTION_DEFAULTS.provider,
							config,
							attemptId: attemptID
						})
					);
			if (response.errors?.length || !response.data?.connected) {
				throw createServiceError(response.errors?.[0], 'Connection failed');
			}

			await connectionStore.refreshConnections();
			window.dispatchEvent(new CustomEvent('connection-switched'));
			updateStatus(`Connected to ${connectionName || databaseName}`, 'success');
			onConnected();
			onClose();
		} catch (error: any) {
			const detail = error?.message || 'Could not connect to the database';
			showMessage(
				detail,
				error?.code === 'CONNECTION_CANCELLED' || detail.toLowerCase().includes('cancelled')
					? 'info'
					: 'error'
			);
		} finally {
			if (connectionAttemptID === attemptID) {
				connectionAttemptID = null;
				stopConnectionElapsedTimer?.();
				stopConnectionElapsedTimer = null;
			}
			cancellingConnection = false;
			action = null;
		}
	}

	async function cancelConnection() {
		if (!connectionAttemptID || cancellingConnection) return;
		const attemptID = connectionAttemptID;
		cancellingConnection = true;
		showMessage(`Cancelling connection to ${endpoint}…`);

		try {
			await cancelConnectionAttempt(attemptID);
		} catch (error: any) {
			cancellingConnection = false;
			showMessage(error?.message || 'Could not cancel connection attempt', 'error');
		}
	}

	async function clearStoredPassword() {
		if (!editingId || !hasStoredPassword || action !== null) return;
		if (!clearPasswordConfirm) {
			clearPasswordConfirm = true;
			showMessage('Press "Remove stored password" again to confirm.', 'info');
			return;
		}
		action = 'save';
		try {
			const response = await ClearConnectionPassword(editingId);
			if (response.errors?.length || !response.data) {
				throw createServiceError(response.errors?.[0], 'Could not remove stored password');
			}
			hasStoredPassword = false;
			password = '';
			clearPasswordConfirm = false;
			await loadProfiles(editingId);
			showMessage('Stored password removed from the operating system credential store.', 'success');
		} catch (error: any) {
			showMessage(error?.message || 'Could not remove stored password', 'error');
		} finally {
			action = null;
		}
	}

	async function clearStoredSSHCredentials() {
		if (!editingId || (!hasStoredSSHPassword && !hasStoredSSHKeyPassphrase) || action !== null)
			return;
		if (!clearSSHCredentialsConfirm) {
			clearSSHCredentialsConfirm = true;
			showMessage('Press "Remove stored SSH secret" again to confirm.', 'info');
			return;
		}
		action = 'save';
		try {
			const response = await ClearConnectionSSHCredentials(editingId);
			if (response.errors?.length || !response.data) {
				throw createServiceError(response.errors?.[0], 'Could not remove stored SSH credentials');
			}
			hasStoredSSHPassword = false;
			hasStoredSSHKeyPassphrase = false;
			sshPassword = '';
			sshKeyPassphrase = '';
			clearSSHCredentialsConfirm = false;
			await loadProfiles(editingId);
			showMessage(
				'Stored SSH secret removed from the operating system credential store.',
				'success'
			);
		} catch (error: any) {
			showMessage(error?.message || 'Could not remove stored SSH credentials', 'error');
		} finally {
			action = null;
		}
	}

	async function clearStoredOracleWalletPassword() {
		if (!editingId || !hasStoredOracleWalletPassword || action !== null) return;
		if (!clearOracleWalletPasswordConfirm) {
			clearOracleWalletPasswordConfirm = true;
			showMessage('Press "Remove Wallet password" again to confirm.', 'info');
			return;
		}
		action = 'save';
		try {
			const response = await ClearConnectionOracleWalletPassword(editingId);
			if (response.errors?.length || !response.data) {
				throw createServiceError(
					response.errors?.[0],
					'Could not remove the Oracle Wallet password'
				);
			}
			hasStoredOracleWalletPassword = false;
			oracleWalletPassword = '';
			clearOracleWalletPasswordConfirm = false;
			profiles = profiles.map((profile) =>
				profile.id === editingId
					? new db.SavedConnection({
							...profile,
							hasOracleWalletPassword: false
						})
					: profile
			);
			showMessage(
				'Oracle Wallet password removed from the operating system credential store.',
				'success'
			);
		} catch (error: any) {
			showMessage(error?.message || 'Could not remove the Oracle Wallet password', 'error');
		} finally {
			action = null;
		}
	}

	async function deleteProfile() {
		if (!editingId) return;
		if (!deleteConfirm) {
			deleteConfirm = true;
			return;
		}

		action = 'delete';
		try {
			const response = await DeleteConnection(editingId);
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not delete connection profile');
			}
			const deletedName = connectionName;
			updateStatus(`Deleted connection profile "${deletedName}"`, 'info');
			onClose();
		} catch (error: any) {
			showMessage(error?.message || 'Could not delete connection profile', 'error');
		} finally {
			action = null;
			deleteConfirm = false;
		}
	}

	function shortEnvLabel(value: string, fallback: string): string {
		if (value === 'production') return 'Prod';
		if (value === 'development') return 'Dev';
		if (value === 'unclassified') return 'None';
		return fallback;
	}
</script>

{#if open}
	<div class="fixed inset-0 z-[100] flex items-center justify-center p-5">
		<button
			type="button"
			class="bg-overlay/55 absolute inset-0 cursor-default"
			aria-label="Close connection manager"
			onclick={closeModal}
		></button>

		<div
			use:focusTrap
			class="rt-popover relative flex max-h-[min(640px,calc(100vh-40px))] w-[min(640px,calc(100vw-40px))] flex-col overflow-hidden rounded-xl bg-[var(--surface-raised)]"
			role="dialog"
			aria-modal="true"
			aria-labelledby="connection-manager-title"
		>
			<form
				class="flex min-h-0 flex-1 flex-col"
				onsubmit={(event) => {
					event.preventDefault();
					void connectProfile();
				}}
			>
				<!-- Header -->
				<header class="flex h-12 shrink-0 items-center justify-between gap-3 border-b px-5">
					<div class="flex min-w-0 items-center gap-2.5">
						{#if selectedProvider}
							{#if !editingId}
								<button
									type="button"
									class="rt-toolbar-button h-7 shrink-0 cursor-pointer gap-1 px-2 text-[11.5px] font-medium"
									onclick={() => {
										provider = '';
										message = '';
									}}
									disabled={action !== null}
									aria-label="Back to database providers"
								>
									<ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
									<span>Engines</span>
								</button>
							{/if}
							<DatabaseIcon driver={selectedProvider.id} class="h-4.5 w-4.5 shrink-0" />
							<div class="min-w-0">
								<h2
									id="connection-manager-title"
									class="truncate text-[13px] font-bold tracking-[-0.01em]"
								>
									{connectionName || `New ${selectedProvider.name}`}
								</h2>
								<p class="text-muted-foreground truncate font-mono text-[11px]">{endpoint}</p>
							</div>
						{:else}
							<h2
								id="connection-manager-title"
								class="truncate text-[13.5px] font-bold tracking-[-0.01em]"
							>
								New connection
							</h2>
						{/if}
					</div>

					<div class="flex shrink-0 items-center gap-1.5">
						{#if selectedProvider}
							<button
								type="button"
								class="rt-secondary-button inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 px-2.5 text-[11.5px] font-medium"
								onclick={() => (showUrlImport = !showUrlImport)}
								disabled={action !== null}
							>
								<Link2 class="h-3.5 w-3.5" aria-hidden="true" />
								<span>Paste URL</span>
							</button>
						{/if}
						<button
							type="button"
							class="rt-toolbar-button h-7 w-7 cursor-pointer"
							onclick={closeModal}
							disabled={action !== null}
							aria-label="Close connection manager"
						>
							<X class="h-4 w-4" aria-hidden="true" />
						</button>
					</div>
				</header>

				<!-- Tab Bar (when an engine is selected) -->
				{#if selectedProvider}
					<div
						class="flex h-10 shrink-0 items-center gap-1 border-b bg-[var(--surface-sunken)] px-5"
						role="tablist"
						aria-label="Connection configuration sections"
					>
						{#each visibleTabs as tab (tab.id)}
							{@const selected = activeTab === tab.id}
							<button
								type="button"
								role="tab"
								aria-selected={selected}
								class="relative inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] transition-colors {selected
									? 'text-foreground bg-[var(--surface-raised)] font-semibold shadow-xs'
									: 'text-muted-foreground hover:text-foreground font-medium'}"
								onclick={() => (activeTab = tab.id)}
							>
								<span>{tab.label}</span>
								{#if tab.hint}
									<span
										class="bg-muted text-muted-foreground rounded px-1 py-0.5 font-mono text-[10px] leading-none font-medium"
									>
										{tab.hint}
									</span>
								{/if}
							</button>
						{/each}
					</div>
				{/if}

				<!-- Status / Test Result Banner -->
				{#if message}
					<div
						role="status"
						aria-live="polite"
						class="flex shrink-0 items-center gap-2 border-b px-5 py-2.5 text-[12px] font-medium {messageLevel ===
						'error'
							? 'border-danger-border bg-danger-soft text-danger-foreground'
							: messageLevel === 'success'
								? 'border-success-border bg-success-soft text-success-foreground'
								: 'text-muted-foreground bg-[var(--surface-sunken)]'}"
					>
						{#if action === 'connect' || action === 'test' || action === 'save'}
							<Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
						{:else if messageLevel === 'success'}
							<Check class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
						{:else}
							<AlertCircle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
						{/if}
						<span class="min-w-0 flex-1 break-words">{message}</span>
						{#if action === 'connect' || action === 'test'}
							<span class="shrink-0 font-mono text-[11px] tabular-nums">
								{connectionElapsedSeconds}s / {CONNECTION_TIMEOUT_SECONDS}s
							</span>
						{/if}
					</div>
				{/if}

				<!-- Body -->
				<div class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
					{#if !selectedProvider}
						<div class="space-y-5">
							<div>
								<label
									for="modal-import-url-step1"
									class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
								>
									Import from connection URL or DSN
								</label>
								<div class="flex gap-2">
									<input
										id="modal-import-url-step1"
										type="text"
										class="rt-input h-8 min-w-0 flex-1 font-mono text-[12.5px]"
										placeholder="postgres://, mysql://, redis://, mongodb://, dynamodb://, sqlite://"
										bind:value={importUrlText}
										disabled={action !== null}
										onkeydown={(event) => {
											if (event.key === 'Enter') {
												event.preventDefault();
												applyConnectionURL();
											}
										}}
									/>
									<button
										type="button"
										class="rt-secondary-button h-8 shrink-0 cursor-pointer px-3 text-[12px] font-semibold disabled:opacity-50"
										onclick={applyConnectionURL}
										disabled={action !== null || !importUrlText.trim()}
									>
										Import
									</button>
								</div>
							</div>

							<div>
								<div class="mb-2 flex items-center justify-between">
									<span class="text-muted-foreground text-[11.5px] font-medium">
										Choose database engine
									</span>
									<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
										{providers.length} engines
									</span>
								</div>

								<div class="grid grid-cols-2 gap-1.5 sm:grid-cols-4">
									{#each providers as item (item.id)}
										<button
											type="button"
											class="hover:border-border flex flex-col items-start gap-2 rounded-lg border border-transparent bg-[var(--surface-sunken)] p-3 text-left transition-colors {item.available
												? 'cursor-pointer hover:bg-[var(--surface-hover)]'
												: 'cursor-not-allowed opacity-50'}"
											onclick={() => selectProvider(item)}
											disabled={!item.available}
										>
											<div class="flex w-full items-center justify-between">
												<DatabaseIcon driver={item.id} class="h-5 w-5" />
												<span class="text-muted-foreground font-mono text-[10.5px]">
													{item.id === 'dynamodb'
														? 'AWS'
														: item.defaultPort
															? `:${item.defaultPort}`
															: 'File'}
												</span>
											</div>
											<div class="min-w-0">
												<div class="text-foreground truncate text-[12.5px] font-semibold">
													{item.name}
												</div>
												<div
													class="text-muted-foreground mt-0.5 line-clamp-2 text-[11px] leading-snug"
												>
													{item.description}
												</div>
											</div>
										</button>
									{/each}
								</div>
							</div>
						</div>
					{:else}
						{#if showUrlImport}
							<div class="mb-4 rounded-lg border bg-[var(--surface-sunken)] p-3">
								<div class="flex items-center justify-between gap-2">
									<label
										for="modal-import-url-step2"
										class="text-muted-foreground text-[11.5px] font-medium"
									>
										Autofill from connection URL
									</label>
									<button
										type="button"
										class="rt-toolbar-button h-6 w-6 cursor-pointer"
										onclick={() => (showUrlImport = false)}
										aria-label="Close URL import"
									>
										<X class="h-3.5 w-3.5" aria-hidden="true" />
									</button>
								</div>
								<div class="mt-2 flex gap-2">
									<input
										id="modal-import-url-step2"
										type="text"
										class="rt-input h-8 min-w-0 flex-1 font-mono text-[12.5px]"
										placeholder="postgres://user:pass@host:5432/dbname?sslmode=require"
										bind:value={importUrlText}
										disabled={action !== null}
										onkeydown={(event) => {
											if (event.key === 'Enter') {
												event.preventDefault();
												applyConnectionURL();
											}
										}}
									/>
									<button
										type="button"
										class="rt-secondary-button h-8 shrink-0 cursor-pointer px-3 text-[12px] font-semibold disabled:opacity-50"
										onclick={applyConnectionURL}
										disabled={action !== null || !importUrlText.trim()}
									>
										Apply
									</button>
								</div>
							</div>
						{/if}

						{#if activeTab === 'general'}
							<div class="space-y-4">
								<!-- Identity Row -->
								<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
									<div>
										<label
											for="modal-connection-name"
											class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
										>
											Profile name
										</label>
										<input
											id="modal-connection-name"
											class="rt-input h-8 w-full text-[12.5px]"
											bind:value={connectionName}
											placeholder="Production API"
											disabled={action !== null}
										/>
									</div>
									<div>
										<label
											for="modal-folder"
											class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
										>
											Folder
										</label>
										<FolderCombobox
											id="modal-folder"
											value={folder}
											folders={existingFolders}
											onChange={(next) => (folder = next)}
											disabled={action !== null}
										/>
									</div>
								</div>

								{#if provider === 'sqlite'}
									<div class="space-y-3 border-t pt-4">
										<div>
											<label
												for="modal-database"
												class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
											>
												SQLite file path
											</label>
											<input
												id="modal-database"
												class="rt-input h-8 w-full font-mono text-[12.5px]"
												bind:value={databaseName}
												placeholder="/path/to/database.sqlite3"
												disabled={action !== null}
											/>
										</div>
										<div class="flex flex-wrap gap-2">
											<button
												type="button"
												class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
												onclick={() => void chooseSQLiteFile(false)}
												disabled={action !== null}
											>
												<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
												<span>Open existing file</span>
											</button>
											<button
												type="button"
												class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
												onclick={() => void chooseSQLiteFile(true)}
												disabled={action !== null}
											>
												<FilePlus2 class="h-3.5 w-3.5" aria-hidden="true" />
												<span>Create new file</span>
											</button>
										</div>
										<p class="text-muted-foreground text-[11.5px] leading-relaxed">
											Foreign-key enforcement, WAL mode, and a 5s busy timeout are applied
											automatically on every session.
										</p>
									</div>
								{:else}
									<!-- Endpoint Section -->
									<div class="space-y-3 border-t pt-4">
										{#if provider === 'oracle'}
											<div>
												<label
													for="modal-oracle-connection-mode"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Connection method
												</label>
												<FilterCombobox
													id="modal-oracle-connection-mode"
													options={oracleConnectionModeOptions}
													value={oracleConnectionMode}
													onChange={(value) => {
														oracleConnectionMode = value as OracleConnectionMode;
														if (value === 'tns') sshEnabled = false;
													}}
													searchable={false}
													disabled={action !== null}
													triggerClass="h-8 px-2.5 text-[12.5px]"
												/>
											</div>
										{/if}

										{#if oracleUsesTNS}
											<div>
												<label
													for="modal-oracle-tns-path"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													tnsnames.ora
												</label>
												<div class="flex gap-2">
													<input
														id="modal-oracle-tns-path"
														class="rt-input h-8 min-w-0 flex-1 font-mono text-[12.5px]"
														value={oracleTnsConfigPath}
														placeholder="Choose an Oracle Net configuration file"
														readonly
														disabled={action !== null}
													/>
													<button
														type="button"
														class="rt-secondary-button inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium"
														onclick={() => void chooseOracleTNSFile()}
														disabled={action !== null}
													>
														<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
														<span>Choose file</span>
													</button>
												</div>
											</div>
											<div>
												<label
													for="modal-oracle-tns-alias"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													TNS alias
												</label>
												<FilterCombobox
													id="modal-oracle-tns-alias"
													options={oracleTnsAliasOptions}
													value={oracleTnsAlias}
													onChange={(value) => (oracleTnsAlias = value)}
													searchable={oracleTnsAliasOptions.length > 6}
													disabled={action !== null || oracleTnsAliasOptions.length === 0}
													triggerClass="h-8 px-2.5 text-[12.5px]"
													placeholder="Choose a TNS alias"
												/>
											</div>
										{:else}
											<div class="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_96px_168px]">
												<div>
													<label
														for="modal-host"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														{provider === 'dynamodb'
															? 'Custom endpoint (optional)'
															: provider === 'mongodb'
																? 'Host or URI'
																: 'Host'}
													</label>
													<input
														id="modal-host"
														class="rt-input h-8 w-full font-mono text-[12.5px]"
														bind:value={host}
														placeholder={provider === 'dynamodb'
															? 'Blank for AWS Cloud'
															: provider === 'mongodb'
																? '127.0.0.1 or mongodb+srv://…'
																: CONNECTION_DEFAULTS.host}
														disabled={action !== null}
													/>
												</div>
												<div>
													<label
														for="modal-port"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														Port
													</label>
													<input
														id="modal-port"
														class="rt-input h-8 w-full font-mono text-[12.5px]"
														bind:value={port}
														placeholder={provider === 'dynamodb'
															? '8000'
															: selectedProvider.defaultPort}
														disabled={action !== null}
													/>
												</div>
												<div>
													<label
														for="modal-database"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														{selectedProvider.databaseLabel}
													</label>
													<input
														id="modal-database"
														class="rt-input h-8 w-full font-mono text-[12.5px]"
														bind:value={databaseName}
														placeholder={selectedProvider.defaultDatabase}
														disabled={action !== null}
													/>
												</div>
											</div>
										{/if}
									</div>

									<!-- Credentials Section -->
									<div class="space-y-3 border-t pt-4">
										{#if provider === 'sqlserver'}
											<div>
												<label
													for="modal-sqlserver-auth"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Authentication method
												</label>
												<FilterCombobox
													id="modal-sqlserver-auth"
													options={sqlServerAuthModeOptions}
													value={sqlServerAuthMode}
													onChange={selectSQLServerAuthMode}
													searchable={false}
													disabled={action !== null}
													triggerClass="h-8 px-2.5 text-[12.5px]"
												/>
												<p class="text-muted-foreground mt-1.5 text-[11.5px] leading-relaxed">
													{selectedSQLServerAuth.description}
													{#if sqlServerAuthMode === 'integrated'}
														Available in the Windows desktop build.
													{/if}
												</p>
											</div>
										{/if}

										<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
											{#if sqlServerUsesUsername}
												<div class={sqlServerUsesPassword ? '' : 'sm:col-span-2'}>
													<label
														for="modal-username"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														{provider === 'sqlserver' && sqlServerAuthMode === 'entra-password'
															? 'Microsoft Entra username'
															: provider === 'dynamodb'
																? 'AWS Access Key ID (optional)'
																: 'Username'}
													</label>
													<input
														id="modal-username"
														class="rt-input h-8 w-full text-[12.5px]"
														bind:value={username}
														placeholder={provider === 'sqlserver' &&
														sqlServerAuthMode === 'entra-password'
															? 'user@example.com'
															: provider === 'dynamodb'
																? 'Uses ~/.aws/credentials'
																: selectedProvider.defaultUser}
														disabled={action !== null}
													/>
												</div>
											{/if}

											{#if sqlServerUsesPassword}
												<div class={!sqlServerUsesUsername ? 'sm:col-span-2' : ''}>
													<div class="mb-1.5 flex items-center justify-between gap-2">
														<label
															for="modal-password"
															class="text-muted-foreground text-[11.5px] font-medium"
														>
															{provider === 'sqlserver' &&
															sqlServerAuthMode === 'entra-service-principal'
																? 'Client secret'
																: provider === 'dynamodb'
																	? 'AWS Secret Access Key'
																	: 'Password'}
														</label>
														{#if hasStoredPassword && storedPasswordMatchesAuth}
															<button
																type="button"
																class="text-muted-foreground hover:text-destructive cursor-pointer text-[11px] font-medium"
																onclick={clearStoredPassword}
																disabled={action !== null}
															>
																{clearPasswordConfirm
																	? 'Remove stored password'
																	: 'Keychain · clear'}
															</button>
														{/if}
													</div>
													<div class="relative">
														<input
															id="modal-password"
															type={showPassword ? 'text' : 'password'}
															class="rt-input h-8 w-full pr-9 text-[12.5px]"
															bind:value={password}
															placeholder={storedPasswordMatchesAuth
																? 'Stored in OS keychain (blank to keep)'
																: provider === 'dynamodb'
																	? 'Default AWS chain'
																	: 'Enter password'}
															disabled={action !== null}
														/>
														<button
															type="button"
															class="rt-toolbar-button absolute top-1/2 right-1 h-6 w-6 -translate-y-1/2 cursor-pointer"
															onclick={() => (showPassword = !showPassword)}
															aria-label={showPassword ? 'Hide password' : 'Show password'}
														>
															{#if showPassword}
																<EyeOff class="h-3.5 w-3.5" aria-hidden="true" />
															{:else}
																<Eye class="h-3.5 w-3.5" aria-hidden="true" />
															{/if}
														</button>
													</div>
												</div>
											{/if}
										</div>

										{#if sqlServerUsesClientId || sqlServerUsesTenantId}
											<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
												{#if sqlServerUsesClientId}
													<div class={sqlServerUsesTenantId ? '' : 'sm:col-span-2'}>
														<label
															for="modal-sqlserver-client-id"
															class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
														>
															{sqlServerAuthMode === 'entra-managed-identity'
																? 'User-assigned client ID (optional)'
																: 'Application client ID'}
														</label>
														<input
															id="modal-sqlserver-client-id"
															class="rt-input h-8 w-full font-mono text-[12.5px]"
															bind:value={sqlServerEntraClientId}
															placeholder="00000000-0000-0000-0000-000000000000"
															disabled={action !== null}
														/>
													</div>
												{/if}
												{#if sqlServerUsesTenantId}
													<div>
														<label
															for="modal-sqlserver-tenant-id"
															class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
														>
															Tenant ID
														</label>
														<input
															id="modal-sqlserver-tenant-id"
															class="rt-input h-8 w-full font-mono text-[12.5px]"
															bind:value={sqlServerEntraTenantId}
															placeholder="00000000-0000-0000-0000-000000000000"
															disabled={action !== null}
														/>
													</div>
												{/if}
											</div>
										{/if}
									</div>
								{/if}
							</div>
						{:else if activeTab === 'ssh'}
							<div class="space-y-4">
								{#if sshUnavailableReason}
									<div
										class="flex items-start gap-2.5 rounded-lg border bg-[var(--surface-sunken)] p-3.5"
									>
										<Network
											class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0"
											aria-hidden="true"
										/>
										<div>
											<p class="text-[12.5px] font-semibold">SSH tunnel unavailable</p>
											<p class="text-muted-foreground mt-1 text-[11.5px] leading-relaxed">
												{sshUnavailableReason}
											</p>
										</div>
									</div>
								{:else}
									<label class="flex cursor-pointer items-center gap-2.5 select-none">
										<input type="checkbox" bind:checked={sshEnabled} disabled={action !== null} />
										<span>
											<span class="text-foreground block text-[12.5px] font-semibold">
												Enable SSH tunnel
											</span>
											<span class="text-muted-foreground block text-[11.5px]">
												Forward database traffic through a bastion host.
											</span>
										</span>
									</label>

									<div class="space-y-3.5 border-t pt-4 {!sshEnabled ? 'opacity-50' : ''}">
										{#if sshConfigHostOptions.length > 0}
											<div>
												<label
													for="modal-ssh-config-host"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Import from ~/.ssh/config
												</label>
												<FilterCombobox
													id="modal-ssh-config-host"
													options={sshConfigHostOptions}
													value={selectedSSHConfigAlias}
													onChange={applySSHConfigHost}
													disabled={action !== null}
													triggerClass="h-8 px-2.5 text-[12.5px]"
													placeholder="Select an SSH alias to autofill host, user, and key"
												/>
											</div>
										{/if}

										<div class="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_88px_156px]">
											<div>
												<label
													for="modal-ssh-host"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													SSH host
												</label>
												<input
													id="modal-ssh-host"
													class="rt-input h-8 w-full font-mono text-[12.5px]"
													bind:value={sshHost}
													placeholder="bastion.example.com"
													disabled={action !== null || !sshEnabled}
												/>
											</div>
											<div>
												<label
													for="modal-ssh-port"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Port
												</label>
												<input
													id="modal-ssh-port"
													class="rt-input h-8 w-full font-mono text-[12.5px]"
													bind:value={sshPort}
													placeholder={CONNECTION_DEFAULTS.sshPort}
													disabled={action !== null || !sshEnabled}
												/>
											</div>
											<div>
												<label
													for="modal-ssh-user"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Username
												</label>
												<input
													id="modal-ssh-user"
													class="rt-input h-8 w-full text-[12.5px]"
													bind:value={sshUser}
													placeholder="ubuntu"
													disabled={action !== null || !sshEnabled}
												/>
											</div>
										</div>

										<div>
											<label
												for="modal-ssh-auth"
												class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
											>
												Authentication
											</label>
											<FilterCombobox
												id="modal-ssh-auth"
												options={sshAuthOptions}
												value={sshAuthMode}
												onChange={(value) => {
													sshAuthMode = value;
													clearSSHCredentialsConfirm = false;
												}}
												searchable={false}
												disabled={action !== null || !sshEnabled}
												triggerClass="h-8 px-2.5 text-[12.5px]"
												placeholder="Select SSH authentication"
											/>
										</div>

										{#if sshAuthMode === 'private-key'}
											<div>
												<label
													for="modal-ssh-key"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Private key path
												</label>
												<div class="flex items-center gap-2">
													<input
														id="modal-ssh-key"
														class="rt-input h-8 min-w-0 flex-1 font-mono text-[12.5px]"
														bind:value={sshPrivateKeyPath}
														placeholder="~/.ssh/id_ed25519"
														disabled={action !== null || !sshEnabled}
													/>
													<button
														type="button"
														class="rt-secondary-button inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 px-2.5 text-[12px] font-medium"
														onclick={chooseSSHPrivateKeyFile}
														disabled={action !== null || !sshEnabled}
														aria-label="Browse for SSH private key"
													>
														<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
														<span>Browse</span>
													</button>
												</div>
											</div>
											<div>
												<div class="mb-1.5 flex items-center justify-between gap-2">
													<label
														for="modal-ssh-passphrase"
														class="text-muted-foreground text-[11.5px] font-medium"
													>
														Key passphrase
													</label>
													{#if hasStoredSSHKeyPassphrase}
														<span class="text-muted-foreground text-[11px]">Stored in keychain</span
														>
													{/if}
												</div>
												<div class="relative">
													<input
														id="modal-ssh-passphrase"
														type={showSSHSecret ? 'text' : 'password'}
														class="rt-input h-8 w-full pr-9 text-[12.5px]"
														bind:value={sshKeyPassphrase}
														placeholder={hasStoredSSHKeyPassphrase
															? 'Stored in OS keychain (blank to keep)'
															: 'Optional for encrypted keys'}
														disabled={action !== null || !sshEnabled}
													/>
													<button
														type="button"
														class="rt-toolbar-button absolute top-1/2 right-1 h-6 w-6 -translate-y-1/2 cursor-pointer"
														onclick={() => (showSSHSecret = !showSSHSecret)}
														aria-label={showSSHSecret
															? 'Hide SSH key passphrase'
															: 'Show SSH key passphrase'}
													>
														{#if showSSHSecret}
															<EyeOff class="h-3.5 w-3.5" aria-hidden="true" />
														{:else}
															<Eye class="h-3.5 w-3.5" aria-hidden="true" />
														{/if}
													</button>
												</div>
											</div>
										{:else if sshAuthMode === 'password'}
											<div>
												<div class="mb-1.5 flex items-center justify-between gap-2">
													<label
														for="modal-ssh-password"
														class="text-muted-foreground text-[11.5px] font-medium"
													>
														SSH password
													</label>
													{#if hasStoredSSHPassword}
														<span class="text-muted-foreground text-[11px]">Stored in keychain</span
														>
													{/if}
												</div>
												<div class="relative">
													<input
														id="modal-ssh-password"
														type={showSSHSecret ? 'text' : 'password'}
														class="rt-input h-8 w-full pr-9 text-[12.5px]"
														bind:value={sshPassword}
														placeholder={hasStoredSSHPassword
															? 'Stored in OS keychain (blank to keep)'
															: 'Enter SSH password'}
														disabled={action !== null || !sshEnabled}
													/>
													<button
														type="button"
														class="rt-toolbar-button absolute top-1/2 right-1 h-6 w-6 -translate-y-1/2 cursor-pointer"
														onclick={() => (showSSHSecret = !showSSHSecret)}
														aria-label={showSSHSecret ? 'Hide SSH password' : 'Show SSH password'}
													>
														{#if showSSHSecret}
															<EyeOff class="h-3.5 w-3.5" aria-hidden="true" />
														{:else}
															<Eye class="h-3.5 w-3.5" aria-hidden="true" />
														{/if}
													</button>
												</div>
											</div>
										{:else}
											<p class="text-muted-foreground text-[11.5px] leading-relaxed">
												{APPLICATION.name} uses your local SSH agent (<code>SSH_AUTH_SOCK</code>).
												No private keys or passwords are stored in the profile.
											</p>
										{/if}

										<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
											<div>
												<label
													for="modal-known-hosts"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Known hosts file
												</label>
												<div class="flex items-center gap-1.5">
													<input
														id="modal-known-hosts"
														class="rt-input h-8 min-w-0 flex-1 font-mono text-[12.5px]"
														bind:value={sshKnownHostsPath}
														placeholder="~/.ssh/known_hosts"
														disabled={action !== null || !sshEnabled}
													/>
													<button
														type="button"
														class="rt-secondary-button inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center"
														onclick={chooseSSHKnownHostsFile}
														disabled={action !== null || !sshEnabled}
														title="Browse for known_hosts file"
														aria-label="Browse for SSH known_hosts file"
													>
														<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
													</button>
												</div>
											</div>
											<div>
												<label
													for="modal-host-fingerprint"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Pinned SHA256 fingerprint
												</label>
												<input
													id="modal-host-fingerprint"
													class="rt-input h-8 w-full font-mono text-[12.5px]"
													bind:value={sshHostKeyFingerprint}
													placeholder="SHA256:… (optional)"
													disabled={action !== null || !sshEnabled}
												/>
											</div>
										</div>

										<div class="flex items-start justify-between gap-3 pt-1">
											<p class="text-muted-foreground text-[11.5px] leading-relaxed">
												Host keys are strictly verified via pinned fingerprint or
												<code>known_hosts</code>. The database host in General resolves from the SSH
												server.
											</p>
											{#if editingId && (hasStoredSSHPassword || hasStoredSSHKeyPassphrase)}
												<button
													type="button"
													class="text-muted-foreground hover:text-destructive shrink-0 cursor-pointer text-[11.5px] font-medium"
													onclick={clearStoredSSHCredentials}
													disabled={action !== null}
												>
													{clearSSHCredentialsConfirm ? 'Confirm remove' : 'Clear SSH secret'}
												</button>
											{/if}
										</div>
									</div>
								{/if}
							</div>
						{:else if activeTab === 'tls'}
							<div class="space-y-4">
								<div>
									<label
										for="modal-ssl"
										class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
									>
										TLS mode
									</label>
									<FilterCombobox
										id="modal-ssl"
										options={sslOptions}
										value={sslMode}
										onChange={(value) => (sslMode = normalizeTLSModeForProvider(value, provider))}
										searchable={false}
										disabled={action !== null}
										triggerClass="h-8 px-2.5 text-[12.5px]"
										placeholder="Select TLS mode"
									/>
									{#if provider === 'sqlserver' && sslMode === 'strict'}
										<p class="text-muted-foreground mt-1.5 text-[11.5px] leading-relaxed">
											TDS 8.0 verifies both the server certificate and hostname.
											{'Use SQL Server 2025+ on Linux; SQL Server 2022 Linux accepts Verify full (TDS 7.4), while 2022 Windows and Azure SQL support Strict. Add a CA path below only when the issuer is not in the system trust store.'}
										</p>
									{/if}
								</div>

								{#if provider === 'oracle'}
									<div class="space-y-3 border-t pt-4">
										<div class="flex items-center justify-between gap-3">
											<div>
												<p class="text-[12.5px] font-semibold">Oracle Wallet</p>
												<p class="text-muted-foreground mt-0.5 text-[11.5px]">
													Optional TCPS trust store (<code>ewallet.p12</code> or
													<code>cwallet.sso</code>).
												</p>
											</div>
											<div class="flex items-center gap-1.5">
												{#if oracleWalletPath}
													<button
														type="button"
														class="text-muted-foreground hover:text-destructive cursor-pointer px-2 text-[11.5px] font-medium"
														onclick={removeOracleWallet}
														disabled={action !== null}
													>
														Remove
													</button>
												{/if}
												<button
													type="button"
													class="rt-secondary-button inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 px-2.5 text-[12px] font-medium"
													onclick={() => void chooseOracleWallet()}
													disabled={action !== null}
												>
													<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
													<span>{oracleWalletPath ? 'Change' : 'Choose directory'}</span>
												</button>
											</div>
										</div>

										{#if oracleWalletPath}
											<div>
												<label
													for="modal-oracle-wallet-path"
													class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
												>
													Wallet directory
												</label>
												<input
													id="modal-oracle-wallet-path"
													class="rt-input h-8 w-full font-mono text-[12.5px]"
													value={oracleWalletPath}
													readonly
													disabled={action !== null}
												/>
												<p class="text-muted-foreground mt-1 text-[11.5px]">
													{oracleWalletHasAutoLogin
														? 'Auto-login wallet detected; password is optional.'
														: 'Password-protected wallet detected.'}
												</p>
											</div>
											<div>
												<div class="mb-1.5 flex items-center justify-between gap-2">
													<label
														for="modal-oracle-wallet-password"
														class="text-muted-foreground text-[11.5px] font-medium"
													>
														Wallet password
													</label>
													{#if hasStoredOracleWalletPassword}
														<button
															type="button"
															class="text-muted-foreground hover:text-destructive cursor-pointer text-[11px] font-medium"
															onclick={clearStoredOracleWalletPassword}
															disabled={action !== null}
														>
															{clearOracleWalletPasswordConfirm
																? 'Confirm remove'
																: 'Keychain · clear'}
														</button>
													{/if}
												</div>
												<div class="relative">
													<input
														id="modal-oracle-wallet-password"
														type={showOracleWalletPassword ? 'text' : 'password'}
														class="rt-input h-8 w-full pr-9 text-[12.5px]"
														bind:value={oracleWalletPassword}
														placeholder={hasStoredOracleWalletPassword
															? 'Stored in OS keychain (blank to keep)'
															: oracleWalletPasswordRequired
																? 'Enter Wallet password'
																: 'Optional for auto-login'}
														disabled={action !== null}
													/>
													<button
														type="button"
														class="rt-toolbar-button absolute top-1/2 right-1 h-6 w-6 -translate-y-1/2 cursor-pointer"
														onclick={() => (showOracleWalletPassword = !showOracleWalletPassword)}
														aria-label={showOracleWalletPassword
															? 'Hide Oracle Wallet password'
															: 'Show Oracle Wallet password'}
													>
														{#if showOracleWalletPassword}
															<EyeOff class="h-3.5 w-3.5" aria-hidden="true" />
														{:else}
															<Eye class="h-3.5 w-3.5" aria-hidden="true" />
														{/if}
													</button>
												</div>
											</div>
										{/if}
									</div>
								{/if}

								{#if !oracleUsesWallet && tlsModeVerifiesServerCertificate(sslMode)}
									<div class="space-y-3 border-t pt-4">
										<div>
											<label
												for="modal-root-cert"
												class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
											>
												CA certificate path
											</label>
											<input
												id="modal-root-cert"
												class="rt-input h-8 w-full font-mono text-[12.5px]"
												bind:value={sslRootCert}
												placeholder="/path/to/root.crt"
												disabled={action !== null}
											/>
										</div>
										{#if selectedProvider.supportsClientCertificates}
											<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
												<div>
													<label
														for="modal-client-cert"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														Client certificate path
													</label>
													<input
														id="modal-client-cert"
														class="rt-input h-8 w-full font-mono text-[12.5px]"
														bind:value={sslCert}
														placeholder="/path/to/client.crt"
														disabled={action !== null}
													/>
												</div>
												<div>
													<label
														for="modal-client-key"
														class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
													>
														Client key path
													</label>
													<input
														id="modal-client-key"
														class="rt-input h-8 w-full font-mono text-[12.5px]"
														bind:value={sslKey}
														placeholder="/path/to/client.key"
														disabled={action !== null}
													/>
												</div>
											</div>
										{/if}
									</div>
								{/if}
							</div>
						{:else if activeTab === 'safety'}
							<div class="space-y-5">
								<div>
									<span class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium">
										Environment
									</span>
									<div
										class="grid grid-cols-4 gap-1 rounded-lg border bg-[var(--surface-sunken)] p-1"
										role="group"
										aria-label="Connection environment"
									>
										{#each CONNECTION_ENVIRONMENTS as env (env.value)}
											{@const active = connectionEnvironment === env.value}
											<button
												type="button"
												class="h-7 cursor-pointer rounded-md px-2 text-[12px] transition-colors {active
													? 'text-foreground bg-[var(--surface-raised)] font-semibold shadow-xs'
													: 'text-muted-foreground hover:text-foreground font-medium'}"
												onclick={() => selectEnvironment(env.value)}
												disabled={action !== null}
												aria-pressed={active}
											>
												{shortEnvLabel(env.value, env.label)}
											</button>
										{/each}
									</div>
									<p class="text-muted-foreground mt-1.5 text-[11.5px]">
										Production profiles add a top warning bar and default to read-only protection.
									</p>
								</div>

								<div>
									<span class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium">
										Write protection
									</span>
									<div class="grid grid-cols-2 gap-2" role="group" aria-label="Write access mode">
										{#each CONNECTION_ACCESS_MODES as mode (mode.value)}
											{@const active = accessMode === mode.value}
											<button
												type="button"
												class="cursor-pointer rounded-lg border p-3 text-left transition-colors {active
													? 'border-[var(--brand-border)] bg-[var(--brand-soft)]'
													: 'border-border bg-[var(--surface-sunken)] hover:bg-[var(--surface-hover)]'}"
												onclick={() => {
													accessMode = normalizeConnectionAccessMode(
														mode.value,
														connectionEnvironment
													);
													accessModeTouched = true;
												}}
												disabled={action !== null}
												aria-pressed={active}
											>
												<div class="text-foreground text-[12.5px] font-semibold">{mode.label}</div>
												<div class="text-muted-foreground mt-0.5 text-[11.5px] leading-snug">
													{mode.value === 'read-only'
														? 'Blocks mutations until explicitly unlocked in the header.'
														: 'Allows standard queries, inserts, updates, and DDL.'}
												</div>
											</button>
										{/each}
									</div>
								</div>

								<div>
									<label
										for="modal-tags"
										class="text-muted-foreground mb-1.5 block text-[11.5px] font-medium"
									>
										Tags
									</label>
									<TagChipInput
										id="modal-tags"
										{tags}
										suggestions={existingTags}
										onChange={(next) => (tags = next)}
										disabled={action !== null}
									/>
								</div>
							</div>
						{/if}
					{/if}
				</div>

				<!-- Footer -->
				<footer class="flex h-13 shrink-0 items-center justify-between gap-3 border-t px-5">
					<div class="flex items-center gap-1.5">
						{#if editingId}
							<button
								type="button"
								class="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors {deleteConfirm
									? 'bg-danger text-on-solid font-semibold'
									: 'text-muted-foreground hover:bg-danger-soft hover:text-danger-foreground'}"
								onclick={deleteProfile}
								disabled={action !== null}
							>
								{#if action === 'delete'}
									<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
								{:else}
									<Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
								{/if}
								<span>{deleteConfirm ? 'Confirm delete' : 'Delete'}</span>
							</button>
						{/if}
						{#if activeEditingSession}
							<button
								type="button"
								class="text-danger-foreground hover:bg-danger-soft inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-[12px] font-medium transition-colors disabled:opacity-50"
								onclick={() => void disconnectEditingProfile()}
								disabled={action !== null}
							>
								<Unplug class="h-3.5 w-3.5" aria-hidden="true" />
								<span>Disconnect</span>
							</button>
						{/if}
					</div>

					<div class="flex items-center gap-2">
						{#if selectedProvider}
							{#if action === 'test' || action === 'connect'}
								<button
									type="button"
									class="border-danger-border bg-danger-soft text-danger-foreground inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[12px] font-semibold transition-colors disabled:opacity-50"
									onclick={cancelConnection}
									disabled={cancellingConnection}
								>
									{#if cancellingConnection}
										<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
										<span>Cancelling</span>
									{:else}
										<X class="h-3.5 w-3.5" aria-hidden="true" />
										<span>Cancel · {connectionElapsedSeconds}s</span>
									{/if}
								</button>
							{:else}
								<button
									type="button"
									class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium disabled:opacity-50"
									onclick={testProfileConnection}
									disabled={action !== null}
								>
									<Activity class="h-3.5 w-3.5" aria-hidden="true" />
									<span>Test</span>
								</button>
								<button
									type="button"
									class="rt-secondary-button inline-flex h-8 cursor-pointer items-center gap-1.5 px-3 text-[12px] font-medium disabled:opacity-50"
									onclick={saveProfile}
									disabled={action !== null}
								>
									{#if action === 'save'}
										<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
									{:else}
										<Save class="h-3.5 w-3.5" aria-hidden="true" />
									{/if}
									<span>Save</span>
								</button>
								<button
									type="submit"
									class="rt-primary-button inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-3.5 text-[12px] font-semibold disabled:opacity-50"
									disabled={action !== null}
								>
									<Play class="h-3 w-3" fill="currentColor" aria-hidden="true" />
									<span>{activeEditingSession ? 'Save & Reconnect' : 'Save & Connect'}</span>
								</button>
							{/if}
						{:else}
							<button
								type="button"
								class="rt-secondary-button h-8 cursor-pointer px-3 text-[12px] font-medium"
								onclick={closeModal}
							>
								Cancel
							</button>
						{/if}
					</div>
				</footer>
			</form>
		</div>
	</div>
{/if}
