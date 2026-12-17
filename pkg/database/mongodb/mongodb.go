package mongodb

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"rollingthunder/pkg/database"
)

const (
	defaultTimeout    = 15 * time.Second
	defaultSampleSize = 25
	defaultDBName     = "admin"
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

type MongoDB struct {
	opCtx    context.Context
	opCancel context.CancelFunc
	config   Config
	mu       sync.RWMutex
	client   *mongo.Client
	baseDB   string
	closed   bool
}

func NewMongoDB(_ context.Context, config Config) *MongoDB {
	opCtx, opCancel := context.WithCancel(context.Background())
	baseDB := strings.TrimSpace(config.Db)
	if baseDB == "" {
		baseDB = defaultDBName
	}
	return &MongoDB{
		opCtx:    opCtx,
		opCancel: opCancel,
		config:   config,
		baseDB:   baseDB,
	}
}

func (m *MongoDB) baseContext() context.Context {
	if m.opCtx != nil {
		return m.opCtx
	}
	return context.Background()
}

func (m *MongoDB) buildTLSConfig() (*tls.Config, error) {
	mode := strings.ToLower(strings.TrimSpace(m.config.SSLMode))
	if mode == "" || mode == "disable" {
		return nil, nil
	}

	serverName := strings.TrimSpace(m.config.TLSServerName)
	if serverName == "" {
		serverName = strings.TrimSpace(m.config.Host)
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
		return nil, fmt.Errorf("unsupported TLS mode %q for MongoDB", mode)
	}

	if rootPath := strings.TrimSpace(m.config.SSLRootCert); rootPath != "" {
		pemBytes, err := os.ReadFile(rootPath)
		if err != nil {
			return nil, fmt.Errorf("read MongoDB CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("parse MongoDB CA certificate %q", rootPath)
		}
		tlsConfig.RootCAs = pool
	}

	certPath := strings.TrimSpace(m.config.SSLCert)
	keyPath := strings.TrimSpace(m.config.SSLKey)
	if certPath != "" || keyPath != "" {
		if certPath == "" || keyPath == "" {
			return nil, fmt.Errorf("both client certificate and private key are required for MongoDB mTLS")
		}
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, fmt.Errorf("load MongoDB client certificate: %w", err)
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

func (m *MongoDB) buildURI() string {
	host := strings.TrimSpace(m.config.Host)
	if strings.HasPrefix(host, "mongodb://") || strings.HasPrefix(host, "mongodb+srv://") {
		return host
	}
	if host == "" {
		host = database.DefaultHost
	}
	port := strings.TrimSpace(m.config.Port)
	if port == "" {
		port = database.DefaultMongoDBPort
	}
	u := &url.URL{
		Scheme: "mongodb",
		Host:   net.JoinHostPort(host, port),
	}
	if user := strings.TrimSpace(m.config.User); user != "" {
		if m.config.Password != "" {
			u.User = url.UserPassword(user, m.config.Password)
		} else {
			u.User = url.User(user)
		}
	}
	if m.baseDB != "" {
		u.Path = "/" + url.PathEscape(m.baseDB)
	}
	return u.String()
}

func (m *MongoDB) clientOptions() (*options.ClientOptions, error) {
	uri := m.buildURI()
	opts := options.Client().
		ApplyURI(uri).
		SetConnectTimeout(defaultTimeout).
		SetServerSelectionTimeout(defaultTimeout)

	// When connecting through a local SSH tunnel, connect directly to the forwarded endpoint
	// so MongoDB does not redirect the client to an unreachable internal replica-set hostname.
	if strings.TrimSpace(m.config.TLSServerName) != "" {
		opts.SetDirect(true)
	}

	tlsConfig, err := m.buildTLSConfig()
	if err != nil {
		return nil, err
	}
	if tlsConfig != nil {
		opts.SetTLSConfig(tlsConfig)
	}

	return opts, nil
}

func (m *MongoDB) activeClient() (*mongo.Client, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.client == nil {
		return nil, errors.New("MongoDB connection is closed")
	}
	return m.client, nil
}

func (m *MongoDB) resolveDB(schema string) string {
	trimmed := strings.TrimSpace(schema)
	if trimmed != "" {
		return trimmed
	}
	return m.baseDB
}

func (m *MongoDB) Connect(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	opts, err := m.clientOptions()
	if err != nil {
		return err
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return fmt.Errorf("create MongoDB client: %w", err)
	}
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		// Fall back to nearest if connecting to a secondary/direct node.
		if nearErr := client.Ping(ctx, readpref.Nearest()); nearErr != nil {
			_ = client.Disconnect(context.Background())
			return fmt.Errorf("ping MongoDB server: %w", err)
		}
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = client.Disconnect(context.Background())
		return errors.New("MongoDB connection is closed")
	}
	m.client = client
	m.mu.Unlock()
	return nil
}

func (m *MongoDB) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = m.baseContext()
	}
	client, err := m.activeClient()
	if err != nil {
		return err
	}
	if err := client.Ping(ctx, readpref.Nearest()); err != nil {
		return err
	}
	return nil
}

func (m *MongoDB) Close() error {
	m.mu.Lock()
	m.closed = true
	cancel := m.opCancel
	client := m.client
	m.client = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if client == nil {
		return nil
	}
	disconnectCtx, disconnectCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer disconnectCancel()
	return client.Disconnect(disconnectCtx)
}

func (m *MongoDB) Capabilities() database.Capabilities {
	return database.Capabilities{
		Engine:      database.DriverMongoDB,
		DisplayName: "MongoDB",
		Dialect: database.Dialect{
			Name:                 "mongodb",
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

func (m *MongoDB) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (m *MongoDB) Placeholder(_ int) string {
	return "?"
}

func (m *MongoDB) PaginationClause(limit, offset int) (string, error) {
	if limit < 0 || offset < 0 {
		return "", fmt.Errorf("invalid pagination limit=%d offset=%d", limit, offset)
	}
	return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset), nil
}

func (m *MongoDB) GetDatabaseInfo() (database.Info, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return database.Info{}, err
	}

	version := "MongoDB"
	var result bson.M
	if err := client.Database(m.baseDB).RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&result); err == nil {
		if rawVer, ok := result["version"].(string); ok && strings.TrimSpace(rawVer) != "" {
			version = strings.TrimSpace(rawVer)
		}
	}

	return database.Info{
		Engine:   "MongoDB",
		Version:  version,
		Database: m.baseDB,
	}, nil
}

func (m *MongoDB) GetSchemas() ([]string, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, err
	}

	names, err := client.ListDatabaseNames(ctx, bson.D{})
	if err != nil || len(names) == 0 {
		return []string{m.baseDB}, nil
	}

	sort.Strings(names)
	ordered := make([]string, 0, len(names)+1)
	hasBase := false
	for _, name := range names {
		if name == m.baseDB {
			hasBase = true
			continue
		}
		ordered = append(ordered, name)
	}
	if hasBase || m.baseDB != "" {
		ordered = append([]string{m.baseDB}, ordered...)
	}
	return ordered, nil
}

