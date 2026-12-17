import {
	DATABASE_PROVIDERS,
	normalizeTLSModeForProvider,
	type ProviderId,
	type TLSMode
} from '../config/application.ts';

export interface ParsedConnectionURL {
	provider: ProviderId;
	host: string;
	port: string;
	username: string;
	password: string;
	database: string;
	sslMode: TLSMode;
	suggestedName: string;
}

const SCHEME_TO_PROVIDER: Record<string, ProviderId> = {
	postgres: 'postgres',
	postgresql: 'postgres',
	mysql: 'mysql',
	mysql2: 'mysql',
	mariadb: 'mysql',
	sqlserver: 'sqlserver',
	mssql: 'sqlserver',
	oracle: 'oracle',
	sqlite: 'sqlite',
	sqlite3: 'sqlite',
	file: 'sqlite',
	redis: 'redis',
	rediss: 'redis',
	mongodb: 'mongodb',
	'mongodb+srv': 'mongodb',
	dynamodb: 'dynamodb'
};

function defaultPortFor(provider: ProviderId): string {
	return DATABASE_PROVIDERS.find((item) => item.id === provider)?.defaultPort ?? '';
}

function stripEnvPrefixAndQuotes(input: string): string {
	let value = input.trim();
	// Allow pasting a full .env line like DATABASE_URL="postgres://..."
	const envMatch = value.match(/^[A-Za-z_][A-Za-z0-9_]*\s*=\s*(.+)$/);
	if (envMatch && envMatch[1].includes('://')) {
		value = envMatch[1].trim();
	}
	if (
		(value.startsWith('"') && value.endsWith('"')) ||
		(value.startsWith("'") && value.endsWith("'"))
	) {
		value = value.slice(1, -1).trim();
	}
	return value;
}

function decodeComponentSafe(value: string): string {
	try {
		return decodeURIComponent(value);
	} catch {
		return value;
	}
}

function inferTLSMode(provider: ProviderId, params: URLSearchParams): TLSMode {
	const raw = (
		params.get('sslmode') ||
		params.get('ssl-mode') ||
		params.get('tls') ||
		params.get('ssl') ||
		''
	)
		.trim()
		.toLowerCase();

	if (provider === 'sqlserver') {
		const encrypt = (params.get('encrypt') || '').trim().toLowerCase();
		const trustCert = (params.get('trustservercertificate') || '').trim().toLowerCase();
		if (encrypt === 'strict') return normalizeTLSModeForProvider('strict', provider);
		if (encrypt === 'disable' || encrypt === 'false' || encrypt === '0') {
			return normalizeTLSModeForProvider('disable', provider);
		}
		if (encrypt === 'true' || encrypt === '1' || encrypt === 'mandatory') {
			return normalizeTLSModeForProvider(
				trustCert === 'true' || trustCert === '1' ? 'require' : 'verify-full',
				provider
			);
		}
	}

	switch (raw) {
		case 'disable':
		case 'false':
		case '0':
		case 'off':
			return normalizeTLSModeForProvider('disable', provider);
		case 'prefer':
		case 'preferred':
			return normalizeTLSModeForProvider('prefer', provider);
		case 'require':
		case 'required':
		case 'true':
		case '1':
		case 'skip-verify':
		case 'enable':
			return normalizeTLSModeForProvider('require', provider);
		case 'verify-ca':
		case 'verify_ca':
			return normalizeTLSModeForProvider('verify-ca', provider);
		case 'verify-full':
		case 'verify_full':
		case 'verify-identity':
			return normalizeTLSModeForProvider('verify-full', provider);
		case 'strict':
			return normalizeTLSModeForProvider('strict', provider);
		default:
			return normalizeTLSModeForProvider('prefer', provider);
	}
}

