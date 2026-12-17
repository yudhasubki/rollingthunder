package redis

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"rollingthunder/pkg/database"
)

const (
	defaultMaxScanKeys = 5000
	defaultScanBatch   = 1000
	defaultMaxPrefixes = 60
	defaultDBCount     = 16
	defaultTimeout     = 15 * time.Second
)

type Config struct {
	Host          string
	Port          string
	User          string
	Password      string
	Db            string
	SSLMode       string
	SSLRootCert   string
	SSLCert       string
	SSLKey        string
	TLSServerName string
}

type Redis struct {
	opCtx    context.Context
	opCancel context.CancelFunc
	config   Config
	mu       sync.RWMutex
	clients  map[int]*goredis.Client
	baseDB   int
	closed   bool
}

func NewRedis(_ context.Context, config Config) *Redis {
	// Service.Connect passes a short-lived connect-attempt context that is
	// canceled as soon as Connect returns. Bind post-connect operations to a
	// dedicated lifecycle context canceled only when Close is called.
	opCtx, opCancel := context.WithCancel(context.Background())
	return &Redis{
		opCtx:    opCtx,
		opCancel: opCancel,
		config:   config,
		clients:  make(map[int]*goredis.Client),
		baseDB:   parseDBIndex(config.Db),
	}
}

func parseDBIndex(raw string) int {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	trimmed = strings.TrimPrefix(trimmed, "db")
	if trimmed == "" {
		return 0
	}
	index, err := strconv.Atoi(trimmed)
	if err != nil || index < 0 {
		return 0
	}
	return index
}

func formatDBSchema(index int) string {
	return fmt.Sprintf("db%d", index)
}

func (r *Redis) buildTLSConfig() (*tls.Config, error) {
	mode := strings.ToLower(strings.TrimSpace(r.config.SSLMode))
	if mode == "" || mode == "disable" {
		return nil, nil
	}

	serverName := strings.TrimSpace(r.config.TLSServerName)
	if serverName == "" {
		serverName = strings.TrimSpace(r.config.Host)
	}

	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: serverName,
	}

	switch mode {
	case "require":
		tlsConfig.InsecureSkipVerify = true
	case "verify-ca":
		tlsConfig.InsecureSkipVerify = true
		tlsConfig.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyCAChain(rawCerts, tlsConfig.RootCAs)
		}
	case "verify-full":
		tlsConfig.InsecureSkipVerify = false
	default:
		return nil, fmt.Errorf("unsupported TLS mode %q for Redis", mode)
	}

	if rootPath := strings.TrimSpace(r.config.SSLRootCert); rootPath != "" {
		pemBytes, err := os.ReadFile(rootPath)
		if err != nil {
			return nil, fmt.Errorf("read Redis CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("parse Redis CA certificate %q", rootPath)
		}
		tlsConfig.RootCAs = pool
	}

	certPath := strings.TrimSpace(r.config.SSLCert)
	keyPath := strings.TrimSpace(r.config.SSLKey)
	if certPath != "" || keyPath != "" {
		if certPath == "" || keyPath == "" {
			return nil, fmt.Errorf("both client certificate and private key are required for Redis mTLS")
		}
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, fmt.Errorf("load Redis client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	return tlsConfig, nil
}

func verifyCAChain(rawCerts [][]byte, roots *x509.CertPool) error {
	if len(rawCerts) == 0 {
		return errors.New("server presented no TLS certificate")
	}
	certs := make([]*x509.Certificate, len(rawCerts))
	for i, raw := range rawCerts {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return fmt.Errorf("parse peer certificate: %w", err)
		}
		certs[i] = cert
	}
	intermediates := x509.NewCertPool()
	for _, cert := range certs[1:] {
		intermediates.AddCert(cert)
	}
	_, err := certs[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
	})
	return err
}

func (r *Redis) optionsForDB(dbIndex int) (*goredis.Options, error) {
	host := strings.TrimSpace(r.config.Host)
	if host == "" {
		host = database.DefaultHost
	}
	port := strings.TrimSpace(r.config.Port)
	if port == "" {
		port = database.DefaultRedisPort
	}
	tlsConfig, err := r.buildTLSConfig()
	if err != nil {
		return nil, err
	}
	return &goredis.Options{
		Addr:         net.JoinHostPort(host, port),
		Username:     strings.TrimSpace(r.config.User),
		Password:     r.config.Password,
		DB:           dbIndex,
		TLSConfig:    tlsConfig,
		DialTimeout:  defaultTimeout,
		ReadTimeout:  defaultTimeout,
		WriteTimeout: defaultTimeout,
	}, nil
}

func (r *Redis) clientForSchema(schema string) (*goredis.Client, int, error) {
	dbIndex := r.baseDB
	if strings.TrimSpace(schema) != "" {
		dbIndex = parseDBIndex(schema)
	}

	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return nil, dbIndex, errors.New("Redis connection is closed")
	}
	if existing, ok := r.clients[dbIndex]; ok {
		r.mu.RUnlock()
		return existing, dbIndex, nil
	}
	r.mu.RUnlock()

	opts, err := r.optionsForDB(dbIndex)
	if err != nil {
		return nil, dbIndex, err
	}
	client := goredis.NewClient(opts)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		_ = client.Close()
		return nil, dbIndex, errors.New("Redis connection is closed")
	}
	if existing, ok := r.clients[dbIndex]; ok {
		_ = client.Close()
		return existing, dbIndex, nil
	}
	r.clients[dbIndex] = client
	return client, dbIndex, nil
}

func (r *Redis) Connect(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return err
	}
	if err := client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping Redis server: %w", err)
	}
	return nil
}

