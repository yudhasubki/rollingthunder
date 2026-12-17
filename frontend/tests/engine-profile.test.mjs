import assert from 'node:assert/strict';
import test from 'node:test';

import { getEngineUIProfile, resolveEngineKind } from '../src/lib/database/engineProfile.ts';

test('maps engines to native SQL vs NoSQL UI terminology', () => {
	assert.equal(resolveEngineKind('postgres'), 'sql');
	assert.equal(resolveEngineKind('redis'), 'redis');
	assert.equal(resolveEngineKind('Valkey'), 'redis');
	assert.equal(resolveEngineKind('mongodb'), 'mongodb');
	assert.equal(resolveEngineKind('dynamodb'), 'dynamodb');

	const redis = getEngineUIProfile('redis');
	assert.equal(redis.isNoSQL, true);
	assert.equal(redis.collectionPlural, 'Keyspaces');
	assert.equal(redis.namespacePlural, 'Databases');
	assert.equal(redis.showSchemaDiagram, false);
	assert.equal(redis.dataTabLabel, 'Keys');

	const mongo = getEngineUIProfile('mongodb');
	assert.equal(mongo.isNoSQL, true);
	assert.equal(mongo.collectionPlural, 'Collections');
	assert.equal(mongo.showSchemaDiagram, false);
	assert.equal(mongo.dataTabLabel, 'Documents');

	const dynamo = getEngineUIProfile('dynamodb');
	assert.equal(dynamo.isNoSQL, true);
	assert.equal(dynamo.namespacePlural, 'AWS Regions');
	assert.equal(dynamo.showSchemaDiagram, false);
	assert.equal(dynamo.dataTabLabel, 'Items');

	const sql = getEngineUIProfile('postgres');
	assert.equal(sql.isNoSQL, false);
	assert.equal(sql.collectionPlural, 'Tables');
	assert.equal(sql.showSchemaDiagram, true);
});
