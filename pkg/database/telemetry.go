package database

import "context"

// RedisHashEntry represents a single field/value pair in a Redis hash or stream entry.
type RedisHashEntry struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// RedisListEntry represents an indexed item in a Redis list.
type RedisListEntry struct {
	Index int64  `json:"index"`
	Value string `json:"value"`
}

// RedisZSetEntry represents a scored member in a Redis sorted set.
type RedisZSetEntry struct {
	Member string  `json:"member"`
	Score  float64 `json:"score"`
}

// RedisStreamEntry represents a single entry in a Redis stream.
type RedisStreamEntry struct {
	ID     string           `json:"id"`
	Fields []RedisHashEntry `json:"fields"`
}

// RedisStreamGroup represents a consumer group attached to a Redis stream.
type RedisStreamGroup struct {
	Name            string `json:"name"`
	Consumers       int64  `json:"consumers"`
	Pending         int64  `json:"pending"`
	LastDeliveredID string `json:"lastDeliveredId"`
}

// RedisKeyDetail contains complete type-aware inspection metadata and payload for a Redis key.
type RedisKeyDetail struct {
	Key           string             `json:"key"`
	Type          string             `json:"type"`
	TTLSeconds    int64              `json:"ttlSeconds"`
	MemoryBytes   int64              `json:"memoryBytes"`
	Encoding      string             `json:"encoding"`
	Length        int64              `json:"length"`
	StringValue   string             `json:"stringValue"`
	HashEntries   []RedisHashEntry   `json:"hashEntries"`
	ListEntries   []RedisListEntry   `json:"listEntries"`
	SetMembers    []string           `json:"setMembers"`
	ZSetEntries   []RedisZSetEntry   `json:"zsetEntries"`
	StreamEntries []RedisStreamEntry `json:"streamEntries"`
	StreamGroups  []RedisStreamGroup `json:"streamGroups"`
	Truncated     bool               `json:"truncated"`
}

// RedisCreateKeyRequest creates a new Redis key of any supported type.
type RedisCreateKeyRequest struct {
	Key          string           `json:"key"`
	Type         string           `json:"type"`
	TTLSeconds   int64            `json:"ttlSeconds"`
	StringValue  string           `json:"stringValue"`
	HashEntries  []RedisHashEntry `json:"hashEntries"`
	ListValues   []string         `json:"listValues"`
	SetMembers   []string         `json:"setMembers"`
	ZSetEntries  []RedisZSetEntry `json:"zsetEntries"`
	StreamFields []RedisHashEntry `json:"streamFields"`
}

// RedisMutateKeyRequest performs a structured, type-safe mutation on an existing Redis key.
type RedisMutateKeyRequest struct {
	Key          string           `json:"key"`
	Action       string           `json:"action"`
	NewKey       string           `json:"newKey"`
	TTLSeconds   int64            `json:"ttlSeconds"`
	Value        string           `json:"value"`
	Field        string           `json:"field"`
	Index        int64            `json:"index"`
	Score        float64          `json:"score"`
	StreamID     string           `json:"streamId"`
	StreamFields []RedisHashEntry `json:"streamFields"`
}

// RedisKeyspaceStat summarizes keys and expirations for a single logical Redis database.
type RedisKeyspaceStat struct {
	DB      string `json:"db"`
	Keys    int64  `json:"keys"`
	Expires int64  `json:"expires"`
	AvgTTL  int64  `json:"avgTtl"`
}

// RedisSlowlogEntry represents a single entry returned by SLOWLOG GET.
type RedisSlowlogEntry struct {
	ID             int64  `json:"id"`
	Timestamp      string `json:"timestamp"`
	DurationMicros int64  `json:"durationMicros"`
	Command        string `json:"command"`
	ClientAddr     string `json:"clientAddr"`
	ClientName     string `json:"clientName"`
}

// RedisClientEntry represents a single connected client parsed from CLIENT LIST.
type RedisClientEntry struct {
	ID          string `json:"id"`
	Addr        string `json:"addr"`
	Name        string `json:"name"`
	DB          string `json:"db"`
	AgeSeconds  int64  `json:"ageSeconds"`
	IdleSeconds int64  `json:"idleSeconds"`
	Flags       string `json:"flags"`
	Cmd         string `json:"cmd"`
}

