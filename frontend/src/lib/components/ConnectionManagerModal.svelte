<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Connect,
		ConnectWithProfile,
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
		connectionEnvironmentOption,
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
		AlertCircle,
		ArrowLeft,
		Check,
		ChevronDown,
		Database,
		Eye,
		EyeOff,
		FilePlus2,
		FolderOpen,
		Link2,
		Loader2,
		Lock,
		Network,
		Play,
		Plus,
		Save,
		Search,
		Server,
		ShieldCheck,
		Trash2,
		Unplug,
		X
	} from 'lucide-svelte';

	interface Props {
		open: boolean;
		onClose: () => void;
		onConnected?: () => void;
		initialProfileId?: string | null;
		startNew?: boolean;
	}

	let {
		open,
		onClose,
		onConnected = () => {},
		initialProfileId = null,
		startNew = false
	}: Props = $props();

	const providers = DATABASE_PROVIDERS;
	const sshAuthOptions = SSH_AUTH_OPTIONS.map((option) => ({ ...option }));
	const environmentOptions = CONNECTION_ENVIRONMENTS.map(({ value, label }) => ({
		value,
		label
	}));
	const accessModeOptions = CONNECTION_ACCESS_MODES.map(({ value, label }) => ({
		value,
		label
	}));
	const oracleConnectionModeOptions = ORACLE_CONNECTION_MODES.map((option) => ({ ...option }));
	const sqlServerAuthModeOptions = SQL_SERVER_AUTH_MODES.map(({ value, label }) => ({
		value,
		label
	}));

	let profiles = $state<db.SavedConnection[]>([]);
	let searchQuery = $state('');
	let loadingProfiles = $state(false);
	let editingId = $state<string | null>(null);
	let action = $state<'save' | 'connect' | 'delete' | null>(null);
	let message = $state('');
	let messageLevel = $state<'info' | 'error' | 'success'>('info');
	let deleteConfirm = $state(false);
	let showPassword = $state(false);
	let hasStoredPassword = $state(false);
	let clearPasswordConfirm = $state(false);
	let sshExpanded = $state(false);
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
	let tagsText = $state('');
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

	const filteredProfiles = $derived(
		searchQuery.trim()
			? profiles.filter((profile) => {
					const config = profile.config;
					return `${config.name} ${config.driver || CONNECTION_DEFAULTS.provider} ${config.host} ${config.db} ${config.folder || ''} ${(config.tags || []).join(' ')}`
						.toLowerCase()
						.includes(searchQuery.trim().toLowerCase());
				})
			: profiles
	);
	const groupedProfiles = $derived.by(() => {
		const groups = new Map<string, db.SavedConnection[]>();
		for (const profile of filteredProfiles) {
			const group = profile.config.folder?.trim() || 'Ungrouped';
			groups.set(group, [...(groups.get(group) || []), profile]);
		}
		return [...groups.entries()]
			.sort(([left], [right]) => {
				if (left === 'Ungrouped') return 1;
				if (right === 'Ungrouped') return -1;
				return left.localeCompare(right);
			})
			.map(([name, items]) => ({ name, items }));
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

	$effect(() => {
		if (open && !loadedForOpen) {
			loadedForOpen = true;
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
		loadingProfiles = true;
		try {
			const response = await GetSavedConnections();
			if (response.errors?.length) {
				throw createServiceError(response.errors[0], 'Could not load saved connections');
			}
			profiles = response.data || [];

			if (createNew) {
				newProfile();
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
			}
		} catch (error: any) {
			showMessage(error?.message || 'Could not load saved connections', 'error');
		} finally {
			loadingProfiles = false;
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
		tagsText = (config.tags || []).join(', ');
		const profileProvider = (config.driver as ProviderId) || CONNECTION_DEFAULTS.provider;
		host =
			profileProvider === 'sqlite'
				? ''
				: profileProvider === 'dynamodb'
					? config.host || ''
					: config.host || CONNECTION_DEFAULTS.host;
		port =
			profileProvider === 'sqlite'
				? ''
				: profileProvider === 'dynamodb'
					? config.port || ''
					: config.port ||
						providers.find((item) => item.id === profileProvider)?.defaultPort ||
						DATABASE_PROVIDERS.find((item) => item.id === CONNECTION_DEFAULTS.provider)
							?.defaultPort ||
						'';
		username = config.user || '';
		password = '';
		hasStoredPassword = Boolean(profile.hasPassword);
		clearPasswordConfirm = false;
		databaseName = config.db || '';
		sslMode = normalizeTLSModeForProvider(config.sslMode, profileProvider);
		sslRootCert = config.sslRootCert || '';
		sslCert = config.sslCert || '';
		sslKey = config.sslKey || '';
		sshEnabled = Boolean(config.sshEnabled);
		sshExpanded = Boolean(config.sshEnabled);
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
		deleteConfirm = false;
		message = '';
	}

	function newProfile() {
		editingId = null;
		connectionName = '';
		connectionEnvironment = CONNECTION_DEFAULTS.environment;
		accessMode = CONNECTION_DEFAULTS.accessMode;
		accessModeTouched = false;
		folder = '';
		tagsText = '';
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
		sshExpanded = false;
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
				connectionName = parsed.suggestedName;
			}
			importUrlText = '';
			showUrlImport = false;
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
				`Disconnected from “${editingProfile.config.name || editingProfile.config.db}”.`,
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
			tags: tagsText
				.split(',')
				.map((tag) => tag.trim())
				.filter(Boolean),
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
			showMessage('Add a profile name before saving.', 'error');
			return false;
		}
		if (!provider) {
			showMessage('Choose a database provider first.', 'error');
			return false;
		}
		if (!tlsModeAvailableForProvider(sslMode, provider)) {
			showMessage('Strict (TDS 8.0) TLS is available only for SQL Server.', 'error');
			return false;
		}
		if (provider === 'sqlite' && !databaseName.trim()) {
			showMessage('Choose an existing SQLite file or a path for a new database.', 'error');
			return false;
		}
		if (
			provider === 'oracle' &&
			oracleConnectionMode === 'tns' &&
			(!oracleTnsConfigPath.trim() || !oracleTnsAlias.trim())
		) {
			showMessage('Choose a tnsnames.ora file and TNS alias.', 'error');
			return false;
		}
		if (provider === 'dynamodb') {
			if (!databaseName.trim()) {
				showMessage('Enter an AWS region (for example us-east-1 or ap-southeast-1).', 'error');
				return false;
			}
		} else if (
			provider === 'mongodb' &&
			(host.trim().startsWith('mongodb://') || host.trim().startsWith('mongodb+srv://'))
		) {
			if (!databaseName.trim()) {
				showMessage('Database name is required.', 'error');
				return false;
			}
		} else if (
			provider !== 'sqlite' &&
			!(provider === 'oracle' && oracleConnectionMode === 'tns') &&
			(!host.trim() || !port.trim() || !databaseName.trim())
		) {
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
				showMessage(
					'Enter the username required by the selected SQL Server authentication.',
					'error'
				);
				return false;
			}
			if (sqlServerUsesPassword && !password && !(editingId && storedPasswordMatchesAuth)) {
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
				showMessage('Enter the Microsoft Entra application client ID.', 'error');
				return false;
			}
			if (sqlServerUsesTenantId && !sqlServerEntraTenantId.trim()) {
				showMessage('Enter the Microsoft Entra tenant ID.', 'error');
				return false;
			}
			if (sqlServerAuthMode.startsWith('entra-') && sslMode === 'disable') {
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
			showMessage('Enter the password for the selected Oracle Wallet.', 'error');
			return false;
		}
		if (provider !== 'sqlite' && sshEnabled) {
			if (!sshHost.trim() || !sshUser.trim()) {
				showMessage('SSH host and username are required when the tunnel is enabled.', 'error');
				sshExpanded = true;
				return false;
			}
			if (sshAuthMode === 'password' && !sshPassword && !(editingId && hasStoredSSHPassword)) {
				showMessage('Enter the SSH password or choose another authentication method.', 'error');
				sshExpanded = true;
				return false;
			}
			if (sshAuthMode === 'private-key' && !sshPrivateKeyPath.trim()) {
				showMessage('Choose an SSH private key for private-key authentication.', 'error');
				sshExpanded = true;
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
			sshExpanded = false;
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
			sshExpanded = false;
		}
		message = '';
	}

	function profileEndpoint(profile: db.SavedConnection): string {
		const config = profile.config;
		if ((config.driver || CONNECTION_DEFAULTS.provider) === 'sqlite') return config.db;
		if ((config.driver || CONNECTION_DEFAULTS.provider) === 'redis') {
			return `${config.host}:${config.port || '6379'} / db ${config.db || '0'}`;
		}
		if ((config.driver || CONNECTION_DEFAULTS.provider) === 'dynamodb') {
			return config.host
				? `${config.host}${config.port ? `:${config.port}` : ''} · ${config.db || 'us-east-1'}`
				: `AWS · ${config.db || 'us-east-1'}`;
		}
		if (
			(config.driver || CONNECTION_DEFAULTS.provider) === 'mongodb' &&
			config.host?.startsWith('mongodb')
		) {
			return config.host;
		}
		if (
			(config.driver || CONNECTION_DEFAULTS.provider) === 'oracle' &&
			config.oracleConnectionMode === 'tns'
		) {
			const file = config.oracleTnsConfigPath?.split(/[\\/]/).pop() || 'tnsnames.ora';
			return `${config.oracleTnsAlias || config.db} · ${file}`;
		}
		return `${config.host}:${config.port}/${config.db}`;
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
		sshExpanded = true;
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
			sshExpanded = false;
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
			sshExpanded = false;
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
			updateStatus(`Saved connection profile “${connectionName}”`, 'success');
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
			showMessage('Press “Remove stored password” again to confirm.', 'info');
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
			showMessage('Press “Remove stored SSH secret” again to confirm.', 'info');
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
			showMessage('Press “Remove Wallet password” again to confirm.', 'info');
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
			newProfile();
			await loadProfiles();
			showMessage(`Deleted “${deletedName}”.`, 'success');
		} catch (error: any) {
			showMessage(error?.message || 'Could not delete connection profile', 'error');
		} finally {
			action = null;
			deleteConfirm = false;
		}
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
			class="rt-popover relative flex h-[min(660px,calc(100vh-40px))] w-[min(940px,calc(100vw-40px))] flex-col overflow-hidden rounded-xl"
			role="dialog"
			aria-modal="true"
			aria-labelledby="connection-manager-title"
		>
			<div class="grid min-h-0 flex-1 grid-cols-[252px_minmax(0,1fr)]">
				<aside class="flex min-h-0 flex-col border-r bg-[var(--sidebar)]">
					<div class="flex h-12 shrink-0 items-center justify-between border-b px-3.5">
						<h2 id="connection-manager-title" class="text-[13px] font-bold tracking-[-0.01em]">
							Connections
						</h2>
						<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
							{filteredProfiles.length}
						</span>
					</div>

					<div class="flex shrink-0 items-center gap-1.5 border-b p-2">
						<div class="relative min-w-0 flex-1">
							<Search
								class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2"
								aria-hidden="true"
							/>
							<input
								type="search"
								aria-label="Search saved profiles"
								class="rt-input h-8 w-full pr-2.5 pl-8 text-[12px]"
								placeholder="Filter profiles…"
								bind:value={searchQuery}
							/>
						</div>
						<button
							type="button"
							class="rt-primary-button inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md"
							onclick={newProfile}
							title="New connection"
							aria-label="New connection"
						>
							<Plus class="h-4 w-4" aria-hidden="true" />
						</button>
					</div>

					<div class="min-h-0 flex-1 overflow-auto p-2">
						{#if loadingProfiles}
							<div
								class="text-muted-foreground flex items-center justify-center gap-2 py-10 text-[12px]"
							>
								<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
								Loading profiles
							</div>
						{:else if filteredProfiles.length === 0}
							<div class="text-muted-foreground px-4 py-10 text-center">
								<Database class="mx-auto h-5 w-5 opacity-60" aria-hidden="true" />
								<p class="mt-2 text-[12px] font-semibold">
									{searchQuery ? 'No matching profiles' : 'No saved profiles'}
								</p>
							</div>
						{:else}
							<div class="space-y-3">
								{#each groupedProfiles as group (group.name)}
									<div>
										<div
											class="text-muted-foreground flex items-center gap-1.5 px-2 py-1 text-[11px] font-semibold"
										>
											<FolderOpen class="h-3 w-3" aria-hidden="true" />
											<span class="min-w-0 flex-1 truncate">{group.name}</span>
											<span class="font-mono text-[10px] tabular-nums">{group.items.length}</span>
										</div>
										<div class="space-y-1">
											{#each group.items as profile (profile.id)}
												{@const profileProvider =
													providers.find(
														(item) =>
															item.id === (profile.config.driver || CONNECTION_DEFAULTS.provider)
													) ?? providers[0]}
												{@const profileEnvironment = connectionEnvironmentOption(
													profile.config.environment
												)}
												{@const activeSession = findActiveConnection(profile)}
												<button
													type="button"
													class="group relative flex w-full cursor-pointer items-center gap-2.5 rounded-md border px-2.5 py-2 text-left transition-colors {editingId ===
													profile.id
														? 'text-foreground border-border bg-[var(--surface-raised)]'
														: 'text-muted-foreground hover:text-foreground border-transparent hover:bg-[var(--surface-hover)]'}"
													onclick={() => selectProfile(profile)}
												>
													{#if editingId === profile.id}
														<span
															class="bg-primary absolute top-1.5 bottom-1.5 left-0 w-[3px] rounded-r"
															aria-hidden="true"
														></span>
													{/if}
													<DatabaseIcon
														driver={profileProvider.id}
														framed
														frameClass="h-7 w-7 rounded"
														class="h-4 w-4"
													/>
													<span class="min-w-0 flex-1">
														<span class="block truncate text-[12px] font-semibold">
															{profile.config.name || 'Unnamed profile'}
														</span>
														<span class="mt-0.5 block truncate font-mono text-[10px]">
															{profile.config.tags?.[0]
																? `${profile.config.tags[0]} · ${profileEndpoint(profile)}`
																: profileEndpoint(profile)}
														</span>
													</span>
													<span
														class="h-2 w-2 shrink-0 rounded-full {profileEnvironment.dotClass}"
														title={profileEnvironment.label}
													></span>
													{#if activeSession}
														<span class="bg-success h-2 w-2 shrink-0 rounded-full" title="Connected"
														></span>
													{/if}
												</button>
											{/each}
										</div>
									</div>
								{/each}
							</div>
						{/if}
					</div>
				</aside>

				<form
					class="rt-connection-form flex min-h-0 min-w-0 flex-col bg-[var(--surface-raised)]"
					onsubmit={(event) => {
						event.preventDefault();
						void connectProfile();
					}}
				>
					<div class="flex h-12 shrink-0 items-center justify-between gap-3 border-b px-5">
						<div class="flex min-w-0 items-center gap-2.5">
							{#if selectedProvider}
								<button
									type="button"
									class="rt-toolbar-button h-7 shrink-0 cursor-pointer gap-1 px-2 text-[11px] font-medium"
									onclick={() => {
										provider = '';
										message = '';
									}}
									disabled={action !== null}
									aria-label="Back to database providers"
								>
									<ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
									Engines
								</button>
								<DatabaseIcon
									driver={selectedProvider.id}
									framed
									frameClass="h-7 w-7 rounded-md"
									class="h-4 w-4"
								/>
								<div class="min-w-0">
									<h3 class="truncate text-[13px] font-bold">
										{connectionName || `New ${selectedProvider.name}`}
									</h3>
									<p class="text-muted-foreground truncate font-mono text-[10.5px]">{endpoint}</p>
								</div>
							{:else}
								<h3 class="truncate text-[13px] font-bold">New connection</h3>
							{/if}
						</div>

						<div class="flex shrink-0 items-center gap-1.5">
							{#if selectedProvider}
								<button
									type="button"
									class="rt-toolbar-button h-7 shrink-0 cursor-pointer gap-1.5 px-2.5 text-[11px] font-medium"
									onclick={() => (showUrlImport = !showUrlImport)}
									disabled={action !== null}
								>
									<Link2 class="h-3.5 w-3.5" aria-hidden="true" />
									Paste URL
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
					</div>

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
							{#if action}
								<Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" aria-hidden="true" />
							{:else if messageLevel === 'success'}
								<Check class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							{:else}
								<AlertCircle class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							{/if}
							<span class="min-w-0 flex-1 break-words">{message}</span>
							{#if action === 'connect'}
								<span class="shrink-0 font-mono text-[11px] tabular-nums">
									{connectionElapsedSeconds}s / {CONNECTION_TIMEOUT_SECONDS}s
								</span>
							{/if}
						</div>
					{/if}

					<div class="min-h-0 flex-1 overflow-auto p-5">
						{#if !selectedProvider}
							<div class="mx-auto max-w-[580px] space-y-5 py-1">
								<div>
									<label
										for="modal-import-url-step1"
										class="text-muted-foreground !mb-1.5 !flex items-center gap-1.5 text-[11px] font-semibold"
									>
										<Link2 class="text-primary h-3.5 w-3.5 shrink-0" aria-hidden="true" />
										<span>Quick import from connection URL or .env</span>
									</label>
									<div class="flex gap-2">
										<input
											id="modal-import-url-step1"
											type="text"
											class="rt-input h-9 min-w-0 flex-1 font-mono text-[12px]"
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
											class="rt-primary-button h-9 shrink-0 cursor-pointer rounded-md px-3.5 text-[12px] font-semibold"
											onclick={applyConnectionURL}
											disabled={action !== null || !importUrlText.trim()}
										>
											Import
										</button>
									</div>
								</div>

								<div>
									<div class="mb-2.5 flex items-center justify-between">
										<span class="text-muted-foreground text-[11px] font-semibold">
											Select database engine
										</span>
										<span class="text-muted-foreground font-mono text-[11px] tabular-nums">
											{providers.length} engines
										</span>
									</div>

									<div class="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
										{#each providers as item (item.id)}
											<button
												type="button"
												class="group flex flex-col items-start gap-2.5 rounded-xl border p-3 text-left transition-colors {item.available
													? 'cursor-pointer bg-[var(--surface-sunken)] hover:border-[var(--brand-border)] hover:bg-[var(--brand-soft)]'
													: 'cursor-not-allowed bg-[var(--surface-sunken)] opacity-55'}"
												onclick={() => selectProvider(item)}
												disabled={!item.available}
											>
												<div class="flex w-full items-center justify-between">
													<DatabaseIcon
														driver={item.id}
														framed
														frameClass="h-9 w-9 rounded-lg bg-[var(--surface-raised)]"
														class="h-5 w-5"
													/>
													<span class="text-muted-foreground font-mono text-[10.5px]">
														{item.id === 'dynamodb'
															? 'AWS'
															: item.defaultPort
																? `:${item.defaultPort}`
																: 'File'}
													</span>
												</div>
												<div class="min-w-0">
													<div class="truncate text-[13px] font-semibold">{item.name}</div>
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
											class="!mb-0 !flex items-center gap-1.5 text-[11px] font-semibold"
										>
											<Link2 class="text-primary h-3.5 w-3.5 shrink-0" aria-hidden="true" />
											<span>Autofill from connection URL</span>
										</label>
										<button
											type="button"
											class="rt-toolbar-button h-6 w-6 cursor-pointer"
											onclick={() => (showUrlImport = false)}
											aria-label="Close URL import"
										>
											<X class="h-3.5 w-3.5" />
										</button>
									</div>
									<div class="mt-2 flex gap-2">
										<input
											id="modal-import-url-step2"
											type="text"
											class="rt-input h-8 min-w-0 flex-1 font-mono text-[12px]"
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
											class="rt-primary-button h-8 shrink-0 cursor-pointer rounded-md px-3 text-[12px] font-semibold"
											onclick={applyConnectionURL}
											disabled={action !== null || !importUrlText.trim()}
										>
											Apply
										</button>
									</div>
								</div>
							{/if}
							<div class="grid grid-cols-2 gap-x-4 gap-y-3.5">
								<div class="col-span-2 grid grid-cols-[minmax(0,1fr)_156px_156px] gap-3">
									<div>
										<label for="modal-connection-name">Profile name</label>
										<input
											id="modal-connection-name"
											bind:value={connectionName}
											placeholder="Production API"
											disabled={action !== null}
										/>
									</div>
									<div>
										<label for="modal-environment">Environment</label>
										<FilterCombobox
											id="modal-environment"
											options={environmentOptions}
											value={connectionEnvironment}
											onChange={selectEnvironment}
											searchable={false}
											disabled={action !== null}
											triggerClass="h-9 px-3 text-xs"
										/>
									</div>
									<div>
										<label for="modal-access-mode">Access mode</label>
										<FilterCombobox
											id="modal-access-mode"
											options={accessModeOptions}
											value={accessMode}
											onChange={(value) => {
												accessMode = normalizeConnectionAccessMode(value, connectionEnvironment);
												accessModeTouched = true;
											}}
											searchable={false}
											disabled={action !== null}
											triggerClass="h-9 px-3 text-xs"
										/>
									</div>
								</div>
								<div class="col-span-2 grid grid-cols-2 gap-3">
									<div>
										<label for="modal-folder">Folder</label>
										<input
											id="modal-folder"
											bind:value={folder}
											placeholder="Team or project (optional)"
											disabled={action !== null}
										/>
									</div>
									<div>
										<label for="modal-tags">Tags</label>
										<input
											id="modal-tags"
											bind:value={tagsText}
											placeholder="billing, cache (optional)"
											disabled={action !== null}
										/>
									</div>
								</div>

								{#if provider === 'sqlite'}
									<div class="col-span-2">
										<div class="mt-1 flex items-center gap-2 border-b pb-2">
											<Database class="text-muted-foreground h-3.5 w-3.5" />
											<span class="text-[12px] font-semibold">Local database file</span>
										</div>
									</div>
									<div class="col-span-2">
										<label for="modal-database">SQLite file path</label>
										<input
											id="modal-database"
											bind:value={databaseName}
											placeholder="/path/to/database.sqlite3"
											disabled={action !== null}
										/>
									</div>
									<div class="col-span-2 grid grid-cols-2 gap-3">
										<button
											type="button"
											class="rt-toolbar-button h-9 gap-2 px-3 text-[12px] font-semibold"
											onclick={() => void chooseSQLiteFile(false)}
											disabled={action !== null}
										>
											<FolderOpen class="h-3.5 w-3.5" />
											Open existing file
										</button>
										<button
											type="button"
											class="rt-toolbar-button h-9 gap-2 px-3 text-[12px] font-semibold"
											onclick={() => void chooseSQLiteFile(true)}
											disabled={action !== null}
										>
											<FilePlus2 class="h-3.5 w-3.5" />
											Create new file
										</button>
									</div>
									<div class="col-span-2 rounded-md border bg-[var(--surface-sunken)] px-3.5 py-3">
										<div class="text-[12px] font-semibold">Safe local defaults</div>
										<div class="text-muted-foreground mt-1.5 grid gap-1 text-[11px]">
											<span>• Foreign-key enforcement is enabled for every session.</span>
											<span>• WAL mode improves reader/writer concurrency.</span>
											<span
												>• Locked files wait up to five seconds and return an actionable error.</span
											>
										</div>
									</div>
								{:else}
									<div class="col-span-2 mt-1 flex items-center gap-2 border-b pb-2">
										<Server class="text-muted-foreground h-3.5 w-3.5" />
										<span class="text-[12px] font-semibold">{selectedProvider.name} connection</span
										>
									</div>
									{#if provider === 'oracle'}
										<div class="col-span-2">
											<label for="modal-oracle-connection-mode">Connection method</label>
											<FilterCombobox
												id="modal-oracle-connection-mode"
												options={oracleConnectionModeOptions}
												value={oracleConnectionMode}
												onChange={(value) => {
													oracleConnectionMode = value as OracleConnectionMode;
													if (value === 'tns') {
														sshEnabled = false;
														sshExpanded = false;
													}
												}}
												searchable={false}
												disabled={action !== null}
												triggerClass="h-9 px-3 text-xs"
											/>
										</div>
									{/if}
									{#if oracleUsesTNS}
										<div class="col-span-2">
											<label for="modal-oracle-tns-path">tnsnames.ora</label>
											<div class="flex gap-2">
												<input
													id="modal-oracle-tns-path"
													value={oracleTnsConfigPath}
													placeholder="Choose an Oracle Net configuration file"
													readonly
													disabled={action !== null}
												/>
												<button
													type="button"
													class="rt-toolbar-button border-border h-9 shrink-0 gap-1.5 px-3 text-[12px] font-semibold"
													onclick={() => void chooseOracleTNSFile()}
													disabled={action !== null}
												>
													<FolderOpen class="h-3.5 w-3.5" />
													Choose file
												</button>
											</div>
										</div>
										<div class="col-span-2">
											<label for="modal-oracle-tns-alias">TNS alias</label>
											<FilterCombobox
												id="modal-oracle-tns-alias"
												options={oracleTnsAliasOptions}
												value={oracleTnsAlias}
												onChange={(value) => (oracleTnsAlias = value)}
												searchable={oracleTnsAliasOptions.length > 6}
												disabled={action !== null || oracleTnsAliasOptions.length === 0}
												triggerClass="h-9 px-3 text-xs"
												placeholder="Choose a TNS alias"
											/>
											<p class="text-muted-foreground mt-1 text-[11px] leading-relaxed">
												The reviewed descriptor supplies host, port, protocol, and service name.
												Included files are not followed automatically.
											</p>
										</div>
									{:else}
										<div>
											<label for="modal-host">
												{provider === 'dynamodb'
													? 'Custom endpoint (optional)'
													: provider === 'mongodb'
														? 'Host or URI'
														: 'Host'}
											</label>
											<input
												id="modal-host"
												bind:value={host}
												placeholder={provider === 'dynamodb'
													? 'Blank for AWS Cloud, or http://localhost:8000'
													: provider === 'mongodb'
														? '127.0.0.1 or mongodb+srv://cluster.mongodb.net'
														: CONNECTION_DEFAULTS.host}
												disabled={action !== null}
											/>
										</div>
										<div class="grid grid-cols-[112px_minmax(0,1fr)] gap-3">
											<div>
												<label for="modal-port">
													{provider === 'dynamodb' ? 'Port (optional)' : 'Port'}
												</label>
												<input
													id="modal-port"
													bind:value={port}
													placeholder={provider === 'dynamodb'
														? '8000'
														: selectedProvider.defaultPort}
													disabled={action !== null}
												/>
											</div>
											<div>
												<label for="modal-database">{selectedProvider.databaseLabel}</label>
												<input
													id="modal-database"
													bind:value={databaseName}
													placeholder={selectedProvider.defaultDatabase}
													disabled={action !== null}
												/>
											</div>
										</div>
									{/if}

									<div class="col-span-2 mt-1 flex items-center gap-2 border-b pb-2">
										<Lock class="text-muted-foreground h-3.5 w-3.5" />
										<span class="text-[12px] font-semibold">Authentication & TLS</span>
									</div>
									{#if provider === 'sqlserver'}
										<div class="col-span-2">
											<label for="modal-sqlserver-auth">Authentication method</label>
											<FilterCombobox
												id="modal-sqlserver-auth"
												options={sqlServerAuthModeOptions}
												value={sqlServerAuthMode}
												onChange={selectSQLServerAuthMode}
												searchable={false}
												disabled={action !== null}
												triggerClass="h-9 px-3 text-xs"
											/>
											<p class="text-muted-foreground mt-1 text-[11px] leading-relaxed">
												{selectedSQLServerAuth.description}
												{#if sqlServerAuthMode === 'integrated'}
													This mode is available in the Windows desktop build.
												{/if}
												{#if hasStoredPassword && !storedPasswordMatchesAuth}
													The previous authentication secret will be removed when this profile is
													saved.
												{/if}
											</p>
										</div>
									{/if}
									{#if sqlServerUsesUsername}
										<div class={sqlServerUsesPassword ? '' : 'col-span-2'}>
											<label for="modal-username">
												{provider === 'sqlserver' && sqlServerAuthMode === 'entra-password'
													? 'Microsoft Entra username'
													: provider === 'dynamodb'
														? 'AWS Access Key ID (optional)'
														: 'Username'}
											</label>
											<input
												id="modal-username"
												bind:value={username}
												placeholder={provider === 'sqlserver' &&
												sqlServerAuthMode === 'entra-password'
													? 'user@example.com'
													: provider === 'dynamodb'
														? 'Blank uses ~/.aws/credentials'
														: selectedProvider.defaultUser}
												disabled={action !== null}
											/>
										</div>
									{/if}
									{#if sqlServerUsesPassword}
										<div class={!sqlServerUsesUsername ? 'col-span-2' : ''}>
											<div class="mb-1.5 flex items-center justify-between gap-2">
												<label for="modal-password" class="!mb-0">
													{provider === 'sqlserver' &&
													sqlServerAuthMode === 'entra-service-principal'
														? 'Client secret'
														: provider === 'dynamodb'
															? 'AWS Secret Access Key (optional)'
															: 'Password'}
												</label>
												{#if hasStoredPassword && storedPasswordMatchesAuth}
													<button
														type="button"
														class="text-muted-foreground hover:text-destructive cursor-pointer text-[11px] font-semibold"
														onclick={clearStoredPassword}
														disabled={action !== null}
													>
														{clearPasswordConfirm
															? 'Remove stored password'
															: 'Stored securely · remove'}
													</button>
												{/if}
											</div>
											<div class="relative">
												<input
													id="modal-password"
													type={showPassword ? 'text' : 'password'}
													bind:value={password}
													placeholder={storedPasswordMatchesAuth
														? 'Stored by the operating system - leave blank to keep'
														: provider === 'sqlserver' &&
															  sqlServerAuthMode === 'entra-service-principal'
															? 'Enter client secret'
															: provider === 'dynamodb'
																? 'Blank uses default AWS chain'
																: 'Enter password'}
													class="!pr-10"
													disabled={action !== null}
												/>
												<button
													type="button"
													class="rt-toolbar-button absolute top-1/2 right-1.5 h-7 w-7 -translate-y-1/2"
													onclick={() => (showPassword = !showPassword)}
													aria-label={showPassword ? 'Hide password' : 'Show password'}
												>
													{#if showPassword}
														<EyeOff class="h-3.5 w-3.5" />
													{:else}
														<Eye class="h-3.5 w-3.5" />
													{/if}
												</button>
											</div>
										</div>
									{/if}
									{#if sqlServerUsesClientId}
										<div class={sqlServerUsesTenantId ? '' : 'col-span-2'}>
											<label for="modal-sqlserver-client-id">
												{sqlServerAuthMode === 'entra-managed-identity'
													? 'User-assigned client ID (optional)'
													: 'Application client ID'}
											</label>
											<input
												id="modal-sqlserver-client-id"
												bind:value={sqlServerEntraClientId}
												placeholder={sqlServerAuthMode === 'entra-managed-identity'
													? 'Empty uses system-assigned identity'
													: '00000000-0000-0000-0000-000000000000'}
												disabled={action !== null}
											/>
										</div>
									{/if}
									{#if sqlServerUsesTenantId}
										<div>
											<label for="modal-sqlserver-tenant-id">Tenant ID</label>
											<input
												id="modal-sqlserver-tenant-id"
												bind:value={sqlServerEntraTenantId}
												placeholder="00000000-0000-0000-0000-000000000000"
												disabled={action !== null}
											/>
										</div>
									{/if}
									<div class="col-span-2">
										<label for="modal-ssl">TLS mode</label>
										<FilterCombobox
											id="modal-ssl"
											options={sslOptions}
											value={sslMode}
											onChange={(value) => (sslMode = normalizeTLSModeForProvider(value, provider))}
											searchable={false}
											disabled={action !== null}
											triggerClass="h-9 px-3 text-xs"
											placeholder="Select TLS mode"
										/>
										{#if provider === 'sqlserver' && sslMode === 'strict'}
											<p class="text-muted-foreground mt-1.5 text-[11px] leading-relaxed">
												TDS 8.0 verifies both the server certificate and connection hostname. Use
												SQL Server 2025+ on Linux; SQL Server 2022 Linux accepts Verify full (TDS
												7.4), while 2022 Windows and Azure SQL can support Strict. Add a CA path
												below only when the issuer is not in the system trust store.
											</p>
										{/if}
									</div>

									{#if provider === 'oracle'}
										<div
											class="col-span-2 overflow-hidden rounded-md border bg-[var(--surface-sunken)]"
										>
											<div class="flex items-center gap-3 px-3.5 py-3">
												<ShieldCheck class="text-muted-foreground h-4 w-4 shrink-0" />
												<div class="min-w-0 flex-1">
													<p class="text-[12px] font-semibold">Oracle Wallet</p>
													<p class="text-muted-foreground mt-0.5 text-[11px] leading-relaxed">
														Optional TCPS trust material from
														<code>ewallet.p12</code> or <code>cwallet.sso</code>.
													</p>
												</div>
												<button
													type="button"
													class="rt-toolbar-button border-border h-8 shrink-0 gap-1.5 px-2.5 text-[11px] font-semibold"
													onclick={() => void chooseOracleWallet()}
													disabled={action !== null}
												>
													<FolderOpen class="h-3.5 w-3.5" />
													{oracleWalletPath ? 'Change' : 'Choose directory'}
												</button>
											</div>
											{#if oracleWalletPath}
												<div
													class="grid grid-cols-2 gap-3 border-t bg-[var(--surface-raised)] p-3.5"
												>
													<div class="col-span-2">
														<div class="mb-1.5 flex items-center justify-between gap-2">
															<label for="modal-oracle-wallet-path" class="!mb-0">
																Wallet directory
															</label>
															<button
																type="button"
																class="text-muted-foreground hover:text-destructive text-[11px] font-semibold"
																onclick={removeOracleWallet}
																disabled={action !== null}
															>
																Remove
															</button>
														</div>
														<input
															id="modal-oracle-wallet-path"
															value={oracleWalletPath}
															readonly
															disabled={action !== null}
														/>
														<p class="text-muted-foreground mt-1 text-[11px]">
															{oracleWalletHasAutoLogin
																? 'Auto-login wallet detected; a password is not required.'
																: 'Password-protected wallet detected.'}
														</p>
													</div>
													<div class="col-span-2">
														<div class="mb-1.5 flex items-center justify-between gap-2">
															<label for="modal-oracle-wallet-password" class="!mb-0">
																Wallet password
															</label>
															{#if hasStoredOracleWalletPassword}
																<button
																	type="button"
																	class="text-muted-foreground hover:text-destructive text-[11px] font-semibold"
																	onclick={clearStoredOracleWalletPassword}
																	disabled={action !== null}
																>
																	{clearOracleWalletPasswordConfirm
																		? 'Remove Wallet password'
																		: 'Stored securely · remove'}
																</button>
															{:else if oracleWalletHasAutoLogin}
																<span class="text-muted-foreground text-[11px] font-medium">
																	Optional
																</span>
															{/if}
														</div>
														<div class="relative">
															<input
																id="modal-oracle-wallet-password"
																type={showOracleWalletPassword ? 'text' : 'password'}
																bind:value={oracleWalletPassword}
																placeholder={hasStoredOracleWalletPassword
																	? 'Stored by the operating system - leave blank to keep'
																	: oracleWalletPasswordRequired
																		? 'Enter Wallet password'
																		: 'Not required for auto-login'}
																class="!pr-10"
																disabled={action !== null}
															/>
															<button
																type="button"
																class="rt-toolbar-button absolute top-1/2 right-1.5 h-7 w-7 -translate-y-1/2"
																onclick={() =>
																	(showOracleWalletPassword = !showOracleWalletPassword)}
																aria-label={showOracleWalletPassword
																	? 'Hide Oracle Wallet password'
																	: 'Show Oracle Wallet password'}
															>
																{#if showOracleWalletPassword}
																	<EyeOff class="h-3.5 w-3.5" />
																{:else}
																	<Eye class="h-3.5 w-3.5" />
																{/if}
															</button>
														</div>
													</div>
													<p class="text-muted-foreground col-span-2 text-[11px] leading-relaxed">
														Wallet passwords are stored only in the operating system credential
														store. Selecting a Wallet disables separate certificate paths and SSH
														tunnelling.
													</p>
												</div>
											{/if}
										</div>
									{/if}

									{#if !oracleUsesWallet && tlsModeVerifiesServerCertificate(sslMode)}
										<div class="col-span-2">
											<label for="modal-root-cert">CA certificate path</label>
											<input
												id="modal-root-cert"
												bind:value={sslRootCert}
												placeholder="/path/to/root.crt"
												disabled={action !== null}
											/>
										</div>
										{#if selectedProvider.supportsClientCertificates}
											<div>
												<label for="modal-client-cert">Client certificate path</label>
												<input
													id="modal-client-cert"
													bind:value={sslCert}
													placeholder="/path/to/client.crt"
													disabled={action !== null}
												/>
											</div>
											<div>
												<label for="modal-client-key">Client key path</label>
												<input
													id="modal-client-key"
													bind:value={sslKey}
													placeholder="/path/to/client.key"
													disabled={action !== null}
												/>
											</div>
										{/if}
									{/if}

									{#if (provider === 'oracle' && (oracleUsesTNS || oracleUsesWallet)) || sqlServerIntegrated}
										<div
											class="col-span-2 flex items-start gap-3 rounded-md border bg-[var(--surface-sunken)] px-3.5 py-3"
										>
											<Network class="text-muted-foreground mt-0.5 h-4 w-4 shrink-0" />
											<div>
												<p class="text-[12px] font-semibold">SSH tunnel unavailable</p>
												<p class="text-muted-foreground mt-1 text-[11px] leading-relaxed">
													{sqlServerIntegrated
														? 'Windows Integrated authentication must preserve the reviewed SQL Server identity for SSPI and cannot be routed through an SSH endpoint.'
														: oracleUsesTNS
															? 'TNS descriptors control their own endpoints. Use Direct endpoint mode when Oracle must be reached through SSH.'
															: 'Wallet certificate verification must target the reviewed Oracle endpoint directly.'}
												</p>
											</div>
										</div>
									{:else}
										<div
											class="col-span-2 overflow-hidden rounded-md border bg-[var(--surface-sunken)]"
										>
											<div class="flex min-h-12 items-center">
												<button
													type="button"
													class="flex min-w-0 flex-1 items-center gap-3 px-3.5 py-3 text-left"
													onclick={() => (sshExpanded = !sshExpanded)}
													disabled={action !== null}
													aria-expanded={sshExpanded}
												>
													<Network class="text-muted-foreground h-4 w-4 shrink-0" />
													<span class="min-w-0 flex-1">
														<span class="block text-[12px] font-semibold">SSH tunnel</span>
														<span class="text-muted-foreground mt-0.5 block text-[11px]">
															{sshEnabled
																? `Via ${sshHost || 'SSH host'}:${sshPort || CONNECTION_DEFAULTS.sshPort}`
																: 'Optional secure forwarding through a bastion host'}
														</span>
													</span>
													<ChevronDown
														class="text-muted-foreground h-3.5 w-3.5 transition-transform {sshExpanded
															? 'rotate-180'
															: ''}"
													/>
												</button>
												<button
													type="button"
													class="mr-3 inline-flex h-7 min-w-12 items-center justify-center rounded-md border px-2.5 text-[11px] font-semibold transition-colors {sshEnabled
														? 'border-success-border bg-success-soft text-success-foreground'
														: 'text-muted-foreground bg-[var(--surface-raised)]'}"
													onclick={() => {
														sshEnabled = !sshEnabled;
														if (sshEnabled) sshExpanded = true;
													}}
													disabled={action !== null}
													aria-pressed={sshEnabled}
												>
													{sshEnabled ? 'On' : 'Off'}
												</button>
											</div>

											{#if sshExpanded}
												<div
													class="grid grid-cols-2 gap-3 border-t bg-[var(--surface-raised)] p-3.5"
												>
													{#if sshConfigHostOptions.length > 0}
														<div class="col-span-2">
															<label for="modal-ssh-config-host">Import from ~/.ssh/config</label>
															<FilterCombobox
																id="modal-ssh-config-host"
																options={sshConfigHostOptions}
																value={selectedSSHConfigAlias}
																onChange={applySSHConfigHost}
																disabled={action !== null}
																triggerClass="h-9 px-3 text-xs"
																placeholder="Select an SSH alias to fill host, user, and key"
															/>
														</div>
													{/if}
													<div>
														<label for="modal-ssh-host">SSH host</label>
														<input
															id="modal-ssh-host"
															bind:value={sshHost}
															placeholder="bastion.example.com"
															disabled={action !== null || !sshEnabled}
														/>
													</div>
													<div class="grid grid-cols-[96px_minmax(0,1fr)] gap-3">
														<div>
															<label for="modal-ssh-port">Port</label>
															<input
																id="modal-ssh-port"
																bind:value={sshPort}
																placeholder={CONNECTION_DEFAULTS.sshPort}
																disabled={action !== null || !sshEnabled}
															/>
														</div>
														<div>
															<label for="modal-ssh-user">Username</label>
															<input
																id="modal-ssh-user"
																bind:value={sshUser}
																placeholder="deploy"
																disabled={action !== null || !sshEnabled}
															/>
														</div>
													</div>

													<div class="col-span-2">
														<label for="modal-ssh-auth">Authentication</label>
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
															triggerClass="h-9 px-3 text-xs"
															placeholder="Select SSH authentication"
														/>
													</div>

													{#if sshAuthMode === 'private-key'}
														<div class="col-span-2">
															<label for="modal-ssh-key">Private key path</label>
															<div class="flex items-center gap-2">
																<input
																	id="modal-ssh-key"
																	bind:value={sshPrivateKeyPath}
																	placeholder="~/.ssh/id_ed25519"
																	disabled={action !== null || !sshEnabled}
																/>
																<button
																	type="button"
																	class="rt-toolbar-button border-border h-9 shrink-0 gap-1.5 px-3 text-[11px] font-semibold"
																	onclick={chooseSSHPrivateKeyFile}
																	disabled={action !== null || !sshEnabled}
																	aria-label="Browse for SSH private key"
																>
																	<FolderOpen class="h-3.5 w-3.5" aria-hidden="true" />
																	Browse
																</button>
															</div>
														</div>
														<div class="col-span-2">
															<div class="mb-1.5 flex items-center justify-between gap-2">
																<label for="modal-ssh-passphrase" class="!mb-0">
																	Key passphrase
																</label>
																{#if hasStoredSSHKeyPassphrase}
																	<span class="text-muted-foreground text-[10px] font-semibold">
																		Stored securely
																	</span>
																{/if}
															</div>
															<div class="relative">
																<input
																	id="modal-ssh-passphrase"
																	type={showSSHSecret ? 'text' : 'password'}
																	bind:value={sshKeyPassphrase}
																	placeholder={hasStoredSSHKeyPassphrase
																		? 'Stored by the operating system - leave blank to keep'
																		: 'Optional for encrypted keys'}
																	class="!pr-10"
																	disabled={action !== null || !sshEnabled}
																/>
																<button
																	type="button"
																	class="rt-toolbar-button absolute top-1/2 right-1.5 h-7 w-7 -translate-y-1/2"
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
														<div class="col-span-2">
															<div class="mb-1.5 flex items-center justify-between gap-2">
																<label for="modal-ssh-password" class="!mb-0">SSH password</label>
																{#if hasStoredSSHPassword}
																	<span class="text-muted-foreground text-[10px] font-semibold">
																		Stored securely
																	</span>
																{/if}
															</div>
															<div class="relative">
																<input
																	id="modal-ssh-password"
																	type={showSSHSecret ? 'text' : 'password'}
																	bind:value={sshPassword}
																	placeholder={hasStoredSSHPassword
																		? 'Stored by the operating system - leave blank to keep'
																		: 'Enter SSH password'}
																	class="!pr-10"
																	disabled={action !== null || !sshEnabled}
																/>
																<button
																	type="button"
																	class="rt-toolbar-button absolute top-1/2 right-1.5 h-7 w-7 -translate-y-1/2"
																	onclick={() => (showSSHSecret = !showSSHSecret)}
																	aria-label={showSSHSecret
																		? 'Hide SSH password'
																		: 'Show SSH password'}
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
														<div
															class="border-success-border bg-success-soft text-success-foreground col-span-2 rounded-md border px-3 py-2 text-[10px] leading-relaxed"
														>
															{APPLICATION.name} uses the agent exposed by
															<code>SSH_AUTH_SOCK</code>. No private key or SSH password is copied
															into the profile.
														</div>
													{/if}

													<div>
														<label for="modal-known-hosts">Known hosts file</label>
														<div class="flex items-center gap-1.5">
															<input
																id="modal-known-hosts"
																bind:value={sshKnownHostsPath}
																placeholder="~/.ssh/known_hosts (default)"
																disabled={action !== null || !sshEnabled}
															/>
															<button
																type="button"
																class="rt-toolbar-button border-border h-9 shrink-0 px-2.5"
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
														<label for="modal-host-fingerprint">Pinned host fingerprint</label>
														<input
															id="modal-host-fingerprint"
															bind:value={sshHostKeyFingerprint}
															placeholder="SHA256:… (optional)"
															disabled={action !== null || !sshEnabled}
														/>
													</div>

													<div
														class="col-span-2 flex items-start gap-2 rounded-md border px-3 py-2.5"
													>
														<ShieldCheck
															class="text-success-foreground mt-0.5 h-3.5 w-3.5 shrink-0"
															aria-hidden="true"
														/>
														<div class="min-w-0 flex-1">
															<p class="text-[10px] font-bold">Strict host verification</p>
															<p class="text-muted-foreground mt-1 text-[10px] leading-relaxed">
																The pinned SHA256 fingerprint takes priority. Otherwise the selected
																or default known_hosts file must already trust this server.
															</p>
														</div>
														{#if editingId && (hasStoredSSHPassword || hasStoredSSHKeyPassphrase)}
															<button
																type="button"
																class="text-muted-foreground hover:text-destructive shrink-0 text-[10px] font-semibold"
																onclick={clearStoredSSHCredentials}
																disabled={action !== null}
															>
																{clearSSHCredentialsConfirm
																	? 'Remove stored SSH secret'
																	: 'Remove secret'}
															</button>
														{/if}
													</div>
													<p class="text-muted-foreground col-span-2 text-[10px] leading-relaxed">
														The database host above is resolved from the SSH server. Use
														<code>{CONNECTION_DEFAULTS.host}</code> when the database only listens on
														that server.
													</p>
												</div>
											{/if}
										</div>
									{/if}
								{/if}
							</div>
						{/if}
					</div>

					<footer class="flex h-14 shrink-0 items-center justify-between border-t px-5">
						<div class="flex items-center gap-2">
							{#if editingId}
								<button
									type="button"
									class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-md px-3 text-[12px] font-semibold {deleteConfirm
										? 'bg-danger text-on-solid'
										: 'text-muted-foreground hover:bg-danger-soft hover:text-danger-foreground'}"
									onclick={deleteProfile}
									disabled={action !== null}
								>
									{#if action === 'delete'}
										<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
									{:else}
										<Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
									{/if}
									{deleteConfirm ? 'Confirm delete' : 'Delete'}
								</button>
							{/if}
							{#if activeEditingSession}
								<button
									type="button"
									class="border-danger-border text-danger-foreground hover:bg-danger-soft inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-md border px-3 text-[12px] font-semibold transition-colors disabled:opacity-50"
									onclick={() => void disconnectEditingProfile()}
									disabled={action !== null}
								>
									<Unplug class="h-3.5 w-3.5" aria-hidden="true" />
									Disconnect
								</button>
							{/if}
						</div>
						<div class="flex items-center gap-2">
							{#if selectedProvider}
								<button
									type="button"
									class="rt-toolbar-button border-border h-9 gap-1.5 px-3.5 text-[12px] font-semibold"
									onclick={saveProfile}
									disabled={action !== null}
								>
									{#if action === 'save'}
										<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
									{:else}
										<Save class="h-3.5 w-3.5" aria-hidden="true" />
									{/if}
									Save profile
								</button>
								{#if action === 'connect'}
									<button
										type="button"
										class="border-danger-border bg-danger-soft text-danger-foreground hover:bg-danger-soft inline-flex h-9 items-center gap-1.5 rounded-md border px-3.5 text-[12px] font-semibold transition-colors disabled:opacity-50"
										onclick={cancelConnection}
										disabled={cancellingConnection}
									>
										{#if cancellingConnection}
											<Loader2 class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
											Cancelling
										{:else}
											<X class="h-3.5 w-3.5" aria-hidden="true" />
											Cancel · {connectionElapsedSeconds}s
										{/if}
									</button>
								{:else}
									<button
										type="submit"
										class="rt-primary-button inline-flex h-9 items-center gap-1.5 rounded-md px-4 text-[12px] font-semibold disabled:opacity-50"
										disabled={action !== null}
									>
										<Play class="h-3.5 w-3.5" fill="currentColor" aria-hidden="true" />
										{activeEditingSession ? 'Save & Reconnect' : 'Save & Connect'}
									</button>
								{/if}
							{:else}
								<span class="text-muted-foreground text-[11px] font-medium">
									Select a provider to continue
								</span>
							{/if}
						</div>
					</footer>
				</form>
			</div>
		</div>
	</div>
{/if}
