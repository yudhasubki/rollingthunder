import type * as Monaco from 'monaco-editor';
import { resolveEngineKind, type EngineKind } from '../database/engineProfile.ts';

export interface EngineEditorSpec {
	kind: EngineKind;
	languageId: 'sql' | 'redis' | 'javascript' | 'partiql';
	fileExtension: string;
	starterContent: string;
	enableSqlLint: boolean;
}

export interface CommandSuggestion {
	label: string;
	insertText: string;
	detail: string;
	kind: 'keyword' | 'function' | 'snippet';
}

const REDIS_COMMANDS: ReadonlyArray<CommandSuggestion> = [
	{ label: 'PING', insertText: 'PING', detail: 'Test server responsiveness', kind: 'keyword' },
	{
		label: 'INFO',
		insertText: 'INFO server',
		detail: 'Server metrics (server, memory, clients, keyspace)',
		kind: 'keyword'
	},
	{
		label: 'DBSIZE',
		insertText: 'DBSIZE',
		detail: 'Return key count in selected database',
		kind: 'keyword'
	},
	{
		label: 'SCAN',
		insertText: 'SCAN 0 MATCH * COUNT 50',
		detail: 'Incrementally iterate keys safely',
		kind: 'snippet'
	},
	{ label: 'GET', insertText: 'GET ', detail: 'GET key: fetch string value', kind: 'keyword' },
	{
		label: 'SET',
		insertText: 'SET key value EX 3600',
		detail: 'SET key value [EX seconds] [NX|XX]',
		kind: 'snippet'
	},
	{ label: 'MGET', insertText: 'MGET ', detail: 'Fetch values of multiple keys', kind: 'keyword' },
	{ label: 'DEL', insertText: 'DEL ', detail: 'Delete one or more keys', kind: 'keyword' },
	{ label: 'UNLINK', insertText: 'UNLINK ', detail: 'Delete keys asynchronously', kind: 'keyword' },
	{ label: 'EXISTS', insertText: 'EXISTS ', detail: 'Check if key exists', kind: 'keyword' },
	{ label: 'TYPE', insertText: 'TYPE ', detail: 'Return data type stored at key', kind: 'keyword' },
	{
		label: 'TTL',
		insertText: 'TTL ',
		detail: 'Remaining time to live in seconds',
		kind: 'keyword'
	},
	{
		label: 'PTTL',
		insertText: 'PTTL ',
		detail: 'Remaining time to live in milliseconds',
		kind: 'keyword'
	},
	{
		label: 'EXPIRE',
		insertText: 'EXPIRE key 3600',
		detail: 'Set key timeout in seconds',
		kind: 'snippet'
	},
	{
		label: 'PERSIST',
		insertText: 'PERSIST ',
		detail: 'Remove expiration from key',
		kind: 'keyword'
	},
	{ label: 'INCR', insertText: 'INCR ', detail: 'Increment integer value by 1', kind: 'keyword' },
	{ label: 'DECR', insertText: 'DECR ', detail: 'Decrement integer value by 1', kind: 'keyword' },
	{
		label: 'HGETALL',
		insertText: 'HGETALL ',
		detail: 'Fetch all fields and values in a hash',
		kind: 'keyword'
	},
	{
		label: 'HGET',
		insertText: 'HGET key field',
		detail: 'Fetch one field from a hash',
		kind: 'snippet'
	},
	{
		label: 'HSET',
		insertText: 'HSET key field value',
		detail: 'Set field value in a hash',
		kind: 'snippet'
	},
	{
		label: 'HDEL',
		insertText: 'HDEL key field',
		detail: 'Delete fields from a hash',
		kind: 'snippet'
	},
	{ label: 'HLEN', insertText: 'HLEN ', detail: 'Count fields in a hash', kind: 'keyword' },
	{
		label: 'LRANGE',
		insertText: 'LRANGE key 0 49',
		detail: 'Read a slice of elements from a list',
		kind: 'snippet'
	},
	{ label: 'LLEN', insertText: 'LLEN ', detail: 'Return length of a list', kind: 'keyword' },
	{
		label: 'LPUSH',
		insertText: 'LPUSH key value',
		detail: 'Prepend values to a list',
		kind: 'snippet'
	},
	{
		label: 'RPUSH',
		insertText: 'RPUSH key value',
		detail: 'Append values to a list',
		kind: 'snippet'
	},
	{
		label: 'LPOP',
		insertText: 'LPOP ',
		detail: 'Remove and return first list element',
		kind: 'keyword'
	},
	{
		label: 'RPOP',
		insertText: 'RPOP ',
		detail: 'Remove and return last list element',
		kind: 'keyword'
	},
	{
		label: 'SMEMBERS',
		insertText: 'SMEMBERS ',
		detail: 'Return all members of a set',
		kind: 'keyword'
	},
	{ label: 'SCARD', insertText: 'SCARD ', detail: 'Return member count of a set', kind: 'keyword' },
	{ label: 'SADD', insertText: 'SADD key member', detail: 'Add members to a set', kind: 'snippet' },
	{
		label: 'SREM',
		insertText: 'SREM key member',
		detail: 'Remove members from a set',
		kind: 'snippet'
	},
	{
		label: 'ZRANGE',
		insertText: 'ZRANGE key 0 49 WITHSCORES',
		detail: 'Read sorted set members by rank',
		kind: 'snippet'
	},
	{
		label: 'ZREVRANGE',
		insertText: 'ZREVRANGE key 0 49 WITHSCORES',
		detail: 'Read sorted set members highest score first',
		kind: 'snippet'
	},
	{
		label: 'ZCARD',
		insertText: 'ZCARD ',
		detail: 'Count members in a sorted set',
		kind: 'keyword'
	},
	{
		label: 'ZSCORE',
		insertText: 'ZSCORE key member',
		detail: 'Get score of sorted set member',
		kind: 'snippet'
	},
	{
		label: 'ZADD',
		insertText: 'ZADD key 1 member',
		detail: 'Add scored member to sorted set',
		kind: 'snippet'
	},
	{ label: 'XLEN', insertText: 'XLEN ', detail: 'Count entries in a stream', kind: 'keyword' },
	{
		label: 'XRANGE',
		insertText: 'XRANGE stream - + COUNT 25',
		detail: 'Read stream entries oldest first',
		kind: 'snippet'
	},
	{
		label: 'XREVRANGE',
		insertText: 'XREVRANGE stream + - COUNT 25',
		detail: 'Read stream entries newest first',
		kind: 'snippet'
	},
	{
		label: 'XINFO GROUPS',
		insertText: 'XINFO GROUPS ',
		detail: 'Inspect consumer groups on a stream',
		kind: 'keyword'
	},
	{
		label: 'XADD',
		insertText: 'XADD stream * field value',
		detail: 'Append entry to a stream',
		kind: 'snippet'
	},
	{
		label: 'SLOWLOG GET',
		insertText: 'SLOWLOG GET 20',
		detail: 'Inspect recent slow commands',
		kind: 'snippet'
	},
	{
		label: 'MEMORY USAGE',
		insertText: 'MEMORY USAGE ',
		detail: 'Inspect bytes used by a key',
		kind: 'keyword'
	},
	{
		label: 'MEMORY STATS',
		insertText: 'MEMORY STATS',
		detail: 'Inspect server memory breakdown',
		kind: 'keyword'
	},
	{
		label: 'CLIENT LIST',
		insertText: 'CLIENT LIST',
		detail: 'List active client connections',
		kind: 'keyword'
	},
	{
		label: 'CONFIG GET',
		insertText: 'CONFIG GET maxmemory*',
		detail: 'Read server configuration parameters',
		kind: 'snippet'
	}
];