func (m *MongoDB) GetCollections(schema ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, err
	}
	targetDB := m.baseDB
	if len(schema) > 0 && strings.TrimSpace(schema[0]) != "" {
		targetDB = strings.TrimSpace(schema[0])
	}
	names, err := client.Database(targetDB).ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		if strings.HasPrefix(name, "system.") {
			continue
		}
		filtered = append(filtered, name)
	}
	sort.Strings(filtered)
	return filtered, nil
}

func (m *MongoDB) ListObjects(
	ctx context.Context,
	filter database.ObjectFilter,
) ([]database.DatabaseObject, error) {
	if ctx == nil {
		ctx = m.baseContext()
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, err
	}
	targetDB := m.resolveDB(filter.Schema)
	collections, err := m.GetCollections(targetDB)
	if err != nil {
		return nil, err
	}

	search := strings.ToLower(strings.TrimSpace(filter.Search))
	objects := make([]database.DatabaseObject, 0, len(collections))
	db := client.Database(targetDB)
	for _, name := range collections {
		if search != "" && !strings.Contains(strings.ToLower(name), search) {
			continue
		}
		desc := "collection"
		if count, countErr := db.Collection(name).EstimatedDocumentCount(opCtx); countErr == nil {
			desc = fmt.Sprintf("%s docs", formatIntWithCommas(count))
		}
		objects = append(objects, database.DatabaseObject{
			Reference: database.ObjectReference{
				Kind:   database.ObjectKindTable,
				Schema: targetDB,
				Name:   name,
			},
			DisplayName: name,
			Description: desc,
			CanOpenData: true,
			CanManage:   true,
		})
	}
	return objects, nil
}

func (m *MongoDB) GetObjectDetail(
	ctx context.Context,
	reference database.ObjectReference,
) (database.ObjectDetail, error) {
	table := database.Table{Schema: m.resolveDB(reference.Schema), Name: reference.Name}
	cols, _ := m.GetCollectionStructures(table)
	ddl, _ := m.GetTableDDL(table)
	return database.ObjectDetail{
		Object: database.DatabaseObject{
			Reference:   reference,
			DisplayName: reference.Name,
			CanOpenData: true,
			CanManage:   true,
		},
		Definition: ddl,
		Columns:    cols,
	}, nil
}