func (r *Redis) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = r.baseContext()
	}
	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return err
	}
	return client.Ping(ctx).Err()
}

func (r *Redis) Close() error {
	r.mu.Lock()
	r.closed = true
	cancel := r.opCancel
	clients := r.clients
	r.clients = make(map[int]*goredis.Client)
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	var firstErr error
	for _, client := range clients {
		if err := client.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (r *Redis) Capabilities() database.Capabilities {
	return database.Capabilities{
		Engine:      database.DriverRedis,
		DisplayName: "Redis",
		Dialect: database.Dialect{
			Name:                 "redis",
			IdentifierOpen:       `"`,
			IdentifierClose:      `"`,
			PlaceholderStyle:     database.PlaceholderQuestion,
			PaginationStyle:      database.PaginationLimitOffset,
			SupportsNullOrdering: false,
		},
		Schemas:        true,
		Databases:      true,
		Tables:         true,
		SSHConnections: true,
	}
}

func (r *Redis) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (r *Redis) Placeholder(_ int) string {
	return "?"
}

func (r *Redis) PaginationClause(limit, offset int) (string, error) {
	if limit < 0 || offset < 0 {
		return "", fmt.Errorf("invalid pagination limit=%d offset=%d", limit, offset)
	}
	return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset), nil
}

func (r *Redis) GetSchemas() ([]string, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return nil, err
	}

	dbCount := defaultDBCount
	if values, cfgErr := client.ConfigGet(ctx, "databases").Result(); cfgErr == nil {
		if raw, ok := values["databases"]; ok {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(raw)); convErr == nil && parsed > 0 && parsed <= 64 {
				dbCount = parsed
			}
		}
	}
	if r.baseDB >= dbCount {
		dbCount = r.baseDB + 1
	}

	keyspaceActive := make(map[int]bool)
	if ksText, ksErr := client.Info(ctx, "keyspace").Result(); ksErr == nil {
		for _, line := range strings.Split(ksText, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "db") {
				if idxStr, _, found := strings.Cut(strings.TrimPrefix(line, "db"), ":"); found {
					if idx, convErr := strconv.Atoi(idxStr); convErr == nil && idx >= 0 {
						keyspaceActive[idx] = true
						if idx >= dbCount {
							dbCount = idx + 1
						}
					}
				}
			}
		}
	}

	schemas := make([]string, 0, dbCount)
	schemas = append(schemas, formatDBSchema(r.baseDB))
	for i := 0; i < dbCount; i++ {
		if i == r.baseDB || !keyspaceActive[i] {
			continue
		}
		schemas = append(schemas, formatDBSchema(i))
	}
	for i := 0; i < dbCount; i++ {
		if i == r.baseDB || keyspaceActive[i] {
			continue
		}
		schemas = append(schemas, formatDBSchema(i))
	}
	return schemas, nil
}