const MONGODB_SUGGESTIONS: ReadonlyArray<CommandSuggestion> = [
	{
		label: 'find',
		insertText: 'find({}).limit(25)',
		detail: 'Query documents in collection',
		kind: 'snippet'
	},
	{
		label: 'findOne',
		insertText: 'findOne({})',
		detail: 'Fetch first matching document',
		kind: 'snippet'
	},
	{
		label: 'aggregate',
		insertText: 'aggregate([\n  { "$match": {} },\n  { "$limit": 25 }\n])',
		detail: 'Run aggregation pipeline',
		kind: 'snippet'
	},
	{
		label: 'countDocuments',
		insertText: 'countDocuments({})',
		detail: 'Count matching documents',
		kind: 'snippet'
	},
	{
		label: 'insertOne',
		insertText: 'insertOne({ })',
		detail: 'Insert a single document',
		kind: 'snippet'
	},
	{
		label: 'updateOne',
		insertText: 'updateOne({ "_id": "" }, { "$set": {} })',
		detail: 'Update first matching document',
		kind: 'snippet'
	},
	{
		label: 'deleteOne',
		insertText: 'deleteOne({ "_id": "" })',
		detail: 'Delete first matching document',
		kind: 'snippet'
	},
	{
		label: '$match',
		insertText: '"$match": { }',
		detail: 'Filter documents in pipeline',
		kind: 'keyword'
	},
	{
		label: '$group',
		insertText: '"$group": { "_id": "$field", "count": { "$sum": 1 } }',
		detail: 'Group and aggregate documents',
		kind: 'snippet'
	},
	{
		label: '$project',
		insertText: '"$project": { "_id": 1 }',
		detail: 'Shape output fields',
		kind: 'keyword'
	},
	{
		label: '$sort',
		insertText: '"$sort": { "_id": -1 }',
		detail: 'Sort documents (1 asc, -1 desc)',
		kind: 'keyword'
	},
	{ label: '$limit', insertText: '"$limit": 25', detail: 'Limit result count', kind: 'keyword' },
	{
		label: '$lookup',
		insertText: '"$lookup": { "from": "", "localField": "", "foreignField": "", "as": "" }',
		detail: 'Left outer join collection',
		kind: 'snippet'
	},
	{
		label: '$unwind',
		insertText: '"$unwind": "$arrayField"',
		detail: 'Deconstruct array field',
		kind: 'keyword'
	},
	{
		label: '$regex',
		insertText: '"$regex": "", "$options": "i"',
		detail: 'Case-insensitive regex filter',
		kind: 'keyword'
	},
	{ label: '$in', insertText: '"$in": []', detail: 'Match any value in array', kind: 'keyword' },
	{ label: '$gte', insertText: '"$gte": ', detail: 'Greater than or equal', kind: 'keyword' },
	{ label: '$lte', insertText: '"$lte": ', detail: 'Less than or equal', kind: 'keyword' },
	{
		label: 'dbStats',
		insertText: '{ "dbStats": 1 }',
		detail: 'Inspect current database stats',
		kind: 'snippet'
	},
	{
		label: 'listCollections',
		insertText: '{ "listCollections": 1 }',
		detail: 'List collections in database',
		kind: 'snippet'
	},
	{
		label: 'serverStatus',
		insertText: '{ "serverStatus": 1 }',
		detail: 'Inspect MongoDB server status',
		kind: 'snippet'
	},
	{ label: 'ping', insertText: '{ "ping": 1 }', detail: 'Ping MongoDB server', kind: 'snippet' }
];