func formatIntWithCommas(n int64) string {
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

func inferStructuresFromDocs(docs []bson.D) database.Structures {
	type fieldInfo struct {
		dataType string
		seen     int
	}
	fields := make(map[string]*fieldInfo)
	order := make([]string, 0)
	for _, doc := range docs {
		for _, elem := range doc {
			info, exists := fields[elem.Key]
			if !exists {
				info = &fieldInfo{dataType: bsonTypeName(elem.Value)}
				fields[elem.Key] = info
				order = append(order, elem.Key)
			} else if info.dataType == "null" && elem.Value != nil {
				info.dataType = bsonTypeName(elem.Value)
			}
			info.seen++
		}
	}

	if _, hasID := fields["_id"]; !hasID {
		fields["_id"] = &fieldInfo{dataType: "ObjectId", seen: len(docs)}
		order = append([]string{"_id"}, order...)
	}

	sort.SliceStable(order, func(i, j int) bool {
		if order[i] == "_id" {
			return true
		}
		if order[j] == "_id" {
			return false
		}
		return order[i] < order[j]
	})

	structures := make(database.Structures, 0, len(order))
	for _, name := range order {
		info := fields[name]
		dt := info.dataType
		if dt == "" || dt == "null" {
			dt = "mixed"
		}
		structures = append(structures, database.Structure{
			Name:       name,
			DataType:   dt,
			NativeType: dt,
			Nullable:   name != "_id" && info.seen < len(docs),
			IsPrimary:  name == "_id",
		})
	}
	return structures
}

func bsonTypeName(v interface{}) string {
	switch v.(type) {
	case nil:
		return "null"
	case bson.ObjectID:
		return "ObjectId"
	case string:
		return "string"
	case bool:
		return "bool"
	case int32, int:
		return "int"
	case int64:
		return "long"
	case float32, float64:
		return "double"
	case bson.DateTime, time.Time:
		return "datetime"
	case bson.D, bson.M, map[string]interface{}:
		return "object"
	case bson.A, []interface{}:
		return "array"
	case bson.Binary:
		return "binary"
	default:
		return "mixed"
	}
}

func normalizeBSONValue(v interface{}) interface{} {
	switch typed := v.(type) {
	case nil:
		return nil
	case bson.ObjectID:
		return typed.Hex()
	case bson.DateTime:
		return typed.Time().UTC().Format(time.RFC3339)
	case time.Time:
		return typed.UTC().Format(time.RFC3339)
	case bson.Binary:
		return fmt.Sprintf("<binary: %d bytes>", len(typed.Data))
	case bson.D:
		m := bsonDToPlainMap(typed)
		encoded, err := json.Marshal(m)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(m)
	case bson.M:
		m := bsonMToPlainMap(typed)
		encoded, err := json.Marshal(m)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(m)
	case bson.A:
		arr := make([]interface{}, len(typed))
		for i, item := range typed {
			arr[i] = normalizeNestedValue(item)
		}
		encoded, err := json.Marshal(arr)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(arr)
	default:
		return v
	}
}

func normalizeNestedValue(v interface{}) interface{} {
	switch typed := v.(type) {
	case bson.ObjectID:
		return typed.Hex()
	case bson.DateTime:
		return typed.Time().UTC().Format(time.RFC3339)
	case time.Time:
		return typed.UTC().Format(time.RFC3339)
	case bson.D:
		return bsonDToPlainMap(typed)
	case bson.M:
		return bsonMToPlainMap(typed)
	case bson.A:
		arr := make([]interface{}, len(typed))
		for i, item := range typed {
			arr[i] = normalizeNestedValue(item)
		}
		return arr
	default:
		return v
	}
}

func bsonDToPlainMap(doc bson.D) map[string]interface{} {
	out := make(map[string]interface{}, len(doc))
	for _, elem := range doc {
		out[elem.Key] = normalizeNestedValue(elem.Value)
	}
	return out
}

func bsonMToPlainMap(doc bson.M) map[string]interface{} {
	out := make(map[string]interface{}, len(doc))
	for k, v := range doc {
		out[k] = normalizeNestedValue(v)
	}
	return out
}

func docToRow(doc bson.D) map[string]interface{} {
	row := make(map[string]interface{}, len(doc))
	for _, elem := range doc {
		row[elem.Key] = normalizeBSONValue(elem.Value)
	}
	return row
}

func (m *MongoDB) GetCollectionStructures(table database.Table) (database.Structures, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, err
	}
	coll := client.Database(m.resolveDB(table.Schema)).Collection(table.Name)
	cursor, err := coll.Find(ctx, bson.D{}, options.Find().SetLimit(defaultSampleSize))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var docs []bson.D
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	return inferStructuresFromDocs(docs), nil
}

