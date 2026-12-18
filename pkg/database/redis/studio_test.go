package redis

import (
	"context"
	"testing"

	"rollingthunder/pkg/database"
)

func TestRedisInspectCreateMutateKey(t *testing.T) {
	_, host, port := startMiniRESPServer(t)
	driver := NewRedis(context.Background(), Config{Host: host, Port: port, Db: "0"})
	if err := driver.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = driver.Close() })

	// Inspect string key
	detail, err := driver.InspectKey(context.Background(), "db0", "user:1")
	if err != nil {
		t.Fatalf("InspectKey string: %v", err)
	}
	if detail.Type != "string" || detail.StringValue != `{"name":"alice"}` {
		t.Fatalf("unexpected string detail: %+v", detail)
	}
	if detail.MemoryBytes != 128 || detail.Encoding != "embstr" {
		t.Fatalf("expected memory/encoding metadata, got mem=%d enc=%q", detail.MemoryBytes, detail.Encoding)
	}

	// Inspect hash key
	hashDetail, err := driver.InspectKey(context.Background(), "db0", "session:42")
	if err != nil {
		t.Fatalf("InspectKey hash: %v", err)
	}
	if hashDetail.Type != "hash" || len(hashDetail.HashEntries) != 2 {
		t.Fatalf("unexpected hash detail: %+v", hashDetail)
	}

	// Create new hash key with TTL
	created, err := driver.CreateKey(context.Background(), "db0", database.RedisCreateKeyRequest{
		Key:        "profile:99",
		Type:       "hash",
		TTLSeconds: 600,
		HashEntries: []database.RedisHashEntry{
			{Field: "name", Value: "Yudha"},
			{Field: "tier", Value: "pro"},
		},
	})
	if err != nil {
		t.Fatalf("CreateKey hash: %v", err)
	}
	if created.Type != "hash" || len(created.HashEntries) != 2 || created.TTLSeconds != 600 {
		t.Fatalf("unexpected created hash: %+v", created)
	}

	// Mutate hash: HSET new field, HDEL field, persist TTL, rename, delete
	updated, err := driver.MutateKey(context.Background(), "db0", database.RedisMutateKeyRequest{
		Key:    "profile:99",
		Action: "hset",
		Field:  "city",
		Value:  "Jakarta",
	})
	if err != nil || len(updated.HashEntries) != 3 {
		t.Fatalf("MutateKey hset: err=%v entries=%d", err, len(updated.HashEntries))
	}

	persisted, err := driver.MutateKey(context.Background(), "db0", database.RedisMutateKeyRequest{
		Key:        "profile:99",
		Action:     "set_ttl",
		TTLSeconds: -1,
	})
	if err != nil || persisted.TTLSeconds != -1 {
		t.Fatalf("MutateKey persist: err=%v ttl=%d", err, persisted.TTLSeconds)
	}

	renamed, err := driver.MutateKey(context.Background(), "db0", database.RedisMutateKeyRequest{
		Key:    "profile:99",
		Action: "rename",
		NewKey: "profile:100",
	})
	if err != nil || renamed.Key != "profile:100" {
		t.Fatalf("MutateKey rename: err=%v key=%q", err, renamed.Key)
	}

	deleted, err := driver.MutateKey(context.Background(), "db0", database.RedisMutateKeyRequest{
		Key:    "profile:100",
		Action: "delete",
	})
	if err != nil || deleted.Type != "none" {
		t.Fatalf("MutateKey delete: err=%v detail=%+v", err, deleted)
	}
}

func TestRedisServerTelemetryAndActivity(t *testing.T) {
	_, host, port := startMiniRESPServer(t)
	driver := NewRedis(context.Background(), Config{Host: host, Port: port, Db: "0"})
	if err := driver.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = driver.Close() })

	telemetry, err := driver.GetServerTelemetry(context.Background())
	if err != nil {
		t.Fatalf("GetServerTelemetry: %v", err)
	}
	if telemetry.Version != "7.2.5" || telemetry.Role != "master" {
		t.Fatalf("unexpected telemetry server info: %+v", telemetry)
	}
	if telemetry.OpsPerSec != 342 || telemetry.UsedMemoryBytes != 10485760 {
		t.Fatalf("unexpected ops/memory: ops=%v mem=%d", telemetry.OpsPerSec, telemetry.UsedMemoryBytes)
	}
	if !telemetry.HasHitRate || telemetry.HitRatePercent != 90 {
		t.Fatalf("expected 90%% hit rate, got has=%v pct=%v", telemetry.HasHitRate, telemetry.HitRatePercent)
	}
	if len(telemetry.Keyspaces) != 1 || telemetry.Keyspaces[0].DB != "db0" || telemetry.Keyspaces[0].Keys != 4 {
		t.Fatalf("unexpected keyspaces: %+v", telemetry.Keyspaces)
	}
	if len(telemetry.Clients) != 2 {
		t.Fatalf("expected 2 clients, got %d", len(telemetry.Clients))
	}

	activity, err := driver.GetDatabaseActivity(context.Background())
	if err != nil {
		t.Fatalf("GetDatabaseActivity: %v", err)
	}
	if !activity.Supported || len(activity.Sessions) != 2 {
		t.Fatalf("unexpected activity: %+v", activity)
	}
	if !activity.Sessions[1].Waiting {
		t.Fatalf("expected second client (flags=b) to be waiting: %+v", activity.Sessions[1])
	}

	receivers, err := driver.PublishMessage(context.Background(), "events:orders", `{"id":1}`)
	if err != nil || receivers != 1 {
		t.Fatalf("PublishMessage: err=%v receivers=%d", err, receivers)
	}
}