const PARTIQL_SUGGESTIONS: ReadonlyArray<CommandSuggestion> = [
	{
		label: 'SELECT',
		insertText: 'SELECT * FROM "" WHERE ',
		detail: 'Query items with PartiQL',
		kind: 'snippet'
	},
	{
		label: 'INSERT INTO',
		insertText: "INSERT INTO \"\" VALUE {'id': ''}",
		detail: 'Insert an item into a DynamoDB table',
		kind: 'snippet'
	},
	{
		label: 'UPDATE',
		insertText: "UPDATE \"\" SET attr = 'val' WHERE pk = 'id'",
		detail: 'Update attributes on an item',
		kind: 'snippet'
	},
	{
		label: 'DELETE FROM',
		insertText: 'DELETE FROM "" WHERE pk = \'id\'',
		detail: 'Delete an item by primary key',
		kind: 'snippet'
	},
	{
		label: 'BEGINS_WITH',
		insertText: "BEGINS_WITH(sk, '')",
		detail: 'Match sort key or string prefix',
		kind: 'function'
	},
	{
		label: 'CONTAINS',
		insertText: "CONTAINS(attr, '')",
		detail: 'Check substring or set membership',
		kind: 'function'
	},
	{
		label: 'ATTRIBUTE_EXISTS',
		insertText: 'ATTRIBUTE_EXISTS(attr)',
		detail: 'Match items where attribute exists',
		kind: 'function'
	},
	{
		label: 'ATTRIBUTE_NOT_EXISTS',
		insertText: 'ATTRIBUTE_NOT_EXISTS(attr)',
		detail: 'Match items missing an attribute',
		kind: 'function'
	},
	{
		label: 'RETURNING ALL NEW *',
		insertText: 'RETURNING ALL NEW *',
		detail: 'Return updated item after write',
		kind: 'keyword'
	},
	{
		label: 'RETURNING ALL OLD *',
		insertText: 'RETURNING ALL OLD *',
		detail: 'Return previous item before write',
		kind: 'keyword'
	}
];

