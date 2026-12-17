export type EngineKind = 'sql' | 'redis' | 'mongodb' | 'dynamodb';

export interface EngineUIProfile {
	kind: EngineKind;
	isNoSQL: boolean;
	namespaceLabel: string;
	namespacePlural: string;
	namespaceSwitchTitle: string;
	collectionLabel: string;
	collectionPlural: string;
	filterPlaceholder: string;
	emptyNamespaceTitle: string;
	emptyNamespaceHint: string;
	showSchemaDiagram: boolean;
	showImportAction: boolean;
	showNewTableAction: boolean;
	newCollectionLabel: string;
	consoleLabel: string;
	consoleActionLabel: string;
	consolePlaceholder: string;
	historyLabel: string;
	emptyHistoryLabel: string;
	openActionLabel: string;
	copyActionLabel: string;
	truncateActionLabel: string;
	dropActionLabel: string;
	dataTabLabel: string;
	structureTabLabel: string;
	ddlTabLabel: string;
	ddlTitle: string;
	ddlBadge: string;
	ddlCopyLabel: string;
	rowUnit: string;
	columnUnit: string;
}

const SQL_PROFILE: EngineUIProfile = {
	kind: 'sql',
	isNoSQL: false,
	namespaceLabel: 'Schema',
	namespacePlural: 'Schemas',
	namespaceSwitchTitle: 'Switch schema',
	collectionLabel: 'Table',
	collectionPlural: 'Tables',
	filterPlaceholder: 'Filter objects…',
	emptyNamespaceTitle: 'No database objects',
	emptyNamespaceHint: 'This namespace is empty.',
	showSchemaDiagram: true,
	showImportAction: true,
	showNewTableAction: true,
	newCollectionLabel: 'New table',
	consoleLabel: 'SQL editor',
	consoleActionLabel: 'New query',
	consolePlaceholder: 'SELECT * FROM users LIMIT 50;',
	historyLabel: 'Query history',
	emptyHistoryLabel: 'No recent queries',
	openActionLabel: 'Open data',
	copyActionLabel: 'Copy name',
	truncateActionLabel: 'Truncate table',
	dropActionLabel: 'Drop table',
	dataTabLabel: 'Data',
	structureTabLabel: 'Structure',
	ddlTabLabel: 'DDL',
	ddlTitle: 'Table definition',
	ddlBadge: 'SQL',
	ddlCopyLabel: 'Copy SQL',
	rowUnit: 'rows',
	columnUnit: 'columns'
};

const REDIS_PROFILE: EngineUIProfile = {
	kind: 'redis',
	isNoSQL: true,
	namespaceLabel: 'Database',
	namespacePlural: 'Databases',
	namespaceSwitchTitle: 'Switch Redis database',
	collectionLabel: 'Keyspace',
	collectionPlural: 'Keyspaces',
	filterPlaceholder: 'Filter keyspaces…',
	emptyNamespaceTitle: 'No keys found',
	emptyNamespaceHint: 'This Redis database has no keys yet.',
	showSchemaDiagram: false,
	showImportAction: false,
	showNewTableAction: false,
	newCollectionLabel: 'New key',
	consoleLabel: 'Redis console',
	consoleActionLabel: 'Redis console',
	consolePlaceholder: 'PING\nINFO server\nSCAN 0 MATCH * COUNT 25',
	historyLabel: 'Command history',
	emptyHistoryLabel: 'No recent commands',
	openActionLabel: 'Browse keys',
	copyActionLabel: 'Copy pattern',
	truncateActionLabel: 'Delete matching keys',
	dropActionLabel: 'Flush matching keys',
	dataTabLabel: 'Keys',
	structureTabLabel: 'Fields',
	ddlTabLabel: 'Commands',
	ddlTitle: 'Key export commands',
	ddlBadge: 'REDIS',
	ddlCopyLabel: 'Copy commands',
	rowUnit: 'keys',
	columnUnit: 'fields'
};

const MONGODB_PROFILE: EngineUIProfile = {
	kind: 'mongodb',
	isNoSQL: true,
	namespaceLabel: 'Database',
	namespacePlural: 'Databases',
	namespaceSwitchTitle: 'Switch MongoDB database',
	collectionLabel: 'Collection',
	collectionPlural: 'Collections',
	filterPlaceholder: 'Filter collections…',
	emptyNamespaceTitle: 'No collections',
	emptyNamespaceHint: 'Create a collection or run an insert command.',
	showSchemaDiagram: false,
	showImportAction: true,
	showNewTableAction: true,
	newCollectionLabel: 'New collection',
	consoleLabel: 'MongoDB console',
	consoleActionLabel: 'MongoDB console',
	consolePlaceholder: 'db.users.find({}).limit(25)\n// or JSON command:\n{"dbStats": 1}',
	historyLabel: 'Command history',
	emptyHistoryLabel: 'No recent commands',
	openActionLabel: 'Browse documents',
	copyActionLabel: 'Copy collection',
	truncateActionLabel: 'Clear documents',
	dropActionLabel: 'Drop collection',
	dataTabLabel: 'Documents',
	structureTabLabel: 'Schema',
	ddlTabLabel: 'Spec',
	ddlTitle: 'Collection specification',
	ddlBadge: 'MQL',
	ddlCopyLabel: 'Copy spec',
	rowUnit: 'docs',
	columnUnit: 'fields'
};

const DYNAMODB_PROFILE: EngineUIProfile = {
	kind: 'dynamodb',
	isNoSQL: true,
	namespaceLabel: 'Region',
	namespacePlural: 'AWS Regions',
	namespaceSwitchTitle: 'Switch AWS region',
	collectionLabel: 'Table',
	collectionPlural: 'Tables',
	filterPlaceholder: 'Filter tables…',
	emptyNamespaceTitle: 'No tables in region',
	emptyNamespaceHint: 'Switch AWS region or create a DynamoDB table.',
	showSchemaDiagram: false,
	showImportAction: true,
	showNewTableAction: true,
	newCollectionLabel: 'New table',
	consoleLabel: 'PartiQL console',
	consoleActionLabel: 'PartiQL console',
	consolePlaceholder: 'SELECT * FROM "users"',
	historyLabel: 'PartiQL history',
	emptyHistoryLabel: 'No recent statements',
	openActionLabel: 'Browse items',
	copyActionLabel: 'Copy table name',
	truncateActionLabel: 'Clear items',
	dropActionLabel: 'Delete table',
	dataTabLabel: 'Items',
	structureTabLabel: 'Keys & Indexes',
	ddlTabLabel: 'Definition',
	ddlTitle: 'DynamoDB table definition',
	ddlBadge: 'JSON',
	ddlCopyLabel: 'Copy JSON',
	rowUnit: 'items',
	columnUnit: 'attributes'
};

export function resolveEngineKind(engine?: string | null): EngineKind {
	const raw = String(engine || '')
		.trim()
		.toLowerCase();
	if (raw.includes('redis') || raw.includes('valkey')) return 'redis';
	if (raw.includes('mongo')) return 'mongodb';
	if (raw.includes('dynamo')) return 'dynamodb';
	return 'sql';
}

export function getEngineUIProfile(engine?: string | null): EngineUIProfile {
	switch (resolveEngineKind(engine)) {
		case 'redis':
			return REDIS_PROFILE;
		case 'mongodb':
			return MONGODB_PROFILE;
		case 'dynamodb':
			return DYNAMODB_PROFILE;
		default:
			return SQL_PROFILE;
	}
}
