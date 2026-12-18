import assert from 'node:assert/strict';
import test from 'node:test';

import { getEngineEditorSpec } from '../src/lib/editor/languages.ts';

test('selects dedicated Monaco language and starter snippet per database engine', () => {
	const redis = getEngineEditorSpec('redis');
	assert.equal(redis.languageId, 'redis');
	assert.equal(redis.enableSqlLint, false);
	assert.match(redis.starterContent, /PING/);
	assert.doesNotMatch(redis.starterContent, /SELECT/i);

	const mongo = getEngineEditorSpec('mongodb');
	assert.equal(mongo.languageId, 'javascript');
	assert.equal(mongo.enableSqlLint, false);
	assert.match(mongo.starterContent, /dbStats/);
	assert.doesNotMatch(mongo.starterContent, /SELECT/i);

	const dynamo = getEngineEditorSpec('dynamodb');
	assert.equal(dynamo.languageId, 'partiql');
	assert.equal(dynamo.enableSqlLint, false);
	assert.match(dynamo.starterContent, /PartiQL/);

	const pg = getEngineEditorSpec('postgres');
	assert.equal(pg.languageId, 'sql');
	assert.equal(pg.enableSqlLint, true);
	assert.match(pg.starterContent, /SELECT \* FROM/);
});