func (r *Redis) scanKeys(ctx context.Context, client *goredis.Client, pattern string, maxKeys int) ([]string, error) {
	if strings.TrimSpace(pattern) == "" {
		pattern = "*"
	}
	if maxKeys <= 0 {
		maxKeys = defaultMaxScanKeys
	}
	keys := make([]string, 0, 128)
	seen := make(map[string]struct{})
	var cursor uint64
	for {
		batch, nextCursor, err := client.Scan(ctx, cursor, pattern, defaultScanBatch).Result()
		if err != nil {
			return nil, err
		}
		for _, key := range batch {
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
			if len(keys) >= maxKeys {
				sort.Strings(keys)
				return keys, nil
			}
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func collectionPattern(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || strings.EqualFold(trimmed, "keys") || trimmed == "*" {
		return "*"
	}
	if strings.ContainsAny(trimmed, "*?[]") {
		return trimmed
	}
	return trimmed + ":*"
}

type prefixBucket struct {
	pattern string
	count   int
}

func groupKeyPrefixes(keys []string) []prefixBucket {
	counts := make(map[string]int)
	for _, key := range keys {
		if sep := strings.IndexByte(key, ':'); sep > 0 {
			counts[key[:sep]+":*"]++
		}
	}
	// Fallback for underscore-delimited namespaces (e.g. laravel_database_*).
	if len(counts) == 0 && len(keys) >= 2 {
		underCounts := make(map[string]int)
		for _, key := range keys {
			parts := strings.Split(key, "_")
			if len(parts) >= 3 && parts[0] != "" && parts[1] != "" {
				underCounts[parts[0]+"_"+parts[1]+"_*"]++
			} else if len(parts) == 2 && parts[0] != "" {
				underCounts[parts[0]+"_*"]++
			}
		}
		for prefix, count := range underCounts {
			if count >= 2 {
				counts[prefix] = count
			}
		}
	}

	buckets := make([]prefixBucket, 0, len(counts))
	for pattern, count := range counts {
		buckets = append(buckets, prefixBucket{pattern: pattern, count: count})
	}
	sort.Slice(buckets, func(i, j int) bool {
		if buckets[i].count != buckets[j].count {
			return buckets[i].count > buckets[j].count
		}
		return buckets[i].pattern < buckets[j].pattern
	})
	if len(buckets) > defaultMaxPrefixes {
		buckets = buckets[:defaultMaxPrefixes]
	}
	return buckets
}

func formatRedisCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func (r *Redis) GetCollections(schema ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	targetSchema := ""
	if len(schema) > 0 {
		targetSchema = schema[0]
	}
	client, _, err := r.clientForSchema(targetSchema)
	if err != nil {
		return nil, err
	}

	keys, err := r.scanKeys(ctx, client, "*", defaultMaxScanKeys)
	if err != nil {
		return nil, err
	}

	buckets := groupKeyPrefixes(keys)
	collections := make([]string, 0, 1+len(buckets))
	collections = append(collections, "keys")
	for _, bucket := range buckets {
		collections = append(collections, bucket.pattern)
	}
	return collections, nil
}

func (r *Redis) ListObjects(
	ctx context.Context,
	filter database.ObjectFilter,
) ([]database.DatabaseObject, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	client, dbIndex, err := r.clientForSchema(filter.Schema)
	if err != nil {
		return nil, err
	}
	schemaName := formatDBSchema(dbIndex)

	totalKeys, dbSizeErr := client.DBSize(opCtx).Result()
	keys, err := r.scanKeys(opCtx, client, "*", defaultMaxScanKeys)
	if err != nil {
		return nil, err
	}
	if dbSizeErr != nil {
		totalKeys = int64(len(keys))
	}

	allDesc := fmt.Sprintf("%s keys", formatRedisCount(totalKeys))
	if totalKeys == 1 {
		allDesc = "1 key"
	}

	search := strings.ToLower(strings.TrimSpace(filter.Search))
	objects := make([]database.DatabaseObject, 0, 1+defaultMaxPrefixes)
	if search == "" || strings.Contains("all keys", search) || strings.Contains("keys", search) {
		objects = append(objects, database.DatabaseObject{
			Reference: database.ObjectReference{
				Kind:   database.ObjectKindTable,
				Schema: schemaName,
				Name:   "keys",
			},
			DisplayName: "All keys",
			Description: allDesc,
			CanOpenData: true,
			CanManage:   true,
		})
	}

	for _, bucket := range groupKeyPrefixes(keys) {
		if search != "" && !strings.Contains(strings.ToLower(bucket.pattern), search) {
			continue
		}
		desc := fmt.Sprintf("%s keys", formatRedisCount(int64(bucket.count)))
		if bucket.count == 1 {
			desc = "1 key"
		}
		if totalKeys > int64(len(keys)) {
			desc = fmt.Sprintf("~%s sampled", formatRedisCount(int64(bucket.count)))
		}
		objects = append(objects, database.DatabaseObject{
			Reference: database.ObjectReference{
				Kind:   database.ObjectKindTable,
				Schema: schemaName,
				Name:   bucket.pattern,
			},
			DisplayName: bucket.pattern,
			Description: desc,
			CanOpenData: true,
			CanManage:   true,
		})
	}
	return objects, nil
}

func (r *Redis) GetObjectDetail(
	_ context.Context,
	reference database.ObjectReference,
) (database.ObjectDetail, error) {
	table := database.Table{Schema: reference.Schema, Name: reference.Name}
	ddl, _ := r.GetTableDDL(table)
	return database.ObjectDetail{
		Object: database.DatabaseObject{
			Reference:   reference,
			DisplayName: reference.Name,
			CanOpenData: true,
			CanManage:   true,
		},
		Definition: ddl,
		Columns:    redisKeyStructures(),
	}, nil
}

func redisKeyStructures() database.Structures {
	return database.Structures{
		{
			Name:       "key",
			DataType:   "string",
			NativeType: "key",
			Nullable:   false,
			IsPrimary:  true,
		},
		{
			Name:       "type",
			DataType:   "string",
			NativeType: "type",
			Nullable:   false,
		},
		{
			Name:       "ttl",
			DataType:   "bigint",
			NativeType: "seconds",
			Nullable:   false,
		},
		{
			Name:       "size",
			DataType:   "bigint",
			NativeType: "count",
			Nullable:   false,
		},
		{
			Name:       "value",
			DataType:   "text",
			NativeType: "value",
			Nullable:   true,
		},
	}
}

func (r *Redis) GetCollectionStructures(_ database.Table) (database.Structures, error) {
	return redisKeyStructures(), nil
}

func (r *Redis) GetIndices(_ database.Table) (database.Indices, error) {
	return database.Indices{}, nil
}

func (r *Redis) GetDatabaseInfo() (database.Info, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, dbIndex, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return database.Info{}, err
	}

	engine := "Redis"
	version := "Redis"
	if infoText, infoErr := client.Info(ctx, "server").Result(); infoErr == nil {
		var redisVersion, valkeyVersion string
		for _, line := range strings.Split(infoText, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "valkey_version:") {
				valkeyVersion = strings.TrimSpace(strings.TrimPrefix(line, "valkey_version:"))
			} else if strings.HasPrefix(line, "redis_version:") {
				redisVersion = strings.TrimSpace(strings.TrimPrefix(line, "redis_version:"))
			}
		}
		if valkeyVersion != "" {
			engine = "Valkey"
			version = valkeyVersion
		} else if redisVersion != "" {
			version = redisVersion
		}
	}

	return database.Info{
		Engine:   engine,
		Version:  version,
		Database: formatDBSchema(dbIndex),
	}, nil
}

func (r *Redis) CountCollectionData(table database.Table) (int, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return 0, err
	}

	pattern := collectionPattern(table.Name)
	if pattern == "*" && len(table.Filters) == 0 {
		if count, dbSizeErr := client.DBSize(ctx).Result(); dbSizeErr == nil {
			return int(count), nil
		}
	}

	rows, err := r.fetchFilteredRows(ctx, client, table)
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

func (r *Redis) GetCollectionData(table database.Table) (database.Structures, []map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return nil, nil, err
	}

	structures := redisKeyStructures()
	rows, err := r.fetchFilteredRows(ctx, client, table)
	if err != nil {
		return nil, nil, err
	}

	sortRedisRows(rows, table.Sorts)

	offset := table.Offset
	if offset < 0 {
		offset = 0
	}
	limit := table.Limit
	if limit <= 0 {
		limit = 100
	}
	if offset >= len(rows) {
		return structures, []map[string]interface{}{}, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	pageRows := rows[offset:end]

	// Hydrate values only for keys that still need them (when not already fetched for value filtering).
	if err := r.hydrateRowValues(ctx, client, pageRows); err != nil {
		return nil, nil, err
	}

	return structures, pageRows, nil
}

func (r *Redis) fetchFilteredRows(
	ctx context.Context,
	client *goredis.Client,
	table database.Table,
) ([]map[string]interface{}, error) {
	pattern := collectionPattern(table.Name)
	keys, err := r.scanKeys(ctx, client, pattern, defaultMaxScanKeys)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return []map[string]interface{}{}, nil
	}

	needsMetadata := len(table.Filters) > 0 || hasNonKeySort(table.Sorts)
	needsValueFilter := false
	for _, filter := range table.Filters {
		if strings.EqualFold(filter.Column, "value") {
			needsValueFilter = true
			break
		}
	}

	// Fast path: filter key-only before pipelining metadata if there are key filters.
	keyFiltered := make([]string, 0, len(keys))
	for _, key := range keys {
		if matchesKeyFilters(key, table.Filters) {
			keyFiltered = append(keyFiltered, key)
		}
	}
	if len(keyFiltered) == 0 {
		return []map[string]interface{}{}, nil
	}

	// If no non-key filters and no non-key sorts, build lightweight rows first so pagination only hydrates the visible page.
	if !needsMetadata {
		rows := make([]map[string]interface{}, 0, len(keyFiltered))
		for _, key := range keyFiltered {
			rows = append(rows, map[string]interface{}{
				"key": key,
			})
		}
		return rows, nil
	}

	rows := make([]map[string]interface{}, 0, len(keyFiltered))
	for _, key := range keyFiltered {
		rows = append(rows, map[string]interface{}{
			"key": key,
		})
	}

	if err := r.hydrateRowMetadata(ctx, client, rows); err != nil {
		return nil, err
	}
	if needsValueFilter {
		if err := r.hydrateRowValues(ctx, client, rows); err != nil {
			return nil, err
		}
	}

	matched := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		if matchesAllFilters(row, table.Filters) {
			matched = append(matched, row)
		}
	}
	return matched, nil
}