func (m *MongoDB) GetIndices(table database.Table) (database.Indices, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, err
	}
	coll := client.Database(m.resolveDB(table.Schema)).Collection(table.Name)
	cursor, err := coll.Indexes().List(ctx)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var rawIndexes []bson.M
	if err := cursor.All(ctx, &rawIndexes); err != nil {
		return nil, err
	}

	indices := make(database.Indices, 0, len(rawIndexes))
	for _, raw := range rawIndexes {
		name := fmt.Sprint(raw["name"])
		unique, _ := raw["unique"].(bool)
		isPrimary := name == "_id_"
		if isPrimary {
			unique = true
		}

		cols := make([]string, 0)
		algo := "btree"
		switch keySpec := raw["key"].(type) {
		case bson.D:
			for _, elem := range keySpec {
				cols = append(cols, formatIndexKey(elem.Key, elem.Value, &algo))
			}
		case bson.M:
			keys := make([]string, 0, len(keySpec))
			for k := range keySpec {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				cols = append(cols, formatIndexKey(k, keySpec[k], &algo))
			}
		}

		indices = append(indices, database.Index{
			Name:      name,
			Columns:   cols,
			IsUnique:  unique,
			IsPrimary: isPrimary,
			Algorithm: algo,
		})
	}
	return indices, nil
}

func formatIndexKey(field string, val interface{}, algo *string) string {
	switch typed := val.(type) {
	case string:
		*algo = typed
		return fmt.Sprintf("%s (%s)", field, typed)
	case int32:
		if typed < 0 {
			return field + " DESC"
		}
		return field + " ASC"
	case int64:
		if typed < 0 {
			return field + " DESC"
		}
		return field + " ASC"
	case float64:
		if typed < 0 {
			return field + " DESC"
		}
		return field + " ASC"
	default:
		return field
	}
}

func buildFilterDoc(filters []database.Filter) bson.D {
	if len(filters) == 0 {
		return bson.D{}
	}
	conditions := make(bson.A, 0, len(filters))
	for _, filter := range filters {
		col := strings.TrimSpace(filter.Column)
		if col == "" {
			continue
		}
		val := parseFilterValue(col, filter.Value)
		switch filter.Operator {
		case database.FilterEqual:
			conditions = append(conditions, bson.D{{Key: col, Value: val}})
		case database.FilterNotEqual:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$ne", Value: val}}}})
		case database.FilterContains:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{
				{Key: "$regex", Value: regexp.QuoteMeta(fmt.Sprint(filter.Value))},
				{Key: "$options", Value: "i"},
			}}})
		case database.FilterGreaterThan:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$gt", Value: val}}}})
		case database.FilterLessThan:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$lt", Value: val}}}})
		case database.FilterGreaterEqual:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$gte", Value: val}}}})
		case database.FilterLessEqual:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$lte", Value: val}}}})
		case database.FilterIsNull:
			conditions = append(conditions, bson.D{{Key: col, Value: nil}})
		case database.FilterIsNotNull:
			conditions = append(conditions, bson.D{{Key: col, Value: bson.D{{Key: "$ne", Value: nil}}}})
		}
	}
	if len(conditions) == 0 {
		return bson.D{}
	}
	if len(conditions) == 1 {
		if single, ok := conditions[0].(bson.D); ok {
			return single
		}
	}
	return bson.D{{Key: "$and", Value: conditions}}
}

func parseFilterValue(column string, raw interface{}) interface{} {
	if raw == nil {
		return nil
	}
	str := strings.TrimSpace(fmt.Sprint(raw))
	if column == "_id" && len(str) == 24 {
		if oid, err := bson.ObjectIDFromHex(str); err == nil {
			return oid
		}
	}
	if str == "true" {
		return true
	}
	if str == "false" {
		return false
	}
	if i, err := strconv.ParseInt(str, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(str, 64); err == nil {
		return f
	}
	return str
}

func buildSortDoc(sorts []database.Sort) bson.D {
	if len(sorts) == 0 {
		return nil
	}
	sortDoc := make(bson.D, 0, len(sorts))
	for _, s := range sorts {
		col := strings.TrimSpace(s.Column)
		if col == "" {
			continue
		}
		dir := int32(1)
		if s.Direction == database.SortDescending {
			dir = -1
		}
		sortDoc = append(sortDoc, bson.E{Key: col, Value: dir})
	}
	return sortDoc
}

func (m *MongoDB) CountCollectionData(table database.Table) (int, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return 0, err
	}
	coll := client.Database(m.resolveDB(table.Schema)).Collection(table.Name)
	if len(table.Filters) == 0 {
		count, err := coll.EstimatedDocumentCount(ctx)
		if err == nil {
			return int(count), nil
		}
	}
	count, err := coll.CountDocuments(ctx, buildFilterDoc(table.Filters))
	if err != nil {
		return 0, err
	}
	return int(count), nil
}