export function getEngineEditorSpec(driver?: string | null): EngineEditorSpec {
	const kind = resolveEngineKind(driver);
	switch (kind) {
		case 'redis':
			return {
				kind,
				languageId: 'redis',
				fileExtension: 'redis',
				starterContent: '# Redis console: press Ctrl+Space for commands, Ctrl+Enter to run\n\nPING',
				enableSqlLint: false
			};
		case 'mongodb':
			return {
				kind,
				languageId: 'javascript',
				fileExtension: 'js',
				starterContent:
					'// MongoDB console: press Ctrl+Space for collections & operators, Ctrl+Enter to run\n\n{"dbStats": 1}',
				enableSqlLint: false
			};
		case 'dynamodb':
			return {
				kind,
				languageId: 'partiql',
				fileExtension: 'partiql',
				starterContent:
					'-- DynamoDB PartiQL console: press Ctrl+Space for tables & functions, Ctrl+Enter to run\n\nSELECT * FROM ""',
				enableSqlLint: false
			};
		default:
			return {
				kind: 'sql',
				languageId: 'sql',
				fileExtension: 'sql',
				starterContent: '-- Press Ctrl+Space for schema-aware suggestions\n\nSELECT * FROM ',
				enableSqlLint: true
			};
	}
}

let customLanguagesRegistered = false;