func hasNonKeySort(sorts []database.Sort) bool {
	for _, s := range sorts {
		if !strings.EqualFold(s.Column, "key") {
			return true
		}
	}
	return false
}

func (r *Redis) hydrateRowMetadata(
	ctx context.Context,
	client *goredis.Client,
	rows []map[string]interface{},
) error {
	if len(rows) == 0 {
		return nil
	}
	pipe := client.Pipeline()
	typeCmds := make([]*goredis.StatusCmd, len(rows))
	ttlCmds := make([]*goredis.DurationCmd, len(rows))
	for i, row := range rows {
		key := fmt.Sprint(row["key"])
		typeCmds[i] = pipe.Type(ctx, key)
		ttlCmds[i] = pipe.TTL(ctx, key)
	}
	_, _ = pipe.Exec(ctx)

	for i, row := range rows {
		keyType := "string"
		if t, err := typeCmds[i].Result(); err == nil && t != "" {
			keyType = t
		}
		var ttlSeconds int64 = -1
		if dur, err := ttlCmds[i].Result(); err == nil {
			switch dur {
			case -1:
				ttlSeconds = -1
			case -2:
				ttlSeconds = -2
			default:
				ttlSeconds = int64(dur.Seconds())
			}
		}
		row["type"] = keyType
		row["ttl"] = ttlSeconds
		if _, ok := row["size"]; !ok {
			row["size"] = int64(0)
		}
	}
	return nil
}

func (r *Redis) hydrateRowValues(
	ctx context.Context,
	client *goredis.Client,
	rows []map[string]interface{},
) error {
	if len(rows) == 0 {
		return nil
	}

	// Ensure type and ttl are populated first.
	missingMeta := false
	for _, row := range rows {
		if _, ok := row["type"]; !ok {
			missingMeta = true
			break
		}
	}
	if missingMeta {
		if err := r.hydrateRowMetadata(ctx, client, rows); err != nil {
			return err
		}
	}

	pipe := client.Pipeline()
	type valueRead struct {
		kind    string
		strCmd  *goredis.StringCmd
		hashCmd *goredis.MapStringStringCmd
		listCmd *goredis.StringSliceCmd
		setCmd  *goredis.StringSliceCmd
		zsetCmd *goredis.ZSliceCmd
		lenCmd  *goredis.IntCmd
	}
	reads := make([]valueRead, len(rows))
	for i, row := range rows {
		if _, already := row["value"]; already {
			continue
		}
		key := fmt.Sprint(row["key"])
		kind := strings.ToLower(fmt.Sprint(row["type"]))
		read := valueRead{kind: kind}
		switch kind {
		case "string":
			read.strCmd = pipe.Get(ctx, key)
			read.lenCmd = pipe.StrLen(ctx, key)
		case "hash":
			read.hashCmd = pipe.HGetAll(ctx, key)
			read.lenCmd = pipe.HLen(ctx, key)
		case "list":
			read.listCmd = pipe.LRange(ctx, key, 0, 199)
			read.lenCmd = pipe.LLen(ctx, key)
		case "set":
			read.setCmd = pipe.SMembers(ctx, key)
			read.lenCmd = pipe.SCard(ctx, key)
		case "zset":
			read.zsetCmd = pipe.ZRangeWithScores(ctx, key, 0, 199)
			read.lenCmd = pipe.ZCard(ctx, key)
		case "stream":
			read.lenCmd = pipe.XLen(ctx, key)
		default:
			read.strCmd = pipe.Get(ctx, key)
		}
		reads[i] = read
	}
	_, _ = pipe.Exec(ctx)

	for i, row := range rows {
		if _, already := row["value"]; already {
			continue
		}
		read := reads[i]
		if read.lenCmd != nil {
			if n, err := read.lenCmd.Result(); err == nil {
				row["size"] = n
			}
		}
		switch read.kind {
		case "string":
			if read.strCmd != nil {
				if val, err := read.strCmd.Result(); err == nil {
					row["value"] = val
					if row["size"] == int64(0) {
						row["size"] = int64(len(val))
					}
				} else {
					row["value"] = nil
				}
			}
		case "hash":
			if read.hashCmd != nil {
				if m, err := read.hashCmd.Result(); err == nil {
					encoded, _ := json.Marshal(m)
					row["value"] = string(encoded)
				}
			}
		case "list":
			if read.listCmd != nil {
				if items, err := read.listCmd.Result(); err == nil {
					encoded, _ := json.Marshal(items)
					row["value"] = string(encoded)
				}
			}
		case "set":
			if read.setCmd != nil {
				if items, err := read.setCmd.Result(); err == nil {
					sort.Strings(items)
					encoded, _ := json.Marshal(items)
					row["value"] = string(encoded)
				}
			}
		case "zset":
			if read.zsetCmd != nil {
				if items, err := read.zsetCmd.Result(); err == nil {
					pairs := make([]map[string]interface{}, 0, len(items))
					for _, item := range items {
						pairs = append(pairs, map[string]interface{}{
							"member": item.Member,
							"score":  item.Score,
						})
					}
					encoded, _ := json.Marshal(pairs)
					row["value"] = string(encoded)
				}
			}
		case "stream":
			row["value"] = fmt.Sprintf("<stream: %v entries>", row["size"])
		default:
			if read.strCmd != nil {
				if val, err := read.strCmd.Result(); err == nil {
					row["value"] = val
				} else {
					row["value"] = nil
				}
			}
		}
	}
	return nil
}

