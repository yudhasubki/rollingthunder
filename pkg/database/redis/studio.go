package redis

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"rollingthunder/pkg/database"
)

const (
	maxInspectCollectionItems = 500
	maxInspectStreamEntries   = 200
	maxPubSubBufferMessages   = 500
	maxSlowlogEntries         = 50
)

// InspectKey returns a full type-aware snapshot of a Redis key including metadata and typed values.
func (r *Redis) InspectKey(
	ctx context.Context,
	schema string,
	key string,
) (database.RedisKeyDetail, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	trimmedKey := strings.TrimSpace(key)
	if trimmedKey == "" {
		return database.RedisKeyDetail{}, errors.New("key name is required")
	}

	client, _, err := r.clientForSchema(schema)
	if err != nil {
		return database.RedisKeyDetail{}, err
	}

	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	keyType, err := client.Type(opCtx, trimmedKey).Result()
	if err != nil {
		return database.RedisKeyDetail{}, fmt.Errorf("inspect key type %q: %w", trimmedKey, err)
	}
	if keyType == "none" {
		return database.RedisKeyDetail{}, fmt.Errorf("key %q does not exist", trimmedKey)
	}

	ttlDur, ttlErr := client.TTL(opCtx, trimmedKey).Result()
	ttlSec := int64(-1)
	if ttlErr == nil {
		if ttlDur < 0 {
			ttlSec = -1
		} else {
			ttlSec = int64(math.Round(ttlDur.Seconds()))
		}
	}

	var memBytes int64
	if mem, memErr := client.MemoryUsage(opCtx, trimmedKey).Result(); memErr == nil {
		memBytes = mem
	}

	var encoding string
	if enc, encErr := client.ObjectEncoding(opCtx, trimmedKey).Result(); encErr == nil {
		encoding = enc
	}

	detail := database.RedisKeyDetail{
		Key:           trimmedKey,
		Type:          strings.ToLower(keyType),
		TTLSeconds:    ttlSec,
		MemoryBytes:   memBytes,
		Encoding:      encoding,
		HashEntries:   []database.RedisHashEntry{},
		ListEntries:   []database.RedisListEntry{},
		SetMembers:    []string{},
		ZSetEntries:   []database.RedisZSetEntry{},
		StreamEntries: []database.RedisStreamEntry{},
		StreamGroups:  []database.RedisStreamGroup{},
	}

	switch detail.Type {
	case "string":
		val, err := client.Get(opCtx, trimmedKey).Result()
		if err != nil && !errors.Is(err, goredis.Nil) {
			return database.RedisKeyDetail{}, err
		}
		detail.StringValue = val
		detail.Length = int64(len(val))

	case "hash":
		fields, err := client.HGetAll(opCtx, trimmedKey).Result()
		if err != nil {
			return database.RedisKeyDetail{}, err
		}
		keys := make([]string, 0, len(fields))
		for f := range fields {
			keys = append(keys, f)
		}
		sort.Strings(keys)
		detail.Length = int64(len(keys))
		if len(keys) > maxInspectCollectionItems {
			keys = keys[:maxInspectCollectionItems]
			detail.Truncated = true
		}
		entries := make([]database.RedisHashEntry, 0, len(keys))
		for _, f := range keys {
			entries = append(entries, database.RedisHashEntry{Field: f, Value: fields[f]})
		}
		detail.HashEntries = entries

	case "list":
		total, _ := client.LLen(opCtx, trimmedKey).Result()
		items, err := client.LRange(opCtx, trimmedKey, 0, maxInspectCollectionItems-1).Result()
		if err != nil {
			return database.RedisKeyDetail{}, err
		}
		detail.Length = total
		if total > int64(len(items)) {
			detail.Truncated = true
		}
		entries := make([]database.RedisListEntry, 0, len(items))
		for idx, v := range items {
			entries = append(entries, database.RedisListEntry{Index: int64(idx), Value: v})
		}
		detail.ListEntries = entries

	case "set":
		total, _ := client.SCard(opCtx, trimmedKey).Result()
		members, err := client.SMembers(opCtx, trimmedKey).Result()
		if err != nil {
			return database.RedisKeyDetail{}, err
		}
		sort.Strings(members)
		detail.Length = total
		if len(members) > maxInspectCollectionItems {
			members = members[:maxInspectCollectionItems]
			detail.Truncated = true
		}
		detail.SetMembers = members

	case "zset":
		total, _ := client.ZCard(opCtx, trimmedKey).Result()
		items, err := client.ZRangeWithScores(opCtx, trimmedKey, 0, maxInspectCollectionItems-1).Result()
		if err != nil {
			return database.RedisKeyDetail{}, err
		}
		detail.Length = total
		if total > int64(len(items)) {
			detail.Truncated = true
		}
		entries := make([]database.RedisZSetEntry, 0, len(items))
		for _, item := range items {
			entries = append(entries, database.RedisZSetEntry{
				Member: fmt.Sprint(item.Member),
				Score:  item.Score,
			})
		}
		detail.ZSetEntries = entries

	case "stream":
		total, _ := client.XLen(opCtx, trimmedKey).Result()
		msgs, err := client.XRevRangeN(opCtx, trimmedKey, "+", "-", maxInspectStreamEntries).Result()
		if err != nil {
			return database.RedisKeyDetail{}, err
		}
		detail.Length = total
		if total > int64(len(msgs)) {
			detail.Truncated = true
		}
		entries := make([]database.RedisStreamEntry, 0, len(msgs))
		for _, msg := range msgs {
			fieldKeys := make([]string, 0, len(msg.Values))
			for fk := range msg.Values {
				fieldKeys = append(fieldKeys, fk)
			}
			sort.Strings(fieldKeys)
			fields := make([]database.RedisHashEntry, 0, len(fieldKeys))
			for _, fk := range fieldKeys {
				fields = append(fields, database.RedisHashEntry{
					Field: fk,
					Value: fmt.Sprint(msg.Values[fk]),
				})
			}
			entries = append(entries, database.RedisStreamEntry{ID: msg.ID, Fields: fields})
		}
		detail.StreamEntries = entries

		if groups, gErr := client.XInfoGroups(opCtx, trimmedKey).Result(); gErr == nil {
			groupEntries := make([]database.RedisStreamGroup, 0, len(groups))
			for _, g := range groups {
				groupEntries = append(groupEntries, database.RedisStreamGroup{
					Name:            g.Name,
					Consumers:       g.Consumers,
					Pending:         g.Pending,
					LastDeliveredID: g.LastDeliveredID,
				})
			}
			detail.StreamGroups = groupEntries
		}

	default:
		if raw, err := client.Do(opCtx, "DUMP", trimmedKey).Text(); err == nil {
			detail.StringValue = raw
			detail.Length = int64(len(raw))
		}
	}

	return detail, nil
}