export function parseConnectionURL(rawInput: string): ParsedConnectionURL {
	const cleaned = stripEnvPrefixAndQuotes(rawInput);
	if (!cleaned) {
		throw new Error('Paste a connection URL such as postgres://user:pass@host:5432/db.');
	}

	const schemeMatch = cleaned.match(/^([A-Za-z][A-Za-z0-9+.-]*):(.*)$/);
	if (!schemeMatch) {
		throw new Error(
			'Connection URL must start with a scheme like postgres://, mysql://, sqlserver://, oracle://, redis://, mongodb://, dynamodb://, or sqlite://.'
		);
	}

	const scheme = schemeMatch[1].toLowerCase();
	const provider = SCHEME_TO_PROVIDER[scheme];
	if (!provider) {
		throw new Error(
			`Unsupported scheme "${scheme}". Supported: postgres, mysql, mariadb, sqlserver, oracle, redis, mongodb, dynamodb, sqlite.`
		);
	}

	if (provider === 'sqlite') {
		let remainder = schemeMatch[2];
		const queryIndex = remainder.indexOf('?');
		if (queryIndex >= 0) {
			remainder = remainder.slice(0, queryIndex);
		}
		// sqlite:///abs/path.db -> /abs/path.db, sqlite://./rel.db -> ./rel.db, file:app.db -> app.db
		let dbPath = remainder;
		if (dbPath.startsWith('///')) {
			dbPath = dbPath.slice(2);
		} else if (dbPath.startsWith('//')) {
			dbPath = dbPath.slice(2);
		}
		dbPath = decodeComponentSafe(dbPath).trim();
		if (!dbPath) {
			throw new Error('SQLite URL is missing a database file path.');
		}
		const baseName = dbPath.split(/[\\/]/).filter(Boolean).pop() || dbPath;
		return {
			provider: 'sqlite',
			host: '',
			port: '',
			username: '',
			password: '',
			database: dbPath,
			sslMode: 'disable',
			suggestedName: baseName
		};
	}

	// Replace custom scheme with http:// so the standard WHATWG URL parser
	// handles IPv6, percent-encoding, ports, paths, and query params uniformly.
	const rest = schemeMatch[2];
	if (!rest.startsWith('//')) {
		throw new Error(`Invalid ${scheme} URL: expected "${scheme}://host/database".`);
	}
	if (rest.startsWith('///')) {
		throw new Error('Connection URL is missing a hostname.');
	}

	let parsed: URL;
	try {
		parsed = new URL(`http:${rest}`);
	} catch {
		throw new Error('Could not parse connection URL. Check host, port, and special characters.');
	}

	const host = parsed.hostname.replace(/^\[|\]$/g, '');
	if (!host) {
		throw new Error('Connection URL is missing a hostname.');
	}

	const port = scheme === 'mongodb+srv' ? '' : parsed.port || defaultPortFor(provider);
	const username = decodeComponentSafe(parsed.username);
	const password = decodeComponentSafe(parsed.password);
	const pathDatabase = decodeComponentSafe(parsed.pathname.replace(/^\/+/, ''));
	const queryDatabase =
		parsed.searchParams.get('database') ||
		parsed.searchParams.get('db') ||
		parsed.searchParams.get('region') ||
		parsed.searchParams.get('service_name') ||
		'';
	const database =
		pathDatabase ||
		queryDatabase.trim() ||
		(provider === 'redis'
			? '0'
			: provider === 'mongodb'
				? 'admin'
				: provider === 'dynamodb'
					? 'us-east-1'
					: '');
	const sslMode =
		scheme === 'rediss' || scheme === 'mongodb+srv'
			? normalizeTLSModeForProvider('require', provider)
			: inferTLSMode(provider, parsed.searchParams);

	const effectiveHost = scheme === 'mongodb+srv' ? cleaned : host;
	const suggestedName =
		provider === 'redis'
			? `${host} (db ${database})`
			: provider === 'dynamodb'
				? `DynamoDB (${database})`
				: database
					? `${database} (${host})`
					: host;

	return {
		provider,
		host: effectiveHost,
		port,
		username,
		password,
		database,
		sslMode,
		suggestedName
	};
}