func matchesKeyFilters(key string, filters []database.Filter) bool {
	for _, filter := range filters {
		if !strings.EqualFold(filter.Column, "key") {
			continue
		}
		if !matchesFilterValue(key, filter) {
			return false
		}
	}
	return true
}

func matchesAllFilters(row map[string]interface{}, filters []database.Filter) bool {
	for _, filter := range filters {
		col := strings.ToLower(strings.TrimSpace(filter.Column))
		val := row[col]
		if !matchesFilterValue(val, filter) {
			return false
		}
	}
	return true
}

func matchesFilterValue(actual interface{}, filter database.Filter) bool {
	switch filter.Operator {
	case database.FilterIsNull:
		return actual == nil
	case database.FilterIsNotNull:
		return actual != nil
	}
	if actual == nil {
		return false
	}
	actualStr := fmt.Sprint(actual)
	targetStr := fmt.Sprint(filter.Value)

	switch filter.Operator {
	case database.FilterEqual:
		return actualStr == targetStr
	case database.FilterNotEqual:
		return actualStr != targetStr
	case database.FilterContains:
		return strings.Contains(strings.ToLower(actualStr), strings.ToLower(targetStr))
	case database.FilterGreaterThan, database.FilterLessThan, database.FilterGreaterEqual, database.FilterLessEqual:
		left, errL := strconv.ParseFloat(actualStr, 64)
		right, errR := strconv.ParseFloat(targetStr, 64)
		if errL == nil && errR == nil {
			switch filter.Operator {
			case database.FilterGreaterThan:
				return left > right
			case database.FilterLessThan:
				return left < right
			case database.FilterGreaterEqual:
				return left >= right
			case database.FilterLessEqual:
				return left <= right
			}
		}
		switch filter.Operator {
		case database.FilterGreaterThan:
			return actualStr > targetStr
		case database.FilterLessThan:
			return actualStr < targetStr
		case database.FilterGreaterEqual:
			return actualStr >= targetStr
		case database.FilterLessEqual:
			return actualStr <= targetStr
		}
	}
	return true
}

func sortRedisRows(rows []map[string]interface{}, sorts []database.Sort) {
	if len(sorts) == 0 || len(rows) <= 1 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, s := range sorts {
			col := strings.ToLower(strings.TrimSpace(s.Column))
			a, b := rows[i][col], rows[j][col]
			cmp := compareValues(a, b)
			if cmp == 0 {
				continue
			}
			if s.Direction == database.SortDescending {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
}

func compareValues(a, b interface{}) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	af, errA := strconv.ParseFloat(fmt.Sprint(a), 64)
	bf, errB := strconv.ParseFloat(fmt.Sprint(b), 64)
	if errA == nil && errB == nil {
		if af < bf {
			return -1
		}
		if af > bf {
			return 1
		}
		return 0
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func (r *Redis) InsertRow(table database.Table, data map[string]interface{}) error {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return err
	}

	key := strings.TrimSpace(fmt.Sprint(data["key"]))
	if key == "" || data["key"] == nil {
		return fmt.Errorf("Redis key name is required")
	}

	kind := "string"
	if rawType, ok := data["type"]; ok && rawType != nil && strings.TrimSpace(fmt.Sprint(rawType)) != "" {
		kind = strings.ToLower(strings.TrimSpace(fmt.Sprint(rawType)))
	}
	var valueStr string
	if rawVal, ok := data["value"]; ok && rawVal != nil {
		valueStr = fmt.Sprint(rawVal)
	}
	var ttlSeconds int64 = -1
	if rawTTL, ok := data["ttl"]; ok && rawTTL != nil && strings.TrimSpace(fmt.Sprint(rawTTL)) != "" {
		if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(rawTTL)), 10, 64); parseErr == nil {
			ttlSeconds = parsed
		}
	}

	return r.writeKey(ctx, client, key, kind, valueStr, ttlSeconds)
}

