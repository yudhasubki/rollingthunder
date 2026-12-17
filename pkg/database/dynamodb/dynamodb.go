package dynamodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awssdk "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"rollingthunder/pkg/database"
)

const (
	defaultRegion       = "us-east-1"
	defaultTimeout      = 15 * time.Second
	defaultMaxScanItems = 2000
	defaultSampleSize   = 25
)

var commonAWSRegions = []string{
	"us-east-1",
	"us-east-2",
	"us-west-1",
	"us-west-2",
	"ap-southeast-1",
	"ap-southeast-2",
	"ap-northeast-1",
	"ap-south-1",
	"eu-west-1",
	"eu-central-1",
}

type Config struct {
	Host          string
	Port          string
	User          string
	Password      string
	Db            string
	SSLMode       string
	TLSServerName string
}

type DynamoDB struct {
	opCtx    context.Context
	opCancel context.CancelFunc
	config   Config
	mu       sync.RWMutex
	clients  map[string]*awssdk.Client
	region   string
	endpoint string
	closed   bool
}

func NewDynamoDB(_ context.Context, config Config) *DynamoDB {
	opCtx, opCancel := context.WithCancel(context.Background())
	region := strings.TrimSpace(config.Db)
	if region == "" {
		region = defaultRegion
	}
	return &DynamoDB{
		opCtx:    opCtx,
		opCancel: opCancel,
		config:   config,
		clients:  make(map[string]*awssdk.Client),
		region:   region,
		endpoint: resolveEndpoint(config.Host, config.Port, config.SSLMode),
	}
}

func resolveEndpoint(host, port, sslMode string) string {
	h := strings.TrimSpace(host)
	p := strings.TrimSpace(port)
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "http://") || strings.HasPrefix(h, "https://") {
		return strings.TrimRight(h, "/")
	}
	scheme := "http"
	mode := strings.ToLower(strings.TrimSpace(sslMode))
	if mode != "" && mode != "disable" {
		scheme = "https"
	}
	if p != "" {
		return fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(h, p))
	}
	return fmt.Sprintf("%s://%s", scheme, h)
}

func (d *DynamoDB) baseContext() context.Context {
	if d.opCtx != nil {
		return d.opCtx
	}
	return context.Background()
}

func (d *DynamoDB) resolveRegion(schema string) string {
	trimmed := strings.TrimSpace(schema)
	if trimmed != "" {
		return trimmed
	}
	return d.region
}

func (d *DynamoDB) clientForRegion(ctx context.Context, schema string) (*awssdk.Client, string, error) {
	region := d.resolveRegion(schema)

	d.mu.RLock()
	if d.closed {
		d.mu.RUnlock()
		return nil, region, errors.New("DynamoDB connection is closed")
	}
	if existing, ok := d.clients[region]; ok {
		d.mu.RUnlock()
		return existing, region, nil
	}
	d.mu.RUnlock()

	loadOpts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(region),
	}
	accessKey := strings.TrimSpace(d.config.User)
	secretKey := d.config.Password
	if accessKey != "" || secretKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
		))
	} else if d.endpoint != "" {
		// LocalStack / DynamoDB Local accepts dummy credentials when none are provided.
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider("local", "local", ""),
		))
	}

	cfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, region, fmt.Errorf("load AWS configuration: %w", err)
	}

	clientOpts := make([]func(*awssdk.Options), 0, 1)
	if d.endpoint != "" {
		endpoint := d.endpoint
		clientOpts = append(clientOpts, func(o *awssdk.Options) {
			o.BaseEndpoint = aws.String(endpoint)
		})
	}
	client := awssdk.NewFromConfig(cfg, clientOpts...)

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, region, errors.New("DynamoDB connection is closed")
	}
	if existing, ok := d.clients[region]; ok {
		return existing, region, nil
	}
	d.clients[region] = client
	return client, region, nil
}