func (m *MongoDB) GetCollectionData(table database.Table) (database.Structures, []map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return nil, nil, err
	}
	coll := client.Database(m.resolveDB(table.Schema)).Collection(table.Name)

	limit := int64(table.Limit)
	if limit <= 0 {
		limit = 100
	}
	offset := int64(table.Offset)
	if offset < 0 {
		offset = 0
	}

	findOpts := options.Find().SetLimit(limit).SetSkip(offset)
	if sortDoc := buildSortDoc(table.Sorts); len(sortDoc) > 0 {
		findOpts.SetSort(sortDoc)
	}

	cursor, err := coll.Find(ctx, buildFilterDoc(table.Filters), findOpts)
	if err != nil {
		return nil, nil, err
	}
	defer cursor.Close(ctx)

	var docs []bson.D
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, nil, err
	}

	structures := inferStructuresFromDocs(docs)
	rows := make([]map[string]interface{}, 0, len(docs))
	for _, doc := range docs {
		rows = append(rows, docToRow(doc))
	}
	return structures, rows, nil
}

func parseWriteValue(key string, raw interface{}) interface{} {
	if raw == nil {
		return nil
	}
	str, ok := raw.(string)
	if !ok {
		return raw
	}
	trimmed := strings.TrimSpace(str)
	if key == "_id" && len(trimmed) == 24 {
		if oid, err := bson.ObjectIDFromHex(trimmed); err == nil {
			return oid
		}
	}
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
		var parsed interface{}
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			return parsed
		}
	}
	return raw
}

func (m *MongoDB) InsertRow(table database.Table, data map[string]interface{}) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	doc := bson.M{}
	for k, v := range data {
		if k == "_id" && (v == nil || strings.TrimSpace(fmt.Sprint(v)) == "") {
			continue
		}
		doc[k] = parseWriteValue(k, v)
	}
	_, err = client.Database(m.resolveDB(table.Schema)).Collection(table.Name).InsertOne(ctx, doc)
	return err
}

func (m *MongoDB) UpdateRow(table database.Table, data map[string]interface{}, primaryKey string) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	pk := primaryKey
	if pk == "" {
		pk = "_id"
	}
	rawID, ok := data[pk]
	if !ok || rawID == nil {
		return fmt.Errorf("MongoDB document %s is required for update", pk)
	}
	filterID := parseWriteValue(pk, rawID)
	setFields := bson.M{}
	for k, v := range data {
		if k == pk {
			continue
		}
		setFields[k] = parseWriteValue(k, v)
	}
	if len(setFields) == 0 {
		return nil
	}
	_, err = client.Database(m.resolveDB(table.Schema)).Collection(table.Name).UpdateOne(
		ctx,
		bson.D{{Key: pk, Value: filterID}},
		bson.D{{Key: "$set", Value: setFields}},
	)
	return err
}

func (m *MongoDB) DeleteRow(table database.Table, primaryKey string, primaryValue interface{}) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	pk := primaryKey
	if pk == "" {
		pk = "_id"
	}
	if primaryValue == nil {
		return fmt.Errorf("MongoDB document %s is required for delete", pk)
	}
	_, err = client.Database(m.resolveDB(table.Schema)).Collection(table.Name).DeleteOne(
		ctx,
		bson.D{{Key: pk, Value: parseWriteValue(pk, primaryValue)}},
	)
	return err
}

// SplitCommands splits a MongoDB console script into executable commands.
// Supports multiline JSON documents or db.<collection>.<op>(...) statements separated by semicolons.
func SplitCommands(input string) []string {
	cleaned := stripJSLineComments(input)
	var commands []string
	var current strings.Builder
	depth := 0
	inSingle := false
	inDouble := false
	escaped := false

	for _, r := range cleaned {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && (inSingle || inDouble) {
			current.WriteRune(r)
			escaped = true
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			current.WriteRune(r)
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			current.WriteRune(r)
			continue
		}
		if !inSingle && !inDouble {
			switch r {
			case '{', '[', '(':
				depth++
			case '}', ']', ')':
				if depth > 0 {
					depth--
				}
			case ';':
				if depth == 0 {
					if stmt := strings.TrimSpace(current.String()); stmt != "" {
						commands = append(commands, stmt)
					}
					current.Reset()
					continue
				}
			}
		}
		current.WriteRune(r)
	}
	if stmt := strings.TrimSpace(current.String()); stmt != "" {
		commands = append(commands, stmt)
	}
	return commands
}