func (r *Redis) UpdateRow(table database.Table, data map[string]interface{}, primaryKey string) error {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return err
	}

	pkCol := primaryKey
	if pkCol == "" {
		pkCol = "key"
	}
	rawKey, ok := data[pkCol]
	if !ok || rawKey == nil || strings.TrimSpace(fmt.Sprint(rawKey)) == "" {
		return fmt.Errorf("Redis key is required for update")
	}
	key := fmt.Sprint(rawKey)

	kind := ""
	if rawType, ok := data["type"]; ok && rawType != nil {
		kind = strings.ToLower(strings.TrimSpace(fmt.Sprint(rawType)))
	}
	if kind == "" {
		if detected, detectErr := client.Type(ctx, key).Result(); detectErr == nil && detected != "" && detected != "none" {
			kind = detected
		} else {
			kind = "string"
		}
	}

	ttlSeconds := int64(-999)
	if rawTTL, hasTTL := data["ttl"]; hasTTL && rawTTL != nil && strings.TrimSpace(fmt.Sprint(rawTTL)) != "" {
		if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(rawTTL)), 10, 64); parseErr == nil {
			ttlSeconds = parsed
		}
	} else {
		// Preserve existing TTL when only value changed.
		if existingTTL, ttlErr := client.TTL(ctx, key).Result(); ttlErr == nil && existingTTL > 0 {
			ttlSeconds = int64(existingTTL.Seconds())
		}
	}

	if rawVal, hasVal := data["value"]; hasVal {
		valStr := ""
		if rawVal != nil {
			valStr = fmt.Sprint(rawVal)
		}
		if err := r.writeKey(ctx, client, key, kind, valStr, ttlSeconds); err != nil {
			return err
		}
		return nil
	}

	if ttlSeconds == -1 {
		return client.Persist(ctx, key).Err()
	}
	if ttlSeconds > 0 {
		return client.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second).Err()
	}
	return nil
}

func (r *Redis) writeKey(
	ctx context.Context,
	client *goredis.Client,
	key string,
	kind string,
	value string,
	ttlSeconds int64,
) error {
	switch kind {
	case "", "string":
		var expiration time.Duration
		if ttlSeconds > 0 {
			expiration = time.Duration(ttlSeconds) * time.Second
		}
		return client.Set(ctx, key, value, expiration).Err()
	case "hash":
		var fields map[string]interface{}
		if err := json.Unmarshal([]byte(value), &fields); err != nil {
			return fmt.Errorf("hash value must be a JSON object: %w", err)
		}
		pipe := client.TxPipeline()
		pipe.Del(ctx, key)
		if len(fields) > 0 {
			args := make([]interface{}, 0, len(fields)*2)
			for field, fieldVal := range fields {
				args = append(args, field, fmt.Sprint(fieldVal))
			}
			pipe.HSet(ctx, key, args...)
		}
		if ttlSeconds > 0 {
			pipe.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second)
		}
		_, err := pipe.Exec(ctx)
		return err
	case "list":
		var items []interface{}
		if err := json.Unmarshal([]byte(value), &items); err != nil {
			return fmt.Errorf("list value must be a JSON array: %w", err)
		}
		pipe := client.TxPipeline()
		pipe.Del(ctx, key)
		if len(items) > 0 {
			pipe.RPush(ctx, key, items...)
		}
		if ttlSeconds > 0 {
			pipe.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second)
		}
		_, err := pipe.Exec(ctx)
		return err
	case "set":
		var items []interface{}
		if err := json.Unmarshal([]byte(value), &items); err != nil {
			return fmt.Errorf("set value must be a JSON array: %w", err)
		}
		pipe := client.TxPipeline()
		pipe.Del(ctx, key)
		if len(items) > 0 {
			pipe.SAdd(ctx, key, items...)
		}
		if ttlSeconds > 0 {
			pipe.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second)
		}
		_, err := pipe.Exec(ctx)
		return err
	case "zset":
		var items []struct {
			Member interface{} `json:"member"`
			Score  float64     `json:"score"`
		}
		if err := json.Unmarshal([]byte(value), &items); err != nil {
			return fmt.Errorf("zset value must be a JSON array of {member, score}: %w", err)
		}
		pipe := client.TxPipeline()
		pipe.Del(ctx, key)
		if len(items) > 0 {
			members := make([]goredis.Z, 0, len(items))
			for _, item := range items {
				members = append(members, goredis.Z{Member: item.Member, Score: item.Score})
			}
			pipe.ZAdd(ctx, key, members...)
		}
		if ttlSeconds > 0 {
			pipe.Expire(ctx, key, time.Duration(ttlSeconds)*time.Second)
		}
		_, err := pipe.Exec(ctx)
		return err
	default:
		return fmt.Errorf("unsupported Redis key type %q for editing", kind)
	}
}

func (r *Redis) DeleteRow(table database.Table, _ string, primaryValue interface{}) error {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return err
	}
	if primaryValue == nil {
		return fmt.Errorf("Redis key is required for delete")
	}
	return client.Del(ctx, fmt.Sprint(primaryValue)).Err()
}

// SplitCommands splits a Redis command script into individual command lines,
// skipping blank lines and comments starting with # or --.
func SplitCommands(input string) []string {
	lines := strings.Split(input, "\n")
	commands := make([]string, 0, len(lines))
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "--") {
			continue
		}
		commands = append(commands, trimmed)
	}
	return commands
}

