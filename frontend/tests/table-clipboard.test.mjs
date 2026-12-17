import assert from 'node:assert/strict';
import test from 'node:test';

import {
	formatRowsAsInsertSQL,
	formatRowsAsMarkdown,
	formatRowsAsTsv,
	formatValuesAsSqlInClause,
	inspectJsonValue
} from '../src/lib/table/clipboard.ts';

test('formats rows as dialect-quoted SQL INSERT statements', () => {
	const sql = formatRowsAsInsertSQL(
		'public.users',
		['id', 'name', 'active', 'meta'],
		[
			{ id: 1, name: "O'Brien", active: true, meta: { role: 'admin' } },
			{ id: 2, name: null, active: false, meta: null }
		],
		'postgres'
	);

	assert.equal(
		sql,
		[
			`INSERT INTO "public"."users" ("id", "name", "active", "meta") VALUES (1, 'O''Brien', TRUE, '{"role":"admin"}');`,
			`INSERT INTO "public"."users" ("id", "name", "active", "meta") VALUES (2, NULL, FALSE, NULL);`
		].join('\n')
	);

	const mysqlSql = formatRowsAsInsertSQL('orders', ['id'], [{ id: 42 }], 'mysql');
	assert.equal(mysqlSql, 'INSERT INTO `orders` (`id`) VALUES (42);');

	const mssqlSql = formatRowsAsInsertSQL('dbo.orders', ['id'], [{ id: 42 }], 'sqlserver');
	assert.equal(mssqlSql, 'INSERT INTO [dbo].[orders] ([id]) VALUES (42);');
});

test('formats unique non-null values as SQL IN clause', () => {
	assert.equal(formatValuesAsSqlInClause([1, 2, 2, null, undefined, 3]), '(1, 2, 3)');
	assert.equal(formatValuesAsSqlInClause(['a', "b'c", 'a']), "('a', 'b''c')");
	assert.equal(formatValuesAsSqlInClause([null]), '()');
});

test('formats rows as Markdown table and TSV', () => {
	const md = formatRowsAsMarkdown(['id', 'note'], [{ id: 1, note: 'a | b\nc' }]);
	assert.equal(md, '| id | note |\n| --- | --- |\n| 1 | a \\| b<br>c |');

	const tsv = formatRowsAsTsv(['id', 'note'], [{ id: 1, note: 'hello\tworld' }]);
	assert.equal(tsv, 'id\tnote\n1\thello world');
});

test('detects and formats JSON strings and objects while leaving plain strings untouched', () => {
	const fromString = inspectJsonValue('{"a":1,"b":[2,3]}');
	assert.equal(fromString.isJson, true);
	assert.match(fromString.formatted, /"a": 1/);
	assert.equal(fromString.compact, '{"a":1,"b":[2,3]}');

	const plain = inspectJsonValue('{not valid json}');
	assert.equal(plain.isJson, false);
	assert.equal(plain.formatted, '{not valid json}');
});