func stripJSLineComments(input string) string {
	lines := strings.Split(input, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "--") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// IsWriteCommand returns true when a MongoDB console command mutates data or database state.
func IsWriteCommand(stmt string) bool {
	trimmed := strings.TrimSpace(stmt)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "db.") {
		for _, readOp := range []string{".find(", ".findone(", ".aggregate(", ".countdocuments(", ".estimateddocumentcount(", ".distinct(", ".getindexes("} {
			if strings.Contains(lower, readOp) {
				// Aggregate with $out or $merge writes.
				if strings.Contains(lower, "$out") || strings.Contains(lower, "$merge") {
					return true
				}
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(trimmed, "{") {
		var doc bson.D
		if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &doc); err == nil && len(doc) > 0 {
			cmd := strings.ToLower(doc[0].Key)
			switch cmd {
			case "ping", "buildinfo", "serverstatus", "dbstats", "collstats", "listcollections", "listdatabases", "find", "count", "distinct", "listindexes", "hostinfo", "whatsmyuri", "connectionstatus":
				return false
			}
		}
	}
	return true
}

var dbMethodPattern = regexp.MustCompile(`(?s)^db\.(?:getCollection\(["']([^"']+)["']\)|([A-Za-z0-9_.\-$]+))\.([A-Za-z]+)\((.*)$`)

func (m *MongoDB) ExecuteQuery(
	ctx context.Context,
	query string,
	optionsQuery database.QueryOptions,
) (database.QueryResult, error) {
	if ctx == nil {
		ctx = m.baseContext()
	}
	client, err := m.activeClient()
	if err != nil {
		return database.QueryResult{}, err
	}

	rowLimit := optionsQuery.MaxRows
	if rowLimit <= 0 {
		rowLimit = database.DefaultQueryResultLimit
	}

	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return database.QueryResult{}, errors.New("empty MongoDB command")
	}

	db := client.Database(m.baseDB)

	// 1. Raw JSON command: { "ping": 1 }, { "dbStats": 1 }, { "listCollections": 1 }
	if strings.HasPrefix(trimmed, "{") {
		var cmdDoc bson.D
		if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &cmdDoc); err != nil {
			return database.QueryResult{}, fmt.Errorf("parse MongoDB JSON command: %w", err)
		}
		var rawResult bson.D
		if err := db.RunCommand(ctx, cmdDoc).Decode(&rawResult); err != nil {
			return database.QueryResult{}, err
		}
		return formatDocsResult([]bson.D{rawResult}, rowLimit), nil
	}

	// 2. Shell-style command: db.<collection>.<method>(...)
	matches := dbMethodPattern.FindStringSubmatch(trimmed)
	if matches == nil {
		return database.QueryResult{}, fmt.Errorf("unsupported MongoDB command; use db.<collection>.find({...}), db.<collection>.aggregate([...]), or a JSON command like {\"ping\": 1}")
	}
	collName := matches[1]
	if collName == "" {
		collName = matches[2]
	}
	method := strings.ToLower(matches[3])
	rest := matches[4]
	argText, chain, err := splitParenCall(rest)
	if err != nil {
		return database.QueryResult{}, err
	}

	coll := db.Collection(collName)
	switch method {
	case "find", "findone":
		filterDoc, err := parseJSONDocOrEmpty(argText)
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse find filter: %w", err)
		}
		findOpts := options.Find().SetLimit(int64(rowLimit))
		if method == "findone" {
			findOpts.SetLimit(1)
		}
		applyFindChain(findOpts, chain, rowLimit)
		cursor, err := coll.Find(ctx, filterDoc, findOpts)
		if err != nil {
			return database.QueryResult{}, err
		}
		defer cursor.Close(ctx)
		var docs []bson.D
		if err := cursor.All(ctx, &docs); err != nil {
			return database.QueryResult{}, err
		}
		return formatDocsResult(docs, rowLimit), nil

	case "aggregate":
		pipeline, err := parseJSONArray(argText)
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse aggregate pipeline: %w", err)
		}
		cursor, err := coll.Aggregate(ctx, pipeline)
		if err != nil {
			return database.QueryResult{}, err
		}
		defer cursor.Close(ctx)
		var docs []bson.D
		if err := cursor.All(ctx, &docs); err != nil {
			return database.QueryResult{}, err
		}
		return formatDocsResult(docs, rowLimit), nil

	case "countdocuments":
		filterDoc, err := parseJSONDocOrEmpty(argText)
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse count filter: %w", err)
		}
		count, err := coll.CountDocuments(ctx, filterDoc)
		if err != nil {
			return database.QueryResult{}, err
		}
		return database.QueryResult{
			Columns:  []string{"count"},
			Rows:     []map[string]interface{}{{"count": count}},
			RowLimit: rowLimit,
		}, nil

	case "insertone":
		doc, err := parseJSONDocOrEmpty(argText)
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse insert document: %w", err)
		}
		res, err := coll.InsertOne(ctx, doc)
		if err != nil {
			return database.QueryResult{}, err
		}
		return database.QueryResult{
			Columns:  []string{"insertedId"},
			Rows:     []map[string]interface{}{{"insertedId": normalizeBSONValue(res.InsertedID)}},
			RowLimit: rowLimit,
		}, nil

	case "deleteone", "deletemany":
		filterDoc, err := parseJSONDocOrEmpty(argText)
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse delete filter: %w", err)
		}
		var res *mongo.DeleteResult
		if method == "deletemany" {
			res, err = coll.DeleteMany(ctx, filterDoc)
		} else {
			res, err = coll.DeleteOne(ctx, filterDoc)
		}
		if err != nil {
			return database.QueryResult{}, err
		}
		return database.QueryResult{
			Columns:  []string{"deletedCount"},
			Rows:     []map[string]interface{}{{"deletedCount": res.DeletedCount}},
			RowLimit: rowLimit,
		}, nil

	case "updateone", "updatemany":
		parts := splitTopLevelComma(argText)
		if len(parts) < 2 {
			return database.QueryResult{}, fmt.Errorf("%s requires (filter, update)", method)
		}
		filterDoc, err := parseJSONDocOrEmpty(parts[0])
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse update filter: %w", err)
		}
		updateDoc, err := parseJSONDocOrEmpty(parts[1])
		if err != nil {
			return database.QueryResult{}, fmt.Errorf("parse update document: %w", err)
		}
		var res *mongo.UpdateResult
		if method == "updatemany" {
			res, err = coll.UpdateMany(ctx, filterDoc, updateDoc)
		} else {
			res, err = coll.UpdateOne(ctx, filterDoc, updateDoc)
		}
		if err != nil {
			return database.QueryResult{}, err
		}
		return database.QueryResult{
			Columns:  []string{"matchedCount", "modifiedCount"},
			Rows:     []map[string]interface{}{{"matchedCount": res.MatchedCount, "modifiedCount": res.ModifiedCount}},
			RowLimit: rowLimit,
		}, nil

	default:
		return database.QueryResult{}, fmt.Errorf("unsupported MongoDB collection method %q", matches[3])
	}
}