func (d *DynamoDB) Connect(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	client, _, err := d.clientForRegion(ctx, d.region)
	if err != nil {
		return err
	}
	_, err = client.ListTables(ctx, &awssdk.ListTablesInput{
		Limit: aws.Int32(1),
	})
	if err != nil {
		return fmt.Errorf("connect to DynamoDB (%s): %w", d.region, err)
	}
	return nil
}

func (d *DynamoDB) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = d.baseContext()
	}
	client, _, err := d.clientForRegion(ctx, d.region)
	if err != nil {
		return err
	}
	_, err = client.ListTables(ctx, &awssdk.ListTablesInput{
		Limit: aws.Int32(1),
	})
	return err
}

func (d *DynamoDB) Close() error {
	d.mu.Lock()
	d.closed = true
	cancel := d.opCancel
	d.clients = make(map[string]*awssdk.Client)
	d.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	return nil
}

func (d *DynamoDB) Capabilities() database.Capabilities {
	return database.Capabilities{
		Engine:      database.DriverDynamoDB,
		DisplayName: "DynamoDB",
		Dialect: database.Dialect{
			Name:                 "partiql",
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

func (d *DynamoDB) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (d *DynamoDB) Placeholder(_ int) string {
	return "?"
}

func (d *DynamoDB) PaginationClause(limit, offset int) (string, error) {
	if limit < 0 || offset < 0 {
		return "", fmt.Errorf("invalid pagination limit=%d offset=%d", limit, offset)
	}
	return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset), nil
}

func (d *DynamoDB) GetDatabaseInfo() (database.Info, error) {
	version := "AWS"
	if d.endpoint != "" {
		version = "Local"
	}
	return database.Info{
		Engine:   "DynamoDB",
		Version:  version,
		Database: d.region,
	}, nil
}

func (d *DynamoDB) GetSchemas() ([]string, error) {
	regions := make([]string, 0, len(commonAWSRegions)+1)
	regions = append(regions, d.region)
	for _, r := range commonAWSRegions {
		if r == d.region {
			continue
		}
		regions = append(regions, r)
	}
	return regions, nil
}

func (d *DynamoDB) GetCollections(schema ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	targetRegion := d.region
	if len(schema) > 0 && strings.TrimSpace(schema[0]) != "" {
		targetRegion = strings.TrimSpace(schema[0])
	}
	client, _, err := d.clientForRegion(ctx, targetRegion)
	if err != nil {
		return nil, err
	}

	var tables []string
	var lastEvaluated *string
	for {
		out, err := client.ListTables(ctx, &awssdk.ListTablesInput{
			ExclusiveStartTableName: lastEvaluated,
		})
		if err != nil {
			return nil, err
		}
		tables = append(tables, out.TableNames...)
		if out.LastEvaluatedTableName == nil || *out.LastEvaluatedTableName == "" {
			break
		}
		lastEvaluated = out.LastEvaluatedTableName
	}
	sort.Strings(tables)
	return tables, nil
}

func (d *DynamoDB) ListObjects(
	ctx context.Context,
	filter database.ObjectFilter,
) ([]database.DatabaseObject, error) {
	if ctx == nil {
		ctx = d.baseContext()
	}
	opCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	targetRegion := d.resolveRegion(filter.Schema)
	tables, err := d.GetCollections(targetRegion)
	if err != nil {
		return nil, err
	}
	client, _, err := d.clientForRegion(opCtx, targetRegion)
	if err != nil {
		return nil, err
	}

	search := strings.ToLower(strings.TrimSpace(filter.Search))
	objects := make([]database.DatabaseObject, 0, len(tables))
	for _, name := range tables {
		if search != "" && !strings.Contains(strings.ToLower(name), search) {
			continue
		}
		desc := "table"
		if out, descErr := client.DescribeTable(opCtx, &awssdk.DescribeTableInput{
			TableName: aws.String(name),
		}); descErr == nil && out.Table != nil {
			var parts []string
			for _, ks := range out.Table.KeySchema {
				if ks.AttributeName == nil {
					continue
				}
				if ks.KeyType == types.KeyTypeHash {
					parts = append(parts, "PK: "+*ks.AttributeName)
				} else if ks.KeyType == types.KeyTypeRange {
					parts = append(parts, "SK: "+*ks.AttributeName)
				}
			}
			if out.Table.ItemCount != nil {
				parts = append(parts, fmt.Sprintf("%s items", formatCount(*out.Table.ItemCount)))
			}
			if len(parts) > 0 {
				desc = strings.Join(parts, " · ")
			}
		}
		objects = append(objects, database.DatabaseObject{
			Reference: database.ObjectReference{
				Kind:   database.ObjectKindTable,
				Schema: targetRegion,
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

func (d *DynamoDB) GetObjectDetail(
	_ context.Context,
	reference database.ObjectReference,
) (database.ObjectDetail, error) {
	table := database.Table{Schema: d.resolveRegion(reference.Schema), Name: reference.Name}
	cols, _ := d.GetCollectionStructures(table)
	ddl, _ := d.GetTableDDL(table)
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

func formatCount(n int64) string {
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

func dynamoScalarType(t types.ScalarAttributeType) string {
	switch t {
	case types.ScalarAttributeTypeS:
		return "string"
	case types.ScalarAttributeTypeN:
		return "number"
	case types.ScalarAttributeTypeB:
		return "binary"
	default:
		return "string"
	}
}

func attrValueTypeName(v types.AttributeValue) string {
	switch v.(type) {
	case *types.AttributeValueMemberS:
		return "string"
	case *types.AttributeValueMemberN:
		return "number"
	case *types.AttributeValueMemberBOOL:
		return "bool"
	case *types.AttributeValueMemberB:
		return "binary"
	case *types.AttributeValueMemberM:
		return "map"
	case *types.AttributeValueMemberL:
		return "list"
	case *types.AttributeValueMemberSS, *types.AttributeValueMemberNS, *types.AttributeValueMemberBS:
		return "set"
	case *types.AttributeValueMemberNULL:
		return "null"
	default:
		return "string"
	}
}

func decodeAttributeValue(v types.AttributeValue) interface{} {
	switch typed := v.(type) {
	case *types.AttributeValueMemberS:
		return typed.Value
	case *types.AttributeValueMemberN:
		if i, err := strconv.ParseInt(typed.Value, 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(typed.Value, 64); err == nil {
			return f
		}
		return typed.Value
	case *types.AttributeValueMemberBOOL:
		return typed.Value
	case *types.AttributeValueMemberNULL:
		return nil
	case *types.AttributeValueMemberB:
		return base64.StdEncoding.EncodeToString(typed.Value)
	case *types.AttributeValueMemberSS:
		encoded, _ := json.Marshal(typed.Value)
		return string(encoded)
	case *types.AttributeValueMemberNS:
		encoded, _ := json.Marshal(typed.Value)
		return string(encoded)
	case *types.AttributeValueMemberM:
		plain := make(map[string]interface{}, len(typed.Value))
		for k, sub := range typed.Value {
			plain[k] = decodeNestedAttributeValue(sub)
		}
		encoded, _ := json.Marshal(plain)
		return string(encoded)
	case *types.AttributeValueMemberL:
		arr := make([]interface{}, len(typed.Value))
		for i, sub := range typed.Value {
			arr[i] = decodeNestedAttributeValue(sub)
		}
		encoded, _ := json.Marshal(arr)
		return string(encoded)
	default:
		return nil
	}
}

func decodeNestedAttributeValue(v types.AttributeValue) interface{} {
	switch typed := v.(type) {
	case *types.AttributeValueMemberS:
		return typed.Value
	case *types.AttributeValueMemberN:
		if i, err := strconv.ParseInt(typed.Value, 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(typed.Value, 64); err == nil {
			return f
		}
		return typed.Value
	case *types.AttributeValueMemberBOOL:
		return typed.Value
	case *types.AttributeValueMemberNULL:
		return nil
	case *types.AttributeValueMemberB:
		return base64.StdEncoding.EncodeToString(typed.Value)
	case *types.AttributeValueMemberSS:
		return typed.Value
	case *types.AttributeValueMemberNS:
		return typed.Value
	case *types.AttributeValueMemberM:
		plain := make(map[string]interface{}, len(typed.Value))
		for k, sub := range typed.Value {
			plain[k] = decodeNestedAttributeValue(sub)
		}
		return plain
	case *types.AttributeValueMemberL:
		arr := make([]interface{}, len(typed.Value))
		for i, sub := range typed.Value {
			arr[i] = decodeNestedAttributeValue(sub)
		}
		return arr
	default:
		return nil
	}
}

func itemToRow(item map[string]types.AttributeValue) map[string]interface{} {
	row := make(map[string]interface{}, len(item))
	for k, v := range item {
		row[k] = decodeAttributeValue(v)
	}
	return row
}

func buildStructures(desc *types.TableDescription, items []map[string]types.AttributeValue) database.Structures {
	attrTypes := make(map[string]string)
	primaryKeys := make(map[string]bool)
	sortKeys := make(map[string]bool)
	var keyOrder []string

	if desc != nil {
		for _, ad := range desc.AttributeDefinitions {
			if ad.AttributeName != nil {
				attrTypes[*ad.AttributeName] = dynamoScalarType(ad.AttributeType)
			}
		}
		for _, ks := range desc.KeySchema {
			if ks.AttributeName == nil {
				continue
			}
			name := *ks.AttributeName
			keyOrder = append(keyOrder, name)
			if ks.KeyType == types.KeyTypeHash {
				primaryKeys[name] = true
			} else if ks.KeyType == types.KeyTypeRange {
				sortKeys[name] = true
			}
		}
	}

	seen := make(map[string]bool)
	otherNames := make([]string, 0)
	for _, item := range items {
		for k, v := range item {
			if _, ok := attrTypes[k]; !ok {
				attrTypes[k] = attrValueTypeName(v)
			}
			if !primaryKeys[k] && !sortKeys[k] && !seen[k] {
				seen[k] = true
				otherNames = append(otherNames, k)
			}
		}
	}
	sort.Strings(otherNames)

	ordered := append([]string{}, keyOrder...)
	ordered = append(ordered, otherNames...)

	structures := make(database.Structures, 0, len(ordered))
	for _, name := range ordered {
		dt := attrTypes[name]
		if dt == "" {
			dt = "string"
		}
		native := dt
		if primaryKeys[name] {
			native = "PK · " + dt
		} else if sortKeys[name] {
			native = "SK · " + dt
		}
		structures = append(structures, database.Structure{
			Name:       name,
			DataType:   dt,
			NativeType: native,
			Nullable:   !primaryKeys[name] && !sortKeys[name],
			IsPrimary:  primaryKeys[name] || sortKeys[name],
		})
	}
	return structures
}

func (d *DynamoDB) describeTable(ctx context.Context, client *awssdk.Client, tableName string) (*types.TableDescription, error) {
	out, err := client.DescribeTable(ctx, &awssdk.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		return nil, err
	}
	return out.Table, nil
}

func (d *DynamoDB) GetCollectionStructures(table database.Table) (database.Structures, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return nil, err
	}
	desc, err := d.describeTable(ctx, client, table.Name)
	if err != nil {
		return nil, err
	}
	scanOut, _ := client.Scan(ctx, &awssdk.ScanInput{
		TableName: aws.String(table.Name),
		Limit:     aws.Int32(defaultSampleSize),
	})
	var items []map[string]types.AttributeValue
	if scanOut != nil {
		items = scanOut.Items
	}
	return buildStructures(desc, items), nil
}

func (d *DynamoDB) GetIndices(table database.Table) (database.Indices, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return nil, err
	}
	desc, err := d.describeTable(ctx, client, table.Name)
	if err != nil {
		return nil, err
	}

	indices := make(database.Indices, 0)
	if len(desc.KeySchema) > 0 {
		cols := formatKeySchema(desc.KeySchema)
		indices = append(indices, database.Index{
			Name:      "PRIMARY KEY",
			Columns:   cols,
			IsUnique:  true,
			IsPrimary: true,
			Algorithm: "Partition/Sort",
		})
	}
	for _, gsi := range desc.GlobalSecondaryIndexes {
		name := aws.ToString(gsi.IndexName)
		proj := "ALL"
		if gsi.Projection != nil && gsi.Projection.ProjectionType != "" {
			proj = string(gsi.Projection.ProjectionType)
		}
		indices = append(indices, database.Index{
			Name:      name,
			Columns:   formatKeySchema(gsi.KeySchema),
			IsUnique:  false,
			IsPrimary: false,
			Algorithm: "GSI · " + proj,
		})
	}
	for _, lsi := range desc.LocalSecondaryIndexes {
		name := aws.ToString(lsi.IndexName)
		proj := "ALL"
		if lsi.Projection != nil && lsi.Projection.ProjectionType != "" {
			proj = string(lsi.Projection.ProjectionType)
		}
		indices = append(indices, database.Index{
			Name:      name,
			Columns:   formatKeySchema(lsi.KeySchema),
			IsUnique:  false,
			IsPrimary: false,
			Algorithm: "LSI · " + proj,
		})
	}
	return indices, nil
}

func formatKeySchema(ks []types.KeySchemaElement) []string {
	cols := make([]string, 0, len(ks))
	for _, elem := range ks {
		name := aws.ToString(elem.AttributeName)
		if elem.KeyType == types.KeyTypeHash {
			cols = append(cols, name+" (PK)")
		} else if elem.KeyType == types.KeyTypeRange {
			cols = append(cols, name+" (SK)")
		} else {
			cols = append(cols, name)
		}
	}
	return cols
}

func (d *DynamoDB) scanItems(
	ctx context.Context,
	client *awssdk.Client,
	tableName string,
	maxItems int,
) ([]map[string]types.AttributeValue, error) {
	if maxItems <= 0 {
		maxItems = defaultMaxScanItems
	}
	items := make([]map[string]types.AttributeValue, 0)
	var startKey map[string]types.AttributeValue
	for len(items) < maxItems {
		remaining := maxItems - len(items)
		pageLimit := int32(remaining)
		if pageLimit > 500 {
			pageLimit = 500
		}
		out, err := client.Scan(ctx, &awssdk.ScanInput{
			TableName:         aws.String(tableName),
			ExclusiveStartKey: startKey,
			Limit:             aws.Int32(pageLimit),
		})
		if err != nil {
			return nil, err
		}
		items = append(items, out.Items...)
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	return items, nil
}

func (d *DynamoDB) CountCollectionData(table database.Table) (int, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return 0, err
	}
	if len(table.Filters) == 0 {
		if desc, descErr := d.describeTable(ctx, client, table.Name); descErr == nil && desc != nil && desc.ItemCount != nil {
			return int(*desc.ItemCount), nil
		}
	}
	items, err := d.scanItems(ctx, client, table.Name, defaultMaxScanItems)
	if err != nil {
		return 0, err
	}
	matched := 0
	for _, item := range items {
		if matchesAllFilters(itemToRow(item), table.Filters) {
			matched++
		}
	}
	return matched, nil
}

func (d *DynamoDB) GetCollectionData(table database.Table) (database.Structures, []map[string]interface{}, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return nil, nil, err
	}
	desc, _ := d.describeTable(ctx, client, table.Name)

	offset := table.Offset
	if offset < 0 {
		offset = 0
	}
	limit := table.Limit
	if limit <= 0 {
		limit = 100
	}

	scanCap := defaultMaxScanItems
	if len(table.Filters) == 0 && len(table.Sorts) == 0 && offset+limit < scanCap {
		scanCap = offset + limit
	}
	items, err := d.scanItems(ctx, client, table.Name, scanCap)
	if err != nil {
		return nil, nil, err
	}
	structures := buildStructures(desc, items)

	rows := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		row := itemToRow(item)
		if matchesAllFilters(row, table.Filters) {
			rows = append(rows, row)
		}
	}
	sortRows(rows, table.Sorts)

	if offset >= len(rows) {
		return structures, []map[string]interface{}{}, nil
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	return structures, rows[offset:end], nil
}

func matchesAllFilters(row map[string]interface{}, filters []database.Filter) bool {
	for _, filter := range filters {
		val := row[filter.Column]
		switch filter.Operator {
		case database.FilterIsNull:
			if val != nil {
				return false
			}
			continue
		case database.FilterIsNotNull:
			if val == nil {
				return false
			}
			continue
		}
		if val == nil {
			return false
		}
		actual := fmt.Sprint(val)
		target := fmt.Sprint(filter.Value)
		switch filter.Operator {
		case database.FilterEqual:
			if actual != target {
				return false
			}
		case database.FilterNotEqual:
			if actual == target {
				return false
			}
		case database.FilterContains:
			if !strings.Contains(strings.ToLower(actual), strings.ToLower(target)) {
				return false
			}
		case database.FilterGreaterThan, database.FilterLessThan, database.FilterGreaterEqual, database.FilterLessEqual:
			af, errA := strconv.ParseFloat(actual, 64)
			bf, errB := strconv.ParseFloat(target, 64)
			if errA == nil && errB == nil {
				switch filter.Operator {
				case database.FilterGreaterThan:
					if !(af > bf) {
						return false
					}
				case database.FilterLessThan:
					if !(af < bf) {
						return false
					}
				case database.FilterGreaterEqual:
					if !(af >= bf) {
						return false
					}
				case database.FilterLessEqual:
					if !(af <= bf) {
						return false
					}
				}
			} else {
				switch filter.Operator {
				case database.FilterGreaterThan:
					if !(actual > target) {
						return false
					}
				case database.FilterLessThan:
					if !(actual < target) {
						return false
					}
				case database.FilterGreaterEqual:
					if !(actual >= target) {
						return false
					}
				case database.FilterLessEqual:
					if !(actual <= target) {
						return false
					}
				}
			}
		}
	}
	return true
}

func sortRows(rows []map[string]interface{}, sorts []database.Sort) {
	if len(sorts) == 0 || len(rows) <= 1 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, s := range sorts {
			a, b := rows[i][s.Column], rows[j][s.Column]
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

func normalizeWritePayload(data map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(data))
	for k, v := range data {
		if str, ok := v.(string); ok {
			trimmed := strings.TrimSpace(str)
			if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
				(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
				var parsed interface{}
				if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
					out[k] = parsed
					continue
				}
			}
		}
		out[k] = v
	}
	return out
}

func (d *DynamoDB) InsertRow(table database.Table, data map[string]interface{}) error {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return err
	}
	item, err := attributevalue.MarshalMap(normalizeWritePayload(data))
	if err != nil {
		return fmt.Errorf("marshal DynamoDB item: %w", err)
	}
	_, err = client.PutItem(ctx, &awssdk.PutItemInput{
		TableName: aws.String(table.Name),
		Item:      item,
	})
	return err
}

func (d *DynamoDB) UpdateRow(table database.Table, data map[string]interface{}, _ string) error {
	return d.InsertRow(table, data)
}

func (d *DynamoDB) DeleteRow(table database.Table, primaryKey string, primaryValue interface{}) error {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return err
	}
	pk := primaryKey
	if pk == "" {
		if desc, descErr := d.describeTable(ctx, client, table.Name); descErr == nil && desc != nil {
			for _, ks := range desc.KeySchema {
				if ks.KeyType == types.KeyTypeHash && ks.AttributeName != nil {
					pk = *ks.AttributeName
					break
				}
			}
		}
	}
	if pk == "" {
		return errors.New("DynamoDB partition key is required for delete")
	}
	keyVal, err := attributevalue.Marshal(primaryValue)
	if err != nil {
		return fmt.Errorf("marshal DynamoDB key: %w", err)
	}
	_, err = client.DeleteItem(ctx, &awssdk.DeleteItemInput{
		TableName: aws.String(table.Name),
		Key:       map[string]types.AttributeValue{pk: keyVal},
	})
	return err
}

// IsWriteStatement returns true when a PartiQL statement mutates DynamoDB items.
func IsWriteStatement(stmt string) bool {
	trimmed := strings.TrimSpace(stmt)
	upper := strings.ToUpper(trimmed)
	return !strings.HasPrefix(upper, "SELECT ") && !strings.HasPrefix(upper, "SELECT\t") && !strings.HasPrefix(upper, "SELECT\n")
}

func (d *DynamoDB) ExecuteQuery(
	ctx context.Context,
	query string,
	options database.QueryOptions,
) (database.QueryResult, error) {
	if ctx == nil {
		ctx = d.baseContext()
	}
	client, _, err := d.clientForRegion(ctx, d.region)
	if err != nil {
		return database.QueryResult{}, err
	}

	rowLimit := options.MaxRows
	if rowLimit <= 0 {
		rowLimit = database.DefaultQueryResultLimit
	}

	stmt := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	if stmt == "" {
		return database.QueryResult{}, errors.New("empty PartiQL statement")
	}

	var allItems []map[string]types.AttributeValue
	var nextToken *string
	truncated := false
	for {
		out, err := client.ExecuteStatement(ctx, &awssdk.ExecuteStatementInput{
			Statement: aws.String(stmt),
			NextToken: nextToken,
		})
		if err != nil {
			return database.QueryResult{}, err
		}
		allItems = append(allItems, out.Items...)
		if len(allItems) >= rowLimit {
			allItems = allItems[:rowLimit]
			if out.NextToken != nil && *out.NextToken != "" {
				truncated = true
			}
			break
		}
		if out.NextToken == nil || *out.NextToken == "" {
			break
		}
		nextToken = out.NextToken
	}

	if len(allItems) == 0 {
		return database.QueryResult{
			Columns:  []string{"result"},
			Rows:     []map[string]interface{}{{"result": "OK"}},
			RowLimit: rowLimit,
		}, nil
	}

	structures := buildStructures(nil, allItems)
	columns := make([]string, 0, len(structures))
	for _, s := range structures {
		columns = append(columns, s.Name)
	}
	rows := make([]map[string]interface{}, 0, len(allItems))
	for _, item := range allItems {
		rows = append(rows, itemToRow(item))
	}
	return database.QueryResult{
		Columns:   columns,
		Rows:      rows,
		Truncated: truncated,
		RowLimit:  rowLimit,
	}, nil
}

func (d *DynamoDB) ExportTable(
	ctx context.Context,
	request database.TableExportRequest,
	writer io.Writer,
) (database.ExportStats, error) {
	if ctx == nil {
		ctx = d.baseContext()
	}
	structures, rows, err := d.GetCollectionData(database.Table{
		Schema:  request.Table.Schema,
		Name:    request.Table.Name,
		Filters: request.Table.Filters,
		Sorts:   request.Table.Sorts,
		Limit:   defaultMaxScanItems,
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

func (d *DynamoDB) CreateTable(table database.Table, columns []database.ColumnDefinition) error {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return err
	}
	pkName := "id"
	pkType := types.ScalarAttributeTypeS
	for _, col := range columns {
		if col.PrimaryKey && strings.TrimSpace(col.Name) != "" {
			pkName = strings.TrimSpace(col.Name)
			if strings.EqualFold(col.Type, "number") || strings.EqualFold(col.Type, "int") {
				pkType = types.ScalarAttributeTypeN
			}
			break
		}
	}
	_, err = client.CreateTable(ctx, &awssdk.CreateTableInput{
		TableName:   aws.String(table.Name),
		BillingMode: types.BillingModePayPerRequest,
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(pkName), KeyType: types.KeyTypeHash},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(pkName), AttributeType: pkType},
		},
	})
	return err
}

func (d *DynamoDB) DropTable(table database.Table) error {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return err
	}
	_, err = client.DeleteTable(ctx, &awssdk.DeleteTableInput{
		TableName: aws.String(table.Name),
	})
	return err
}

func (d *DynamoDB) TruncateTable(table database.Table) error {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, _, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return err
	}
	desc, err := d.describeTable(ctx, client, table.Name)
	if err != nil {
		return err
	}
	keyNames := make([]string, 0, len(desc.KeySchema))
	for _, ks := range desc.KeySchema {
		if ks.AttributeName != nil {
			keyNames = append(keyNames, *ks.AttributeName)
		}
	}
	items, err := d.scanItems(ctx, client, table.Name, defaultMaxScanItems)
	if err != nil {
		return err
	}
	for _, item := range items {
		keyMap := make(map[string]types.AttributeValue, len(keyNames))
		for _, k := range keyNames {
			if val, ok := item[k]; ok {
				keyMap[k] = val
			}
		}
		if len(keyMap) == 0 {
			continue
		}
		if _, err := client.DeleteItem(ctx, &awssdk.DeleteItemInput{
			TableName: aws.String(table.Name),
			Key:       keyMap,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (d *DynamoDB) GetTableDDL(table database.Table) (string, error) {
	ctx, cancel := context.WithTimeout(d.baseContext(), defaultTimeout)
	defer cancel()

	client, region, err := d.clientForRegion(ctx, table.Schema)
	if err != nil {
		return "", err
	}
	desc, err := d.describeTable(ctx, client, table.Name)
	if err != nil {
		return "", err
	}
	spec := map[string]interface{}{
		"Region":               region,
		"TableName":            aws.ToString(desc.TableName),
		"TableStatus":          string(desc.TableStatus),
		"ItemCount":            aws.ToInt64(desc.ItemCount),
		"TableSizeBytes":       aws.ToInt64(desc.TableSizeBytes),
		"KeySchema":            desc.KeySchema,
		"AttributeDefinitions": desc.AttributeDefinitions,
	}
	if desc.BillingModeSummary != nil {
		spec["BillingMode"] = string(desc.BillingModeSummary.BillingMode)
	}
	if len(desc.GlobalSecondaryIndexes) > 0 {
		spec["GlobalSecondaryIndexes"] = desc.GlobalSecondaryIndexes
	}
	if len(desc.LocalSecondaryIndexes) > 0 {
		spec["LocalSecondaryIndexes"] = desc.LocalSecondaryIndexes
	}
	encoded, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (d *DynamoDB) GetDataTypes() []database.DataType {
	return []database.DataType{
		{Name: "string", Category: "DynamoDB", Description: "UTF-8 string (S)"},
		{Name: "number", Category: "DynamoDB", Description: "Numeric value (N)"},
		{Name: "bool", Category: "DynamoDB", Description: "Boolean (BOOL)"},
		{Name: "map", Category: "DynamoDB", Description: "Nested JSON object (M)"},
		{Name: "list", Category: "DynamoDB", Description: "Ordered JSON array (L)"},
		{Name: "set", Category: "DynamoDB", Description: "String or Number set (SS / NS)"},
		{Name: "binary", Category: "DynamoDB", Description: "Base64-encoded binary data (B)"},
	}
}