// ParseCommandLine tokenizes a single Redis CLI command line with support for
// single and double quoted arguments and backslash escapes.
func ParseCommandLine(line string) ([]string, error) {
	var args []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hasToken := false

	for _, r := range line {
		if escaped {
			current.WriteRune(r)
			escaped = false
			hasToken = true
			continue
		}
		if r == '\\' && !inSingle {
			escaped = true
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			hasToken = true
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			hasToken = true
			continue
		}
		if !inSingle && !inDouble && (r == ' ' || r == '\t' || r == '\r') {
			if hasToken {
				args = append(args, current.String())
				current.Reset()
				hasToken = false
			}
			continue
		}
		current.WriteRune(r)
		hasToken = true
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in Redis command")
	}
	if hasToken {
		args = append(args, current.String())
	}
	return args, nil
}

var readOnlyRedisCommands = map[string]bool{
	"PING":       true,
	"ECHO":       true,
	"GET":        true,
	"MGET":       true,
	"GETRANGE":   true,
	"STRLEN":     true,
	"EXISTS":     true,
	"TYPE":       true,
	"TTL":        true,
	"PTTL":       true,
	"EXPIRETIME": true,
	"KEYS":       true,
	"SCAN":       true,
	"HSCAN":      true,
	"SSCAN":      true,
	"ZSCAN":      true,
	"RANDOMKEY":  true,
	"DBSIZE":     true,
	"INFO":       true,
	"TIME":       true,
	"HGET":       true,
	"HMGET":      true,
	"HGETALL":    true,
	"HKEYS":      true,
	"HVALS":      true,
	"HLEN":       true,
	"HEXISTS":    true,
	"LRANGE":     true,
	"LINDEX":     true,
	"LLEN":       true,
	"LPOS":       true,
	"SMEMBERS":   true,
	"SCARD":      true,
	"SISMEMBER":  true,
	"SMISMEMBER": true,
	"SRANDMEMBER": true,
	"ZRANGE":     true,
	"ZREVRANGE":  true,
	"ZSCORE":     true,
	"ZRANK":      true,
	"ZREVRANK":   true,
	"ZCARD":      true,
	"ZCOUNT":     true,
	"XLEN":       true,
	"XRANGE":     true,
	"XREVRANGE":  true,
	"SELECT":     true,
	"ROLE":       true,
	"LOLWUT":     true,
}

// IsWriteCommand returns true when a Redis command line mutates data or server state.
func IsWriteCommand(line string) bool {
	tokens, err := ParseCommandLine(line)
	if err != nil || len(tokens) == 0 {
		return true
	}
	cmd := strings.ToUpper(tokens[0])
	if readOnlyRedisCommands[cmd] {
		return false
	}
	if len(tokens) >= 2 {
		sub := strings.ToUpper(tokens[1])
		switch cmd {
		case "CONFIG":
			return sub != "GET"
		case "CLIENT":
			return sub != "LIST" && sub != "INFO" && sub != "ID" && sub != "GETNAME"
		case "MEMORY":
			return sub != "USAGE" && sub != "STATS" && sub != "DOCTOR"
		case "ACL":
			return sub != "LIST" && sub != "WHOAMI" && sub != "USERS"
		case "CLUSTER":
			return sub != "INFO" && sub != "NODES" && sub != "SLOTS"
		case "SLOWLOG":
			return sub != "GET" && sub != "LEN"
		case "XINFO":
			return false
		}
	}
	return true
}

func (r *Redis) ExecuteQuery(
	ctx context.Context,
	query string,
	options database.QueryOptions,
) (database.QueryResult, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	tokens, err := ParseCommandLine(strings.TrimSpace(query))
	if err != nil {
		return database.QueryResult{}, err
	}
	if len(tokens) == 0 {
		return database.QueryResult{}, fmt.Errorf("empty Redis command")
	}

	client, _, err := r.clientForSchema(formatDBSchema(r.baseDB))
	if err != nil {
		return database.QueryResult{}, err
	}

	args := make([]interface{}, len(tokens))
	for i, token := range tokens {
		args[i] = token
	}

	rawResult, err := client.Do(ctx, args...).Result()
	if errors.Is(err, goredis.Nil) {
		return database.QueryResult{
			Columns:  []string{"result"},
			Rows:     []map[string]interface{}{{"result": nil}},
			RowLimit: effectiveLimit(options.MaxRows),
		}, nil
	}
	if err != nil {
		return database.QueryResult{}, err
	}

	return formatCommandResult(strings.ToUpper(tokens[0]), rawResult, effectiveLimit(options.MaxRows)), nil
}

func effectiveLimit(maxRows int) int {
	if maxRows <= 0 {
		return database.DefaultQueryResultLimit
	}
	return maxRows
}