func splitParenCall(afterOpenParen string) (string, string, error) {
	depth := 1
	inSingle := false
	inDouble := false
	escaped := false
	for i, r := range afterOpenParen {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && (inSingle || inDouble) {
			escaped = true
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if !inSingle && !inDouble {
			if r == '(' {
				depth++
			} else if r == ')' {
				depth--
				if depth == 0 {
					return strings.TrimSpace(afterOpenParen[:i]), strings.TrimSpace(afterOpenParen[i+1:]), nil
				}
			}
		}
	}
	return "", "", errors.New("unclosed parenthesis in MongoDB command")
}

func splitTopLevelComma(input string) []string {
	var parts []string
	var cur strings.Builder
	depth := 0
	inSingle := false
	inDouble := false
	escaped := false
	for _, r := range input {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && (inSingle || inDouble) {
			cur.WriteRune(r)
			escaped = true
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
		} else if r == '"' && !inSingle {
			inDouble = !inDouble
		} else if !inSingle && !inDouble {
			switch r {
			case '{', '[', '(':
				depth++
			case '}', ']', ')':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 {
					parts = append(parts, strings.TrimSpace(cur.String()))
					cur.Reset()
					continue
				}
			}
		}
		cur.WriteRune(r)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		parts = append(parts, s)
	}
	return parts
}

var (
	chainLimitPattern = regexp.MustCompile(`\.limit\(\s*(\d+)\s*\)`)
	chainSkipPattern  = regexp.MustCompile(`\.skip\(\s*(\d+)\s*\)`)
	chainSortPattern  = regexp.MustCompile(`\.sort\(\s*(\{[^}]*\})\s*\)`)
)

func applyFindChain(opts *options.FindOptionsBuilder, chain string, maxRows int) {
	if m := chainLimitPattern.FindStringSubmatch(chain); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			if n > maxRows {
				n = maxRows
			}
			opts.SetLimit(int64(n))
		}
	}
	if m := chainSkipPattern.FindStringSubmatch(chain); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 {
			opts.SetSkip(int64(n))
		}
	}
	if m := chainSortPattern.FindStringSubmatch(chain); m != nil {
		if sortDoc, err := parseJSONDocOrEmpty(m[1]); err == nil && len(sortDoc) > 0 {
			opts.SetSort(sortDoc)
		}
	}
}

