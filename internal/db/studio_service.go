package db

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"rollingthunder/pkg/database"
	"rollingthunder/pkg/response"
)

func (s *Service) studioContext() (context.Context, context.CancelFunc) {
	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, activityTimeout)
}

// InspectRedisKey returns a complete type-aware view of a single Redis key.
func (s *Service) InspectRedisKey(
	connectionID string,
	schema string,
	key string,
) response.BaseResponse[database.RedisKeyDetail] {
	driver, release, err := s.driverFor(connectionID)
	if err != nil {
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	defer release()

	studio, ok := driver.(database.RedisStudioDriver)
	if !ok {
		return serviceErrorWithCode[database.RedisKeyDetail](
			http.StatusNotImplemented,
			errorCodeInvalidRequest,
			"Redis key inspector unavailable",
			"The selected connection does not use the Redis/Valkey driver.",
			"Switch to a Redis or Valkey connection to inspect typed keys.",
		)
	}

	ctx, cancel := s.studioContext()
	defer cancel()

	detail, err := studio.InspectKey(ctx, schema, key)
	if err != nil {
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	return response.BaseResponse[database.RedisKeyDetail]{Data: detail}
}

// CreateRedisKey creates a new Redis key of any supported data type.
func (s *Service) CreateRedisKey(
	connectionID string,
	schema string,
	req database.RedisCreateKeyRequest,
) response.BaseResponse[database.RedisKeyDetail] {
	driver, release, err := s.writeDriverFor(connectionID)
	if err != nil {
		if err == errConnectionReadOnly {
			return readOnlyConnectionError[database.RedisKeyDetail]()
		}
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	defer release()

	studio, ok := driver.(database.RedisStudioDriver)
	if !ok {
		return serviceError[database.RedisKeyDetail]("Selected connection is not a Redis/Valkey driver")
	}

	ctx, cancel := s.studioContext()
	defer cancel()

	detail, err := studio.CreateKey(ctx, schema, req)
	if err != nil {
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	return response.BaseResponse[database.RedisKeyDetail]{Data: detail}
}

// MutateRedisKey applies a structured write operation (HSET, HDEL, LPUSH, XADD, EXPIRE, RENAME, etc.).
func (s *Service) MutateRedisKey(
	connectionID string,
	schema string,
	req database.RedisMutateKeyRequest,
) response.BaseResponse[database.RedisKeyDetail] {
	driver, release, err := s.writeDriverFor(connectionID)
	if err != nil {
		if err == errConnectionReadOnly {
			return readOnlyConnectionError[database.RedisKeyDetail]()
		}
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	defer release()

	studio, ok := driver.(database.RedisStudioDriver)
	if !ok {
		return serviceError[database.RedisKeyDetail]("Selected connection is not a Redis/Valkey driver")
	}

	ctx, cancel := s.studioContext()
	defer cancel()

	detail, err := studio.MutateKey(ctx, schema, req)
	if err != nil {
		return serviceError[database.RedisKeyDetail](err.Error())
	}
	return response.BaseResponse[database.RedisKeyDetail]{Data: detail}
}

// PublishRedisMessage publishes a message to a Redis Pub/Sub channel.
func (s *Service) PublishRedisMessage(
	connectionID string,
	channel string,
	message string,
) response.BaseResponse[int64] {
	driver, release, err := s.writeDriverFor(connectionID)
	if err != nil {
		if err == errConnectionReadOnly {
			return readOnlyConnectionError[int64]()
		}
		return serviceError[int64](err.Error())
	}
	defer release()

	studio, ok := driver.(database.RedisStudioDriver)
	if !ok {
		return serviceError[int64]("Selected connection is not a Redis/Valkey driver")
	}

	ctx, cancel := s.studioContext()
	defer cancel()

	receivers, err := studio.PublishMessage(ctx, channel, message)
	if err != nil {
		return serviceError[int64](err.Error())
	}
	return response.BaseResponse[int64]{Data: receivers}
}

// StartRedisPubSub opens a live subscription session and returns its session ID.
func (s *Service) StartRedisPubSub(
	connectionID string,
	channel string,
	pattern bool,
) response.BaseResponse[string] {
	driver, release, err := s.driverFor(connectionID)
	if err != nil {
		return serviceError[string](err.Error())
	}
	defer release()

	studio, ok := driver.(database.RedisStudioDriver)
	if !ok {
		return serviceError[string]("Selected connection is not a Redis/Valkey driver")
	}

	sessionID := "pubsub-" + uuid.NewString()
	session, err := studio.StartPubSub(s.ctx, sessionID, channel, pattern)
	if err != nil {
		return serviceError[string](err.Error())
	}

	s.pubsubMu.Lock()
	if s.pubsubSessions == nil {
		s.pubsubSessions = make(map[string]database.PubSubSession)
	}
	s.pubsubSessions[sessionID] = session
	s.pubsubMu.Unlock()

	return response.BaseResponse[string]{Data: sessionID}
}

// PollRedisPubSub fetches newly received messages since afterID for an active subscription.
func (s *Service) PollRedisPubSub(
	sessionID string,
	afterID int64,
) response.BaseResponse[database.RedisPubSubPollResult] {
	s.pubsubMu.Lock()
	session := s.pubsubSessions[strings.TrimSpace(sessionID)]
	s.pubsubMu.Unlock()

	if session == nil {
		return response.BaseResponse[database.RedisPubSubPollResult]{
			Data: database.RedisPubSubPollResult{
				SessionID: sessionID,
				Active:    false,
				Messages:  []database.RedisPubSubMessage{},
			},
		}
	}
	return response.BaseResponse[database.RedisPubSubPollResult]{
		Data: session.Poll(afterID),
	}
}

// StopRedisPubSub terminates an active Pub/Sub session and releases its socket.
func (s *Service) StopRedisPubSub(sessionID string) response.BaseResponse[bool] {
	s.pubsubMu.Lock()
	trimmed := strings.TrimSpace(sessionID)
	session := s.pubsubSessions[trimmed]
	delete(s.pubsubSessions, trimmed)
	s.pubsubMu.Unlock()

	if session != nil {
		_ = session.Close()
	}
	return response.BaseResponse[bool]{Data: true}
}

// GetServerTelemetry returns a live server telemetry snapshot for any active database connection.
func (s *Service) GetServerTelemetry(
	connectionID string,
) response.BaseResponse[database.ServerTelemetry] {
	driver, release, err := s.driverFor(connectionID)
	if err != nil {
		return serviceError[database.ServerTelemetry](err.Error())
	}
	defer release()

	ctx, cancel := s.studioContext()
	defer cancel()

	// Dedicated telemetry driver (Redis/Valkey)
	if telemetryDriver, ok := driver.(database.ServerTelemetryDriver); ok {
		snapshot, err := telemetryDriver.GetServerTelemetry(ctx)
		if err != nil {
			return serviceError[database.ServerTelemetry](err.Error())
		}
		return response.BaseResponse[database.ServerTelemetry]{Data: snapshot}
	}

	// Generic live telemetry for PostgreSQL, MySQL, MariaDB, Oracle, SQL Server, SQLite, MongoDB, DynamoDB
	caps := driver.Capabilities()
	snapshot := database.ServerTelemetry{
		CapturedAt:   time.Now().UTC().Format(time.RFC3339),
		Engine:       caps.Engine,
		DisplayName:  caps.DisplayName,
		Keyspaces:    []database.RedisKeyspaceStat{},
		Slowlog:      []database.RedisSlowlogEntry{},
		Clients:      []database.RedisClientEntry{},
		InfoSections: map[string]map[string]string{},
		Metrics:      []database.TelemetryMetric{},
	}

	if healthDriver, ok := driver.(database.HealthDriver); ok {
		started := time.Now()
		if pingErr := healthDriver.Ping(ctx); pingErr == nil {
			snapshot.LatencyMs = math.Round((float64(time.Since(started).Microseconds())/1000.0)*100) / 100
		}
	}

	if info, infoErr := driver.GetDatabaseInfo(); infoErr == nil {
		if strings.TrimSpace(info.Version) != "" {
			snapshot.Version = info.Version
		}
		if strings.TrimSpace(info.Engine) != "" {
			snapshot.DisplayName = info.Engine
		}
	}

	if activityDriver, ok := driver.(database.ActivityDriver); ok {
		if activity, actErr := activityDriver.GetDatabaseActivity(ctx); actErr == nil && activity.Supported {
			var activeCount, waitingCount, idleCount int64
			for _, sess := range activity.Sessions {
				stateLower := strings.ToLower(strings.TrimSpace(sess.State))
				cmdLower := strings.ToLower(strings.TrimSpace(sess.Command))
				switch {
				case sess.Waiting:
					waitingCount++
				case stateLower == "idle" || stateLower == "sleep" || cmdLower == "sleep":
					idleCount++
				default:
					activeCount++
				}
			}
			snapshot.ActiveSessions = activeCount
			snapshot.WaitingSessions = waitingCount
			snapshot.IdleSessions = idleCount
			snapshot.TotalSessions = int64(len(activity.Sessions))
			snapshot.ConnectedClients = snapshot.TotalSessions
		}
	}

	snapshot.Metrics = append(snapshot.Metrics,
		database.TelemetryMetric{
			Label: "Engine",
			Value: snapshot.DisplayName,
			Hint:  snapshot.Version,
		},
		database.TelemetryMetric{
			Label: "Ping latency",
			Value: fmt.Sprintf("%.2f ms", snapshot.LatencyMs),
			Hint:  "Round-trip response time",
		},
		database.TelemetryMetric{
			Label: "Active sessions",
			Value: fmt.Sprintf("%d", snapshot.ActiveSessions),
			Hint:  fmt.Sprintf("%d total · %d waiting · %d idle", snapshot.TotalSessions, snapshot.WaitingSessions, snapshot.IdleSessions),
		},
	)

	return response.BaseResponse[database.ServerTelemetry]{Data: snapshot}
}