func formatCommandResult(command string, raw interface{}, rowLimit int) database.QueryResult {
	// Parse INFO key:value lines cleanly into a 2-column table.
	if command == "INFO" {
		if text, ok := raw.(string); ok {
			rows := make([]map[string]interface{}, 0)
			section := "server"
			for _, line := range strings.Split(text, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.HasPrefix(line, "#") {
					section = strings.TrimSpace(strings.TrimPrefix(line, "#"))
					continue
				}
				if k, v, found := strings.Cut(line, ":"); found {
					rows = append(rows, map[string]interface{}{
						"section": section,
						"metric":  k,
						"value":   v,
					})
				}
			}
			truncated := false
			if len(rows) > rowLimit {
				rows = rows[:rowLimit]
				truncated = true
			}
			return database.QueryResult{
				Columns:   []string{"section", "metric", "value"},
				Rows:      rows,
				Truncated: truncated,
				RowLimit:  rowLimit,
			}
		}
	}

	switch typed := raw.(type) {
	case map[interface{}]interface{}:
		keys := make([]string, 0, len(typed))
		vals := make(map[string]interface{}, len(typed))
		for k, v := range typed {
			ks := fmt.Sprint(k)
			keys = append(keys, ks)
			vals[ks] = v
		}
		sort.Strings(keys)
		rows := make([]map[string]interface{}, 0, len(keys))
		for _, k := range keys {
			rows = append(rows, map[string]interface{}{"field": k, "value": vals[k]})
		}
		return trimResult([]string{"field", "value"}, rows, rowLimit)
	case []interface{}:
		// HGETALL / CONFIG GET return alternating field/value slices in RESP2.
		if (command == "HGETALL" || command == "CONFIG") && len(typed)%2 == 0 {
			rows := make([]map[string]interface{}, 0, len(typed)/2)
			for i := 0; i < len(typed); i += 2 {
				rows = append(rows, map[string]interface{}{
					"field": fmt.Sprint(typed[i]),
					"value": typed[i+1],
				})
			}
			return trimResult([]string{"field", "value"}, rows, rowLimit)
		}
		rows := make([]map[string]interface{}, 0, len(typed))
		for i, item := range typed {
			rows = append(rows, map[string]interface{}{
				"index": i,
				"value": formatNestedValue(item),
			})
		}
		return trimResult([]string{"index", "value"}, rows, rowLimit)
	default:
		return database.QueryResult{
			Columns:  []string{"result"},
			Rows:     []map[string]interface{}{{"result": typed}},
			RowLimit: rowLimit,
		}
	}
}

func trimResult(columns []string, rows []map[string]interface{}, rowLimit int) database.QueryResult {
	truncated := false
	if len(rows) > rowLimit {
		rows = rows[:rowLimit]
		truncated = true
	}
	return database.QueryResult{
		Columns:   columns,
		Rows:      rows,
		Truncated: truncated,
		RowLimit:  rowLimit,
	}
}

func formatNestedValue(v interface{}) interface{} {
	switch typed := v.(type) {
	case []interface{}, map[interface{}]interface{}:
		encoded, err := json.Marshal(typed)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(typed)
	default:
		return v
	}
}

func (r *Redis) ExportTable(
	ctx context.Context,
	request database.TableExportRequest,
	writer io.Writer,
) (database.ExportStats, error) {
	if ctx == nil {
		ctx = r.baseContext()
	}
	client, _, err := r.clientForSchema(request.Table.Schema)
	if err != nil {
		return database.ExportStats{}, err
	}
	rows, err := r.fetchFilteredRows(ctx, client, request.Table)
	if err != nil {
		return database.ExportStats{}, err
	}
	if err := r.hydrateRowValues(ctx, client, rows); err != nil {
		return database.ExportStats{}, err
	}
	columns := []string{"key", "type", "ttl", "size", "value"}
	return database.WriteExportRowsContext(ctx, writer, columns, rows, request.Options)
}

func (r *Redis) CreateTable(_ database.Table, _ []database.ColumnDefinition) error {
	return fmt.Errorf("Redis is a key-value store and does not use SQL tables; add keys directly in the Data tab or run SET/HSET commands")
}

func (r *Redis) DropTable(table database.Table) error {
	return r.TruncateTable(table)
}

func (r *Redis) TruncateTable(table database.Table) error {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := r.clientForSchema(table.Schema)
	if err != nil {
		return err
	}
	pattern := collectionPattern(table.Name)
	keys, err := r.scanKeys(ctx, client, pattern, defaultMaxScanKeys)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	const chunkSize = 200
	for start := 0; start < len(keys); start += chunkSize {
		end := start + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		if err := client.Del(ctx, keys[start:end]...).Err(); err != nil {
			return err
		}
	}
	return nil
}

func (r *Redis) GetTableDDL(table database.Table) (string, error) {
	ctx, cancel := context.WithTimeout(r.baseContext(), defaultTimeout)
	defer cancel()

	client, dbIndex, err := r.clientForSchema(table.Schema)
	if err != nil {
		return "", err
	}
	pattern := collectionPattern(table.Name)
	keys, err := r.scanKeys(ctx, client, pattern, 25)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Redis %s · Pattern %s\n", formatDBSchema(dbIndex), pattern)
	fmt.Fprintf(&b, "# Sample commands (showing up to %d keys)\n\n", len(keys))
	rows := make([]map[string]interface{}, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, map[string]interface{}{"key": key})
	}
	_ = r.hydrateRowValues(ctx, client, rows)
	for _, row := range rows {
		key := fmt.Sprint(row["key"])
		kind := fmt.Sprint(row["type"])
		val := fmt.Sprint(row["value"])
		ttl, _ := row["ttl"].(int64)
		switch kind {
		case "string":
			if ttl > 0 {
				fmt.Fprintf(&b, "SET %q %q EX %d\n", key, val, ttl)
			} else {
				fmt.Fprintf(&b, "SET %q %q\n", key, val)
			}
		default:
			fmt.Fprintf(&b, "# %s (%s, ttl=%ds): %s\n", key, kind, ttl, val)
		}
	}
	return b.String(), nil
}

func (r *Redis) GetDataTypes() []database.DataType {
	return []database.DataType{
		{Name: "string", Category: "Redis", Description: "Binary-safe string value"},
		{Name: "hash", Category: "Redis", Description: "Field-value map (JSON object)"},
		{Name: "list", Category: "Redis", Description: "Ordered list of elements (JSON array)"},
		{Name: "set", Category: "Redis", Description: "Unordered unique strings (JSON array)"},
		{Name: "zset", Category: "Redis", Description: "Sorted set with scores (JSON array)"},
	}
}

func (r *Redis) baseContext() context.Context {
	if r.opCtx != nil {
		return r.opCtx
	}
	return context.Background()
}