func parseJSONDocOrEmpty(raw string) (bson.D, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return bson.D{}, nil
	}
	var doc bson.D
	if err := bson.UnmarshalExtJSON([]byte(trimmed), false, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func parseJSONArray(raw string) (bson.A, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return bson.A{}, nil
	}
	var wrapped struct {
		Pipeline bson.A `bson:"p"`
	}
	if err := bson.UnmarshalExtJSON([]byte(`{"p":`+trimmed+`}`), false, &wrapped); err != nil {
		return nil, err
	}
	return wrapped.Pipeline, nil
}

func formatDocsResult(docs []bson.D, rowLimit int) database.QueryResult {
	truncated := false
	if len(docs) > rowLimit {
		docs = docs[:rowLimit]
		truncated = true
	}
	structures := inferStructuresFromDocs(docs)
	columns := make([]string, 0, len(structures))
	for _, s := range structures {
		columns = append(columns, s.Name)
	}
	rows := make([]map[string]interface{}, 0, len(docs))
	for _, doc := range docs {
		rows = append(rows, docToRow(doc))
	}
	if len(rows) == 0 {
		return database.QueryResult{
			Columns:  []string{"result"},
			Rows:     []map[string]interface{}{},
			RowLimit: rowLimit,
		}
	}
	return database.QueryResult{
		Columns:   columns,
		Rows:      rows,
		Truncated: truncated,
		RowLimit:  rowLimit,
	}
}

func (m *MongoDB) ExportTable(
	ctx context.Context,
	request database.TableExportRequest,
	writer io.Writer,
) (database.ExportStats, error) {
	if ctx == nil {
		ctx = m.baseContext()
	}
	structures, rows, err := m.GetCollectionData(database.Table{
		Schema:  request.Table.Schema,
		Name:    request.Table.Name,
		Filters: request.Table.Filters,
		Sorts:   request.Table.Sorts,
		Limit:   10000,
		Offset:  0,
	})
	if err != nil {
		return database.ExportStats{}, err
	}
	columns := make([]string, 0, len(structures))
	for _, col := range structures {
		columns = append(columns, col.Name)
	}
	return database.WriteExportRowsContext(ctx, writer, columns, rows, request.Options)
}

func (m *MongoDB) CreateTable(table database.Table, _ []database.ColumnDefinition) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	name := strings.TrimSpace(table.Name)
	if name == "" {
		return errors.New("MongoDB collection name is required")
	}
	return client.Database(m.resolveDB(table.Schema)).CreateCollection(ctx, name)
}

func (m *MongoDB) DropTable(table database.Table) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	return client.Database(m.resolveDB(table.Schema)).Collection(table.Name).Drop(ctx)
}

func (m *MongoDB) TruncateTable(table database.Table) error {
	ctx, cancel := context.WithTimeout(m.baseContext(), defaultTimeout)
	defer cancel()

	client, err := m.activeClient()
	if err != nil {
		return err
	}
	_, err = client.Database(m.resolveDB(table.Schema)).Collection(table.Name).DeleteMany(ctx, bson.D{})
	return err
}

func (m *MongoDB) GetTableDDL(table database.Table) (string, error) {
	targetDB := m.resolveDB(table.Schema)
	indices, _ := m.GetIndices(table)
	structures, _ := m.GetCollectionStructures(table)

	var b strings.Builder
	fmt.Fprintf(&b, "// MongoDB collection: %s.%s\n", targetDB, table.Name)
	fmt.Fprintf(&b, "db.createCollection(%q);\n\n", table.Name)
	if len(indices) > 0 {
		b.WriteString("// Indexes\n")
		for _, idx := range indices {
			if idx.IsPrimary {
				continue
			}
			fmt.Fprintf(&b, "// %s (%s): %s\n", idx.Name, idx.Algorithm, strings.Join(idx.Columns, ", "))
		}
		b.WriteString("\n")
	}
	if len(structures) > 0 {
		b.WriteString("// Sampled document schema\n// {\n")
		for _, col := range structures {
			fmt.Fprintf(&b, "//   %q: %s\n", col.Name, col.DataType)
		}
		b.WriteString("// }\n")
	}
	return b.String(), nil
}

func (m *MongoDB) GetDataTypes() []database.DataType {
	return []database.DataType{
		{Name: "string", Category: "BSON", Description: "UTF-8 string"},
		{Name: "ObjectId", Category: "BSON", Description: "12-byte MongoDB document identifier"},
		{Name: "int", Category: "BSON", Description: "32-bit integer"},
		{Name: "long", Category: "BSON", Description: "64-bit integer"},
		{Name: "double", Category: "BSON", Description: "64-bit floating-point number"},
		{Name: "bool", Category: "BSON", Description: "Boolean true/false"},
		{Name: "datetime", Category: "BSON", Description: "UTC timestamp"},
		{Name: "object", Category: "BSON", Description: "Embedded JSON/BSON document"},
		{Name: "array", Category: "BSON", Description: "Ordered JSON/BSON array"},
	}
}