// CreateKey creates a new Redis key of any supported type with optional TTL.
func (r *Redis) CreateKey(
	ctx context.Context,
	schema string,
	req database.RedisCreateKeyRequest,
) (database.RedisKeyDetail, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return database.RedisKeyDetail{}, errors.New("key name is required")
	}

	client, _, err := r.clientForSchema(schema)
	if err != nil {
		return database.RedisKeyDetail{}, err
	}

	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	keyType := strings.ToLower(strings.TrimSpace(req.Type))
	if keyType == "" {
		keyType = "string"
	}

	switch keyType {
	case "string":
		var ttl time.Duration
		if req.TTLSeconds > 0 {
			ttl = time.Duration(req.TTLSeconds) * time.Second
		}
		if err := client.Set(opCtx, key, req.StringValue, ttl).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "hash":
		if len(req.HashEntries) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one hash field is required")
		}
		args := make([]any, 0, len(req.HashEntries)*2)
		for _, entry := range req.HashEntries {
			field := strings.TrimSpace(entry.Field)
			if field == "" {
				continue
			}
			args = append(args, field, entry.Value)
		}
		if len(args) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one non-empty hash field is required")
		}
		if err := client.HSet(opCtx, key, args...).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "list":
		if len(req.ListValues) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one list item is required")
		}
		args := make([]any, 0, len(req.ListValues))
		for _, v := range req.ListValues {
			args = append(args, v)
		}
		if err := client.RPush(opCtx, key, args...).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "set":
		if len(req.SetMembers) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one set member is required")
		}
		args := make([]any, 0, len(req.SetMembers))
		for _, v := range req.SetMembers {
			args = append(args, v)
		}
		if err := client.SAdd(opCtx, key, args...).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "zset":
		if len(req.ZSetEntries) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one sorted set member is required")
		}
		members := make([]goredis.Z, 0, len(req.ZSetEntries))
		for _, entry := range req.ZSetEntries {
			members = append(members, goredis.Z{Score: entry.Score, Member: entry.Member})
		}
		if err := client.ZAdd(opCtx, key, members...).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "stream":
		if len(req.StreamFields) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one stream field is required")
		}
		values := make(map[string]any, len(req.StreamFields))
		for _, f := range req.StreamFields {
			if strings.TrimSpace(f.Field) != "" {
				values[f.Field] = f.Value
			}
		}
		if len(values) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one non-empty stream field is required")
		}
		if err := client.XAdd(opCtx, &goredis.XAddArgs{
			Stream: key,
			ID:     "*",
			Values: values,
		}).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	default:
		return database.RedisKeyDetail{}, fmt.Errorf("unsupported Redis key type %q", keyType)
	}

	if keyType != "string" && req.TTLSeconds > 0 {
		if err := client.Expire(opCtx, key, time.Duration(req.TTLSeconds)*time.Second).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}
	}

	return r.InspectKey(opCtx, schema, key)
}

