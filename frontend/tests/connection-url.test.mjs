import assert from 'node:assert/strict';
import test from 'node:test';

import { parseConnectionURL } from '../src/lib/connection/urlParser.ts';

test('parses PostgreSQL connection URLs including .env prefix and encoded secrets', () => {
	const parsed = parseConnectionURL(
		'DATABASE_URL="postgresql://admin:p%40ss%3Aword@db.example.com:5433/analytics?sslmode=verify-full"'
	);
	assert.equal(parsed.provider, 'postgres');
	assert.equal(parsed.host, 'db.example.com');
	assert.equal(parsed.port, '5433');
	assert.equal(parsed.username, 'admin');
	assert.equal(parsed.password, 'p@ss:word');
	assert.equal(parsed.database, 'analytics');
	assert.equal(parsed.sslMode, 'verify-full');
	assert.equal(parsed.suggestedName, 'analytics (db.example.com)');
});

test('parses MySQL, MariaDB, SQL Server, Oracle, and SQLite URLs with defaults', () => {
	const mysql = parseConnectionURL('mariadb://root:secret@127.0.0.1/shop?tls=true');
	assert.equal(mysql.provider, 'mysql');
	assert.equal(mysql.port, '3306');
	assert.equal(mysql.database, 'shop');
	assert.equal(mysql.sslMode, 'require');

	const sqlserver = parseConnectionURL(
		'sqlserver://sa:Pass123@sql.internal:1433?database=billing&encrypt=strict'
	);
	assert.equal(sqlserver.provider, 'sqlserver');
	assert.equal(sqlserver.database, 'billing');
	assert.equal(sqlserver.sslMode, 'strict');

	const oracle = parseConnectionURL('oracle://app_user:secret@ora.internal/FREEPDB1');
	assert.equal(oracle.provider, 'oracle');
	assert.equal(oracle.port, '1521');
	assert.equal(oracle.database, 'FREEPDB1');

	const sqlite = parseConnectionURL('sqlite:///var/data/local.db');
	assert.equal(sqlite.provider, 'sqlite');
	assert.equal(sqlite.database, '/var/data/local.db');
	assert.equal(sqlite.suggestedName, 'local.db');

	const redis = parseConnectionURL('redis://:topsecret@cache.internal:6379/2');
	assert.equal(redis.provider, 'redis');
	assert.equal(redis.port, '6379');
	assert.equal(redis.username, '');
	assert.equal(redis.password, 'topsecret');
	assert.equal(redis.database, '2');
	assert.equal(redis.sslMode, 'disable');

	const rediss = parseConnectionURL('rediss://default:pass@upstash.example.com');
	assert.equal(rediss.provider, 'redis');
	assert.equal(rediss.port, '6379');
	assert.equal(rediss.database, '0');
	assert.equal(rediss.sslMode, 'require');

	const mongo = parseConnectionURL('mongodb://app:secret@mongo.internal:27017/orders?tls=true');
	assert.equal(mongo.provider, 'mongodb');
	assert.equal(mongo.host, 'mongo.internal');
	assert.equal(mongo.port, '27017');
	assert.equal(mongo.database, 'orders');
	assert.equal(mongo.sslMode, 'require');

	const mongoSrv = parseConnectionURL('mongodb+srv://user:pass@cluster0.example.mongodb.net/prod');
	assert.equal(mongoSrv.provider, 'mongodb');
	assert.equal(mongoSrv.port, '');
	assert.equal(mongoSrv.database, 'prod');
	assert.equal(mongoSrv.sslMode, 'require');

	const dynamo = parseConnectionURL('dynamodb://localhost:8000/ap-southeast-1');
	assert.equal(dynamo.provider, 'dynamodb');
	assert.equal(dynamo.host, 'localhost');
	assert.equal(dynamo.port, '8000');
	assert.equal(dynamo.database, 'ap-southeast-1');
});

test('rejects unsupported or malformed connection URLs clearly', () => {
	assert.throws(() => parseConnectionURL(''), /Paste a connection URL/);
	assert.throws(() => parseConnectionURL('cassandra://localhost:9042'), /Unsupported scheme/);
	assert.throws(() => parseConnectionURL('postgres:///missing-host'), /missing a hostname/);
});