// RedisPubSubMessage is a single received Pub/Sub event.
type RedisPubSubMessage struct {
	ID        int64  `json:"id"`
	Channel   string `json:"channel"`
	Pattern   string `json:"pattern"`
	Payload   string `json:"payload"`
	Timestamp string `json:"timestamp"`
}

// RedisPubSubPollResult returns newly received messages since afterID for a Pub/Sub session.
type RedisPubSubPollResult struct {
	SessionID string               `json:"sessionId"`
	Active    bool                 `json:"active"`
	Channel   string               `json:"channel"`
	Pattern   bool                 `json:"pattern"`
	Messages  []RedisPubSubMessage `json:"messages"`
	LastID    int64                `json:"lastId"`
	Error     string               `json:"error"`
}

// TelemetryMetric represents a labelled server KPI card for generic engines.
type TelemetryMetric struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Hint  string `json:"hint"`
}

// ServerTelemetry holds a single live point-in-time server monitoring sample.
type ServerTelemetry struct {
	CapturedAt       string                       `json:"capturedAt"`
	Engine           string                       `json:"engine"`
	DisplayName      string                       `json:"displayName"`
	Version          string                       `json:"version"`
	Role             string                       `json:"role"`
	UptimeSeconds    int64                        `json:"uptimeSeconds"`
	LatencyMs        float64                      `json:"latencyMs"`
	OpsPerSec        float64                      `json:"opsPerSec"`
	UsedMemoryBytes  int64                        `json:"usedMemoryBytes"`
	PeakMemoryBytes  int64                        `json:"peakMemoryBytes"`
	MaxMemoryBytes   int64                        `json:"maxMemoryBytes"`
	MemoryFragRatio  float64                      `json:"memoryFragRatio"`
	ConnectedClients int64                        `json:"connectedClients"`
	BlockedClients   int64                        `json:"blockedClients"`
	ActiveSessions   int64                        `json:"activeSessions"`
	WaitingSessions  int64                        `json:"waitingSessions"`
	IdleSessions     int64                        `json:"idleSessions"`
	TotalSessions    int64                        `json:"totalSessions"`
	HitRatePercent   float64                      `json:"hitRatePercent"`
	HasHitRate       bool                         `json:"hasHitRate"`
	KeyspaceHits     int64                        `json:"keyspaceHits"`
	KeyspaceMisses   int64                        `json:"keyspaceMisses"`
	EvictedKeys      int64                        `json:"evictedKeys"`
	ExpiredKeys      int64                        `json:"expiredKeys"`
	TotalKeys        int64                        `json:"totalKeys"`
	Keyspaces        []RedisKeyspaceStat          `json:"keyspaces"`
	Slowlog          []RedisSlowlogEntry          `json:"slowlog"`
	Clients          []RedisClientEntry           `json:"clients"`
	InfoSections     map[string]map[string]string `json:"infoSections"`
	Metrics          []TelemetryMetric            `json:"metrics"`
}

// PubSubSession is a live subscription handle managed by the service layer.
type PubSubSession interface {
	Poll(afterID int64) RedisPubSubPollResult
	Close() error
}

// RedisStudioDriver provides advanced Redis/Valkey key inspection, typed editing, and Pub/Sub.
type RedisStudioDriver interface {
	InspectKey(ctx context.Context, schema string, key string) (RedisKeyDetail, error)
	CreateKey(ctx context.Context, schema string, req RedisCreateKeyRequest) (RedisKeyDetail, error)
	MutateKey(ctx context.Context, schema string, req RedisMutateKeyRequest) (RedisKeyDetail, error)
	PublishMessage(ctx context.Context, channel string, message string) (int64, error)
	StartPubSub(ctx context.Context, sessionID string, channel string, pattern bool) (PubSubSession, error)
}

// ServerTelemetryDriver exposes live server monitoring snapshots.
type ServerTelemetryDriver interface {
	GetServerTelemetry(ctx context.Context) (ServerTelemetry, error)
}