// MutateKey applies a structured mutation to an existing Redis key and returns the refreshed key detail.
func (r *Redis) MutateKey(
	ctx context.Context,
	schema string,
	req database.RedisMutateKeyRequest,
) (database.RedisKeyDetail, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return database.RedisKeyDetail{}, errors.New("key name is required")
	}

	client, _, err := r.clientForSchema(schema)
	if err != nil {
		return database.RedisKeyDetail{}, err
	}

	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	action := strings.ToLower(strings.TrimSpace(req.Action))
	targetKey := key

	switch action {
	case "set_string":
		// Preserve existing TTL when updating a string value.
		existingTTL, ttlErr := client.TTL(opCtx, key).Result()
		var ttl time.Duration
		if ttlErr == nil && existingTTL > 0 {
			ttl = existingTTL
		}
		if err := client.Set(opCtx, key, req.Value, ttl).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "hset":
		if strings.TrimSpace(req.Field) == "" {
			return database.RedisKeyDetail{}, errors.New("hash field name is required")
		}
		if err := client.HSet(opCtx, key, req.Field, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "hdel":
		if strings.TrimSpace(req.Field) == "" {
			return database.RedisKeyDetail{}, errors.New("hash field name is required")
		}
		if err := client.HDel(opCtx, key, req.Field).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "lpush":
		if err := client.LPush(opCtx, key, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "rpush":
		if err := client.RPush(opCtx, key, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "lset":
		if err := client.LSet(opCtx, key, req.Index, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "lrem":
		if err := client.LRem(opCtx, key, 1, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "sadd":
		if err := client.SAdd(opCtx, key, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "srem":
		if err := client.SRem(opCtx, key, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "zadd":
		if err := client.ZAdd(opCtx, key, goredis.Z{Score: req.Score, Member: req.Value}).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "zrem":
		if err := client.ZRem(opCtx, key, req.Value).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "xadd":
		values := make(map[string]any, len(req.StreamFields))
		for _, f := range req.StreamFields {
			if strings.TrimSpace(f.Field) != "" {
				values[f.Field] = f.Value
			}
		}
		if len(values) == 0 {
			return database.RedisKeyDetail{}, errors.New("at least one stream field is required")
		}
		id := strings.TrimSpace(req.StreamID)
		if id == "" {
			id = "*"
		}
		if err := client.XAdd(opCtx, &goredis.XAddArgs{
			Stream: key,
			ID:     id,
			Values: values,
		}).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "xdel":
		id := strings.TrimSpace(req.StreamID)
		if id == "" {
			return database.RedisKeyDetail{}, errors.New("stream entry ID is required")
		}
		if err := client.XDel(opCtx, key, id).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}

	case "set_ttl":
		if req.TTLSeconds <= 0 {
			if err := client.Persist(opCtx, key).Err(); err != nil {
				return database.RedisKeyDetail{}, err
			}
		} else {
			if err := client.Expire(opCtx, key, time.Duration(req.TTLSeconds)*time.Second).Err(); err != nil {
				return database.RedisKeyDetail{}, err
			}
		}

	case "rename":
		newKey := strings.TrimSpace(req.NewKey)
		if newKey == "" {
			return database.RedisKeyDetail{}, errors.New("new key name is required")
		}
		if err := client.Rename(opCtx, key, newKey).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}
		targetKey = newKey

	case "delete":
		if err := client.Del(opCtx, key).Err(); err != nil {
			return database.RedisKeyDetail{}, err
		}
		return database.RedisKeyDetail{Key: key, Type: "none"}, nil

	default:
		return database.RedisKeyDetail{}, fmt.Errorf("unsupported Redis mutation action %q", req.Action)
	}

	detail, err := r.InspectKey(opCtx, schema, targetKey)
	if err != nil {
		// Removing the last member of a hash/list/set/zset deletes the key automatically in Redis.
		if strings.Contains(err.Error(), "does not exist") {
			return database.RedisKeyDetail{Key: targetKey, Type: "none"}, nil
		}
		return database.RedisKeyDetail{}, err
	}
	return detail, nil
}

// GetServerTelemetry collects live Redis/Valkey metrics, keyspaces, slowlog, and connected clients.
func (r *Redis) GetServerTelemetry(ctx context.Context) (database.ServerTelemetry, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return database.ServerTelemetry{}, err
	}

	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	started := time.Now()
	if err := client.Ping(opCtx).Err(); err != nil {
		return database.ServerTelemetry{}, fmt.Errorf("ping Redis server: %w", err)
	}
	latencyMs := float64(time.Since(started).Microseconds()) / 1000.0

	rawInfo, err := client.Info(opCtx, "all").Result()
	if err != nil {
		rawInfo, err = client.Info(opCtx).Result()
		if err != nil {
			return database.ServerTelemetry{}, fmt.Errorf("read Redis INFO: %w", err)
		}
	}

	sections := parseRedisInfoSections(rawInfo)
	telemetry := database.ServerTelemetry{
		CapturedAt:   time.Now().UTC().Format(time.RFC3339),
		Engine:       database.DriverRedis,
		DisplayName:  "Redis",
		LatencyMs:    math.Round(latencyMs*100) / 100,
		Keyspaces:    []database.RedisKeyspaceStat{},
		Slowlog:      []database.RedisSlowlogEntry{},
		Clients:      []database.RedisClientEntry{},
		InfoSections: sections,
		Metrics:      []database.TelemetryMetric{},
	}

	serverSec := sections["server"]
	if v := serverSec["valkey_version"]; v != "" {
		telemetry.DisplayName = "Valkey"
		telemetry.Version = v
	} else if v := serverSec["redis_version"]; v != "" {
		telemetry.Version = v
	}
	telemetry.UptimeSeconds = parseInt64(serverSec["uptime_in_seconds"])

	replSec := sections["replication"]
	telemetry.Role = replSec["role"]
	if telemetry.Role == "" {
		telemetry.Role = "standalone"
	}

	memSec := sections["memory"]
	telemetry.UsedMemoryBytes = parseInt64(memSec["used_memory"])
	telemetry.PeakMemoryBytes = parseInt64(memSec["used_memory_peak"])
	telemetry.MaxMemoryBytes = parseInt64(memSec["maxmemory"])
	telemetry.MemoryFragRatio = parseFloat64(memSec["mem_fragmentation_ratio"])

	clientsSec := sections["clients"]
	telemetry.ConnectedClients = parseInt64(clientsSec["connected_clients"])
	telemetry.BlockedClients = parseInt64(clientsSec["blocked_clients"])
	telemetry.TotalSessions = telemetry.ConnectedClients
	telemetry.WaitingSessions = telemetry.BlockedClients
	if telemetry.ConnectedClients >= telemetry.BlockedClients {
		telemetry.ActiveSessions = telemetry.ConnectedClients - telemetry.BlockedClients
	}

	statsSec := sections["stats"]
	telemetry.OpsPerSec = parseFloat64(statsSec["instantaneous_ops_per_sec"])
	telemetry.KeyspaceHits = parseInt64(statsSec["keyspace_hits"])
	telemetry.KeyspaceMisses = parseInt64(statsSec["keyspace_misses"])
	telemetry.EvictedKeys = parseInt64(statsSec["evicted_keys"])
	telemetry.ExpiredKeys = parseInt64(statsSec["expired_keys"])
	totalLookups := telemetry.KeyspaceHits + telemetry.KeyspaceMisses
	if totalLookups > 0 {
		telemetry.HasHitRate = true
		telemetry.HitRatePercent = math.Round((float64(telemetry.KeyspaceHits)/float64(totalLookups))*10000) / 100
	}

	// Parse keyspace section (db0:keys=...,expires=...,avg_ttl=...)
	if ksSec, ok := sections["keyspace"]; ok {
		dbNames := make([]string, 0, len(ksSec))
		for dbName := range ksSec {
			dbNames = append(dbNames, dbName)
		}
		sort.Slice(dbNames, func(i, j int) bool {
			return parseDBIndex(dbNames[i]) < parseDBIndex(dbNames[j])
		})
		for _, dbName := range dbNames {
			stat := parseKeyspaceStat(dbName, ksSec[dbName])
			telemetry.TotalKeys += stat.Keys
			telemetry.Keyspaces = append(telemetry.Keyspaces, stat)
		}
	}

	// Best-effort SLOWLOG GET
	if slowEntries, sErr := client.SlowLogGet(opCtx, maxSlowlogEntries).Result(); sErr == nil {
		for _, entry := range slowEntries {
			telemetry.Slowlog = append(telemetry.Slowlog, database.RedisSlowlogEntry{
				ID:             entry.ID,
				Timestamp:      entry.Time.UTC().Format(time.RFC3339),
				DurationMicros: entry.Duration.Microseconds(),
				Command:        strings.Join(entry.Args, " "),
				ClientAddr:     entry.ClientAddr,
				ClientName:     entry.ClientName,
			})
		}
	}

	// Best-effort CLIENT LIST
	if rawClients, cErr := client.ClientList(opCtx).Result(); cErr == nil {
		telemetry.Clients = parseClientList(rawClients)
	}

	return telemetry, nil
}

// GetDatabaseActivity implements database.ActivityDriver so Redis clients also appear in Database Tools -> Activity.
func (r *Redis) GetDatabaseActivity(ctx context.Context) (database.DatabaseActivity, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return database.DatabaseActivity{}, err
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	rawClients, err := client.ClientList(opCtx).Result()
	if err != nil {
		return database.DatabaseActivity{}, err
	}
	parsed := parseClientList(rawClients)
	sessions := make([]database.DatabaseSession, 0, len(parsed))
	for _, c := range parsed {
		state := "active"
		if c.IdleSeconds >= 5 {
			state = "idle"
		}
		waiting := strings.Contains(c.Flags, "b")
		if waiting {
			state = "blocked"
		}
		sessions = append(sessions, database.DatabaseSession{
			ID:         c.ID,
			User:       c.Name,
			Database:   "db" + c.DB,
			Client:     c.Addr,
			State:      state,
			Command:    c.Cmd,
			DurationMS: c.AgeSeconds * 1000,
			Waiting:    waiting,
			BlockedBy:  []string{},
		})
	}
	return database.DatabaseActivity{
		Supported:           true,
		Engine:              database.DriverRedis,
		CanCancelQuery:      false,
		CanTerminateSession: true,
		Sessions:            sessions,
		CapturedAt:          time.Now().UTC(),
	}, nil
}

// CancelDatabaseSession implements database.ActivityDriver for Redis using CLIENT KILL ID <id>.
func (r *Redis) CancelDatabaseSession(ctx context.Context, sessionID string, terminate bool) error {
	if !terminate {
		return errors.New("Redis supports terminating a client connection (CLIENT KILL), not query-only cancel")
	}
	if ctx == nil {
		ctx = r.baseContext()
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return err
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	return client.Do(opCtx, "CLIENT", "KILL", "ID", strings.TrimSpace(sessionID)).Err()
}

// PublishMessage publishes a message to a Redis Pub/Sub channel and returns the subscriber count.
func (r *Redis) PublishMessage(ctx context.Context, channel string, message string) (int64, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	trimmed := strings.TrimSpace(channel)
	if trimmed == "" {
		return 0, errors.New("channel name is required")
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return 0, err
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	return client.Publish(opCtx, trimmed, message).Result()
}

type redisPubSubSession struct {
	sessionID string
	channel   string
	pattern   bool
	pubsub    *goredis.PubSub
	cancel    context.CancelFunc

	mu       sync.Mutex
	active   bool
	nextID   int64
	messages []database.RedisPubSubMessage
	errMsg   string
}

// StartPubSub opens a live Redis SUBSCRIBE or PSUBSCRIBE session backed by a bounded ring buffer.
func (r *Redis) StartPubSub(
	_ context.Context,
	sessionID string,
	channel string,
	pattern bool,
) (database.PubSubSession, error) {
	trimmed := strings.TrimSpace(channel)
	if trimmed == "" {
		return nil, errors.New("channel or pattern is required")
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return nil, err
	}

	subCtx, cancel := context.WithCancel(r.baseContext())
	var ps *goredis.PubSub
	if pattern {
		ps = client.PSubscribe(subCtx, trimmed)
	} else {
		ps = client.Subscribe(subCtx, trimmed)
	}

	// Verify subscription handshake before returning.
	confirmCtx, confirmCancel := context.WithTimeout(subCtx, defaultTimeout)
	_, err = ps.Receive(confirmCtx)
	confirmCancel()
	if err != nil {
		cancel()
		_ = ps.Close()
		return nil, fmt.Errorf("subscribe to %q: %w", trimmed, err)
	}

	session := &redisPubSubSession{
		sessionID: sessionID,
		channel:   trimmed,
		pattern:   pattern,
		pubsub:    ps,
		cancel:    cancel,
		active:    true,
		messages:  make([]database.RedisPubSubMessage, 0, 64),
	}

	go session.consume(subCtx)
	return session, nil
}

func (s *redisPubSubSession) consume(ctx context.Context) {
	ch := s.pubsub.Channel()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.active = false
			s.mu.Unlock()
			return
		case msg, ok := <-ch:
			if !ok {
				s.mu.Lock()
				s.active = false
				s.mu.Unlock()
				return
			}
			s.mu.Lock()
			s.nextID++
			s.messages = append(s.messages, database.RedisPubSubMessage{
				ID:        s.nextID,
				Channel:   msg.Channel,
				Pattern:   msg.Pattern,
				Payload:   msg.Payload,
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
			})
			if len(s.messages) > maxPubSubBufferMessages {
				s.messages = s.messages[len(s.messages)-maxPubSubBufferMessages:]
			}
			s.mu.Unlock()
		}
	}
}

func (s *redisPubSubSession) Poll(afterID int64) database.RedisPubSubPollResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]database.RedisPubSubMessage, 0)
	for _, msg := range s.messages {
		if msg.ID > afterID {
			out = append(out, msg)
		}
	}
	return database.RedisPubSubPollResult{
		SessionID: s.sessionID,
		Active:    s.active,
		Channel:   s.channel,
		Pattern:   s.pattern,
		Messages:  out,
		LastID:    s.nextID,
		Error:     s.errMsg,
	}
}