export function ensureCustomMonacoLanguages(monaco: typeof Monaco): void {
	if (customLanguagesRegistered) return;
	customLanguagesRegistered = true;

	// 1. Redis command language
	if (!monaco.languages.getLanguages().some((lang) => lang.id === 'redis')) {
		monaco.languages.register({ id: 'redis' });
		monaco.languages.setLanguageConfiguration('redis', {
			comments: { lineComment: '#' },
			brackets: [
				['{', '}'],
				['[', ']'],
				['(', ')']
			],
			autoClosingPairs: [
				{ open: '"', close: '"' },
				{ open: "'", close: "'" },
				{ open: '{', close: '}' },
				{ open: '[', close: ']' }
			]
		});
		monaco.languages.setMonarchTokensProvider('redis', {
			ignoreCase: true,
			keywords: [
				'PING',
				'ECHO',
				'INFO',
				'DBSIZE',
				'SELECT',
				'TIME',
				'ROLE',
				'GET',
				'SET',
				'MGET',
				'MSET',
				'DEL',
				'UNLINK',
				'EXISTS',
				'TYPE',
				'TTL',
				'PTTL',
				'EXPIRE',
				'PEXPIRE',
				'EXPIREAT',
				'PERSIST',
				'KEYS',
				'SCAN',
				'INCR',
				'DECR',
				'INCRBY',
				'DECRBY',
				'APPEND',
				'STRLEN',
				'GETRANGE',
				'HGET',
				'HSET',
				'HMGET',
				'HGETALL',
				'HDEL',
				'HLEN',
				'HKEYS',
				'HVALS',
				'HEXISTS',
				'HSCAN',
				'LPUSH',
				'RPUSH',
				'LPOP',
				'RPOP',
				'LRANGE',
				'LLEN',
				'LINDEX',
				'LSET',
				'LTRIM',
				'SADD',
				'SREM',
				'SMEMBERS',
				'SCARD',
				'SISMEMBER',
				'SRANDMEMBER',
				'SSCAN',
				'ZADD',
				'ZREM',
				'ZRANGE',
				'ZREVRANGE',
				'ZCARD',
				'ZSCORE',
				'ZRANK',
				'ZREVRANK',
				'ZCOUNT',
				'ZSCAN',
				'XADD',
				'XLEN',
				'XRANGE',
				'XREVRANGE',
				'XREAD',
				'XINFO',
				'XGROUP',
				'XPENDING',
				'XACK',
				'XDEL',
				'CONFIG',
				'CLIENT',
				'SLOWLOG',
				'MEMORY',
				'ACL',
				'CLUSTER',
				'PUBLISH',
				'SUBSCRIBE',
				'FLUSHDB',
				'FLUSHALL'
			],
			flags: [
				'EX',
				'PX',
				'EXAT',
				'PXAT',
				'NX',
				'XX',
				'KEEPTTL',
				'GET',
				'MATCH',
				'COUNT',
				'WITHSCORES',
				'LIMIT',
				'BYSCORE',
				'BYLEX',
				'REV',
				'STREAMS',
				'GROUPS',
				'CONSUMERS',
				'STREAM',
				'LIST',
				'USAGE',
				'STATS'
			],
			tokenizer: {
				root: [
					[/^\s*(#|--)[^\n]*$/, 'comment'],
					[/"([^"\\]|\\.)*"/, 'string'],
					[/'([^'\\]|\\.)*'/, 'string'],
					[/\b-?\d+(\.\d+)?\b/, 'number'],
					[
						/[A-Za-z_][A-Za-z0-9_:-]*/,
						{
							cases: {
								'@keywords': 'keyword',
								'@flags': 'type.identifier',
								'@default': 'identifier'
							}
						}
					]
				]
			}
		});
	}

	// 2. DynamoDB PartiQL language
	if (!monaco.languages.getLanguages().some((lang) => lang.id === 'partiql')) {
		monaco.languages.register({ id: 'partiql' });
		monaco.languages.setLanguageConfiguration('partiql', {
			comments: { lineComment: '--', blockComment: ['/*', '*/'] },
			brackets: [
				['{', '}'],
				['[', ']'],
				['(', ')']
			],
			autoClosingPairs: [
				{ open: '"', close: '"' },
				{ open: "'", close: "'" },
				{ open: '{', close: '}' },
				{ open: '[', close: ']' },
				{ open: '(', close: ')' }
			]
		});
		monaco.languages.setMonarchTokensProvider('partiql', {
			ignoreCase: true,
			keywords: [
				'SELECT',
				'FROM',
				'WHERE',
				'AND',
				'OR',
				'NOT',
				'IN',
				'IS',
				'BETWEEN',
				'ORDER',
				'BY',
				'ASC',
				'DESC',
				'INSERT',
				'INTO',
				'VALUE',
				'UPDATE',
				'SET',
				'REMOVE',
				'DELETE',
				'RETURNING',
				'ALL',
				'MODIFIED',
				'OLD',
				'NEW',
				'MISSING',
				'NULL',
				'TRUE',
				'FALSE'
			],
			functions: [
				'BEGINS_WITH',
				'CONTAINS',
				'ATTRIBUTE_EXISTS',
				'ATTRIBUTE_NOT_EXISTS',
				'ATTRIBUTE_TYPE',
				'SIZE',
				'SET_ADD',
				'SET_DELETE',
				'LIST_APPEND'
			],
			tokenizer: {
				root: [
					[/--[^\n]*/, 'comment'],
					[/\/\*/, 'comment', '@comment'],
					[/"([^"\\]|\\.)*"/, 'variable'],
					[/'([^'\\]|\\.)*'/, 'string'],
					[/\b-?\d+(\.\d+)?\b/, 'number'],
					[
						/[A-Za-z_][A-Za-z0-9_]*/,
						{
							cases: {
								'@keywords': 'keyword',
								'@functions': 'predefined',
								'@default': 'identifier'
							}
						}
					]
				],
				comment: [
					[/[^/*]+/, 'comment'],
					[/\*\//, 'comment', '@pop'],
					[/[/*]/, 'comment']
				]
			}
		});
	}
}

export function registerEngineCompletionProvider(
	monaco: typeof Monaco,
	spec: EngineEditorSpec,
	modelUri: Monaco.Uri,
	getCollectionNames: () => string[]
): Monaco.IDisposable {
	const mapKind = (k: CommandSuggestion['kind']) => {
		if (k === 'function') return monaco.languages.CompletionItemKind.Function;
		if (k === 'snippet') return monaco.languages.CompletionItemKind.Snippet;
		return monaco.languages.CompletionItemKind.Keyword;
	};

	const triggerCharacters =
		spec.kind === 'mongodb' ? ['.', '$', '"'] : spec.kind === 'dynamodb' ? ['"', ' '] : [' '];

	return monaco.languages.registerCompletionItemProvider(spec.languageId, {
		triggerCharacters,
		provideCompletionItems(model, position) {
			if (model.uri.toString() !== modelUri.toString()) {
				return { suggestions: [] };
			}
			const word = model.getWordUntilPosition(position);
			const range: Monaco.IRange = {
				startLineNumber: position.lineNumber,
				endLineNumber: position.lineNumber,
				startColumn: word.startColumn,
				endColumn: word.endColumn
			};

			const suggestions: Monaco.languages.CompletionItem[] = [];
			const collections = getCollectionNames();

			if (spec.kind === 'redis') {
				for (const item of REDIS_COMMANDS) {
					suggestions.push({
						label: item.label,
						kind: mapKind(item.kind),
						detail: item.detail,
						insertText: item.insertText,
						range
					});
				}
				for (const name of collections) {
					if (name === 'keys') continue;
					suggestions.push({
						label: name,
						kind: monaco.languages.CompletionItemKind.Folder,
						detail: 'Redis keyspace pattern',
						insertText: `SCAN 0 MATCH ${name} COUNT 50`,
						range
					});
				}
			} else if (spec.kind === 'mongodb') {
				for (const name of collections) {
					suggestions.push({
						label: `db.${name}.find()`,
						kind: monaco.languages.CompletionItemKind.Class,
						detail: `Query collection ${name}`,
						insertText: `db.${name}.find({}).limit(25)`,
						range
					});
				}
				for (const item of MONGODB_SUGGESTIONS) {
					suggestions.push({
						label: item.label,
						kind: mapKind(item.kind),
						detail: item.detail,
						insertText: item.insertText,
						range
					});
				}
			} else if (spec.kind === 'dynamodb') {
				for (const name of collections) {
					suggestions.push({
						label: `"${name}"`,
						kind: monaco.languages.CompletionItemKind.Class,
						detail: `DynamoDB table ${name}`,
						insertText: `"${name}"`,
						range
					});
				}
				for (const item of PARTIQL_SUGGESTIONS) {
					suggestions.push({
						label: item.label,
						kind: mapKind(item.kind),
						detail: item.detail,
						insertText: item.insertText,
						range
					});
				}
			}

			return { suggestions };
		}
	});
}