func (s *redisPubSubSession) Close() error {
	s.mu.Lock()
	s.active = false
	s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	if s.pubsub != nil {
		return s.pubsub.Close()
	}
	return nil
}

func parseRedisInfoSections(raw string) map[string]map[string]string {
	sections := make(map[string]map[string]string)
	current := "general"
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "#")))
			if name != "" {
				current = name
			}
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		if sections[current] == nil {
			sections[current] = make(map[string]string)
		}
		sections[current][strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return sections
}

func parseKeyspaceStat(dbName string, raw string) database.RedisKeyspaceStat {
	stat := database.RedisKeyspaceStat{DB: dbName}
	for _, part := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "keys":
			stat.Keys = parseInt64(v)
		case "expires":
			stat.Expires = parseInt64(v)
		case "avg_ttl":
			stat.AvgTTL = parseInt64(v)
		}
	}
	return stat
}

func parseClientList(raw string) []database.RedisClientEntry {
	out := make([]database.RedisClientEntry, 0)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		entry := database.RedisClientEntry{}
		for _, field := range strings.Fields(trimmed) {
			k, v, ok := strings.Cut(field, "=")
			if !ok {
				continue
			}
			switch k {
			case "id":
				entry.ID = v
			case "addr":
				entry.Addr = v
			case "name":
				entry.Name = v
			case "db":
				entry.DB = v
			case "age":
				entry.AgeSeconds = parseInt64(v)
			case "idle":
				entry.IdleSeconds = parseInt64(v)
			case "flags":
				entry.Flags = v
			case "cmd":
				entry.Cmd = v
			}
		}
		if entry.ID != "" || entry.Addr != "" {
			out = append(out, entry)
		}
	}
	return out
}

func parseInt64(raw string) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseFloat64(raw string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return v
}
