package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"rollingthunder/pkg/application"
	"rollingthunder/pkg/database"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

const (
	defaultPostgresMaxConns        int32 = 8
	defaultPostgresMinConns        int32 = 1
	defaultPostgresMaxConnLifetime       = 5 * time.Minute
	defaultPostgresMaxConnIdleTime       = 2 * time.Minute
	postgresStructureCacheTTL            = 15 * time.Second
	fastEstimatedCountThreshold    int64 = 100000
)

type cachedPostgresColumns struct {
	columns   Columns
	expiresAt time.Time
}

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

type Postgres struct {
	cfg           Config
	ctx           context.Context
	conn          *sqlx.DB
	pool          *pgxpool.Pool
	engine        string
	structCacheMu sync.RWMutex
	structCache   map[string]cachedPostgresColumns
}

func NewPostgres(ctx context.Context, cfg Config) *Postgres {
	return &Postgres{
		cfg:         cfg,
		ctx:         ctx,
		engine:      "PostgreSQL",
		structCache: make(map[string]cachedPostgresColumns),
	}
}

func applyPostgresTLSServerName(
	config *pgxpool.Config,
	serverName string,
) {
	serverName = strings.TrimSpace(serverName)
	if config == nil || serverName == "" {
		return
	}
	if config.ConnConfig.TLSConfig != nil {
		config.ConnConfig.TLSConfig = config.ConnConfig.TLSConfig.Clone()
		config.ConnConfig.TLSConfig.ServerName = serverName
	}
	for _, fallback := range config.ConnConfig.Fallbacks {
		if fallback.TLSConfig == nil {
			continue
		}
		fallback.TLSConfig = fallback.TLSConfig.Clone()
		fallback.TLSConfig.ServerName = serverName
	}
}

func quotePostgresConfigValue(value string) string {
	escaped := strings.NewReplacer(
		`\`, `\\`,
		`'`, `\'`,
	).Replace(value)
	return "'" + escaped + "'"
}

func buildPostgresPoolConfig(config Config) (*pgxpool.Config, error) {
	sslMode := strings.TrimSpace(config.SSLMode)
	if sslMode == "" {
		sslMode = database.DefaultSSLMode
	}
	host := strings.TrimSpace(config.Host)
	if host == "" {
		host = database.DefaultHost
	}
	port := strings.TrimSpace(config.Port)
	if port == "" {
		port = database.DefaultPostgresPort
	}

	setting := func(name string, value string) string {
		return name + "=" + quotePostgresConfigValue(value)
	}
	dsn := []string{
		setting("dbname", config.Db),
		setting("application_name", application.DatabaseClientName),
		setting("sslmode", sslMode),
		setting("host", host),
		setting("port", port),
	}
	if config.SSLRootCert != "" {
		dsn = append(dsn, setting("sslrootcert", config.SSLRootCert))
	}
	if config.SSLCert != "" {
		dsn = append(dsn, setting("sslcert", config.SSLCert))
	}
	if config.SSLKey != "" {
		dsn = append(dsn, setting("sslkey", config.SSLKey))
	}
	if config.User != "" {
		dsn = append(dsn, setting("user", config.User))
	}
	if config.Password != "" {
		dsn = append(dsn, setting("password", config.Password))
	}

	poolConfig, err := pgxpool.ParseConfig(strings.Join(dsn, " "))
	if err != nil {
		return nil, err
	}
	poolConfig.MaxConns = defaultPostgresMaxConns
	poolConfig.MinConns = defaultPostgresMinConns
	poolConfig.MaxConnLifetime = defaultPostgresMaxConnLifetime
	poolConfig.MaxConnIdleTime = defaultPostgresMaxConnIdleTime
	applyPostgresTLSServerName(poolConfig, config.TLSServerName)
	return poolConfig, nil
}

func (p *Postgres) Connect(ctx context.Context) error {
	if p.cfg.Db == "" {
		return errors.New("database is not exists")
	}
	if ctx == nil {
		ctx = p.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}

	poolConfig, err := buildPostgresPoolConfig(p.cfg)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return err
	}

	p.pool = pool
	p.conn = sqlx.NewDb(stdlib.OpenDBFromPool(pool), "pgx")
	p.ctx = context.WithoutCancel(ctx)
	return nil
}

func (p *Postgres) Close() error {
	var closeErr error
	if p.conn != nil {
		closeErr = p.conn.Close()
		p.conn = nil
	}
	if p.pool != nil {
		p.pool.Close()
		p.pool = nil
	}
	return closeErr
}

func (p *Postgres) Ping(ctx context.Context) error {
	if p.conn == nil {
		return fmt.Errorf("PostgreSQL connection is not open")
	}
	return p.conn.PingContext(ctx)
}

func (p *Postgres) GetCollections(schema ...string) ([]string, error) {
	var targetSchema string
	if len(schema) > 0 {
		targetSchema = schema[0]
	}

	var tables []string
	query := `
		SELECT 
			c.relname AS table_name
		FROM 
			pg_class c
		JOIN 
			pg_namespace n ON c.relnamespace = n.oid
		WHERE 
			n.nspname = $1
			AND c.relkind = 'r' 
		ORDER BY 
			c.oid`
	err := p.conn.Select(&tables, query, targetSchema)
	return tables, err
}

func (p *Postgres) GetSchemas() ([]string, error) {
	var schemas []string
	query := `
		SELECT schema_name
		FROM information_schema.schemata
		WHERE schema_name NOT IN ('pg_catalog', 'information_schema')
		ORDER BY schema_name
	`
	err := p.conn.Select(&schemas, query)

	return schemas, err
}

func (p *Postgres) GetIndices(table database.Table) (database.Indices, error) {
	const query = `
	SELECT
		i.relname AS index_name,
		a.attname AS column_name,
		ix.indisunique AS is_unique,
		ix.indisprimary AS is_primary,
		am.amname AS algorithm
	FROM
		pg_class t
		JOIN pg_index ix ON t.oid = ix.indrelid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_am am ON i.relam = am.oid
		JOIN unnest(ix.indkey) WITH ORDINALITY AS cols(attnum, ord) ON TRUE
		JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = cols.attnum
	WHERE
		t.oid = $1::regclass
	ORDER BY
		i.relname, cols.ord;
	`

	ref := quotePostgresQualifiedIdentifier(table.Schema, table.Name)

	var indices Indices
	err := p.conn.Select(&indices, query, ref)
	if err != nil {
		return nil, err
	}

	indexMap := map[string]*database.Index{}
	for _, index := range indices {
		idx, ok := indexMap[index.IndexName]
		if !ok {
			idx = &database.Index{
				Name:      index.IndexName,
				IsUnique:  index.IsUnique,
				IsPrimary: index.IsPrimary,
				Algorithm: index.Algorithm,
			}
			indexMap[index.IndexName] = idx
		}
		idx.Columns = append(idx.Columns, index.ColumnName)
	}

	var result database.Indices
	for _, idx := range indexMap {
		result = append(result, *idx)
	}

	return result, nil
}

func (p *Postgres) GetConstraints(table database.Table) (Constraints, error) {
	const query = `
		SELECT
			a.attname AS column,
			c.contype::text AS type,
			foreign_namespace.nspname AS foreign_schema,
			foreign_table.relname AS foreign_table,
			CASE
				WHEN c.contype = 'f' THEN foreign_attribute.attname
			END AS foreign_column
		FROM pg_constraint c
		JOIN unnest(c.conkey) WITH ORDINALITY AS local_key(attnum, ord) ON TRUE
		JOIN pg_attribute a
			ON a.attrelid = c.conrelid
			AND a.attnum = local_key.attnum
		LEFT JOIN pg_class foreign_table
			ON c.contype = 'f'
			AND foreign_table.oid = c.confrelid
		LEFT JOIN pg_namespace foreign_namespace
			ON foreign_namespace.oid = foreign_table.relnamespace
		LEFT JOIN unnest(c.confkey) WITH ORDINALITY AS foreign_key(attnum, ord)
			ON foreign_key.ord = local_key.ord
		LEFT JOIN pg_attribute foreign_attribute
			ON foreign_attribute.attrelid = c.confrelid
			AND foreign_attribute.attnum = foreign_key.attnum
		WHERE c.conrelid = $1::regclass
			AND c.contype IN ('p', 'u', 'f')
		ORDER BY c.oid, local_key.ord`

	var out []Constraint
	ref := quotePostgresQualifiedIdentifier(table.Schema, table.Name)
	err := p.conn.Select(&out, query, ref)

	return out, err
}

func postgresStructureCacheKey(table database.Table) string {
	return table.Schema + "\x00" + table.Name
}

func (p *Postgres) invalidateStructureCache(schema, name string) {
	p.structCacheMu.Lock()
	defer p.structCacheMu.Unlock()
	if p.structCache == nil {
		return
	}
	if schema == "" && name == "" {
		clear(p.structCache)
		return
	}
	delete(p.structCache, schema+"\x00"+name)
}

func (p *Postgres) cacheCollectionStructures(table database.Table, cols Columns) {
	copied := make(Columns, len(cols))
	copy(copied, cols)
	p.structCacheMu.Lock()
	if p.structCache == nil {
		p.structCache = make(map[string]cachedPostgresColumns)
	}
	p.structCache[postgresStructureCacheKey(table)] = cachedPostgresColumns{
		columns:   copied,
		expiresAt: time.Now().Add(postgresStructureCacheTTL),
	}
	p.structCacheMu.Unlock()
}

func (p *Postgres) getCollectionStructuresCached(table database.Table) (Columns, error) {
	key := postgresStructureCacheKey(table)
	p.structCacheMu.RLock()
	entry, ok := p.structCache[key]
	p.structCacheMu.RUnlock()
	if ok && time.Now().Before(entry.expiresAt) {
		copied := make(Columns, len(entry.columns))
		copy(copied, entry.columns)
		return copied, nil
	}
	cols, err := p.getCollectionStructures(table)
	if err != nil {
		return nil, err
	}
	p.cacheCollectionStructures(table, cols)
	return cols, nil
}

func (p *Postgres) getCollectionStructures(table database.Table) (Columns, error) {
	const query = `SELECT
			a.attname AS column_name,
			CASE
				WHEN t.typtype = 'e' THEN 'USER-DEFINED'
				WHEN t.typelem <> 0 AND t.typlen = -1 THEN 'ARRAY'
				ELSE format_type(a.atttypid, NULL)
			END AS data_type,
			tn.nspname AS udt_schema,
			t.typname AS udt_name,
			(t.typtype = 'e') AS is_enum,
			CASE WHEN a.attnotnull THEN 'NO' ELSE 'YES' END AS is_nullable,
			CASE
				WHEN a.atttypid IN (1042, 1043) AND a.atttypmod > 4 THEN a.atttypmod - 4
				ELSE NULL
			END AS character_maximum_length,
			CASE
				WHEN a.attgenerated = '' THEN pg_get_expr(ad.adbin, ad.adrelid)
				ELSE NULL
			END AS column_default,
			CASE WHEN a.attidentity IN ('a', 'd') THEN 'YES' ELSE 'NO' END AS is_identity,
			CASE a.attidentity
				WHEN 'a' THEN 'ALWAYS'
				WHEN 'd' THEN 'BY DEFAULT'
				ELSE NULL
			END AS identity_generation,
			CASE WHEN a.attgenerated <> '' THEN 'ALWAYS' ELSE 'NEVER' END AS is_generated,
			CASE
				WHEN a.attgenerated <> '' THEN pg_get_expr(ad.adbin, ad.adrelid)
				ELSE NULL
			END AS generation_expression,
			COALESCE(a.attnum = ANY(pk.indkey), FALSE) AS is_primary
		FROM pg_catalog.pg_class cls
		JOIN pg_catalog.pg_namespace ns
			ON ns.oid = cls.relnamespace
		JOIN pg_catalog.pg_attribute a
			ON a.attrelid = cls.oid
			AND a.attnum > 0
			AND NOT a.attisdropped
		JOIN pg_catalog.pg_type t
			ON t.oid = a.atttypid
		JOIN pg_catalog.pg_namespace tn
			ON tn.oid = t.typnamespace
		LEFT JOIN pg_catalog.pg_attrdef ad
			ON ad.adrelid = a.attrelid
			AND ad.adnum = a.attnum
		LEFT JOIN pg_catalog.pg_index pk
			ON pk.indrelid = cls.oid
			AND pk.indisprimary
		WHERE ns.nspname = $1
			AND cls.relname = $2
		ORDER BY a.attnum`

	var rows Columns
	err := p.conn.Select(&rows, query, table.Schema, table.Name)
	if err != nil {
		return nil, err
	}
	p.cacheCollectionStructures(table, rows)

	return rows, nil
}

func (p *Postgres) GetCollectionStructures(table database.Table) (database.Structures, error) {
	constraints, err := p.GetConstraints(table)
	if err != nil {
		return nil, err
	}

	rows, err := p.getCollectionStructures(table)
	if err != nil {
		return nil, err
	}

	out := make(database.Structures, 0, len(rows))
	for _, r := range rows {
		info := database.Structure{
			Name:     r.ColumnName,
			Length:   r.MaxLength,
			Nullable: r.IsNullable == "YES",
			Default:  r.ColumnDefault,
		}

		applyColumnType(&info, r)
		applyColumnGeneration(&info, r)
		applyColumnConstraints(&info, r.IsPrimary, constraints)
		out = append(out, info)
	}

	return out, nil
}

func applyColumnType(info *database.Structure, column Column) {
	dataType := column.DataType
	if value, exists := Types[dataType]; exists {
		dataType = value
	}
	info.DataType = dataType

	if column.IsEnum {
		info.DataType = "enum"
		info.IsEnum = true
	}

	if column.IsEnum || strings.EqualFold(column.DataType, "USER-DEFINED") {
		if column.UDTSchema != "" {
			typeSchema := column.UDTSchema
			info.TypeSchema = &typeSchema
		}
		if column.UDTName != "" {
			typeName := column.UDTName
			info.TypeName = &typeName
		}
	}
}

func applyColumnGeneration(info *database.Structure, column Column) {
	info.IsAutoInc = isAutoIncrementColumn(column)
	info.IsGenerated = strings.EqualFold(column.IsGenerated, "ALWAYS")
	switch {
	case column.Generation != nil &&
		strings.TrimSpace(*column.Generation) != "":
		info.Generation = strings.TrimSpace(*column.Generation)
	case strings.EqualFold(column.IsIdentity, "YES"):
		info.Generation = "IDENTITY"
		if column.IdentityMode != nil &&
			strings.TrimSpace(*column.IdentityMode) != "" {
			info.Generation += " " +
				strings.ToUpper(strings.TrimSpace(*column.IdentityMode))
		}
	}
}

func applyColumnConstraints(info *database.Structure, isPrimary bool, constraints Constraints) {
	if isPrimary {
		info.IsPrimary = true
		info.IsPrimaryLabel = "PRI"
	}

	for _, constraint := range constraints {
		if constraint.Column != info.Name {
			continue
		}

		switch constraint.Type {
		case "p":
			info.IsPrimary = true
			info.IsPrimaryLabel = "PRI"
		case "u":
			info.IsUnique = true
		case "f":
			if constraint.IsForeign() {
				info.ForeignSchema = constraint.ForeignSchema
				info.ForeignTable = constraint.ForeignTable
				info.ForeignColumn = constraint.ForeignCol

				key := fmt.Sprintf("%s(%s)", *constraint.ForeignTable, *constraint.ForeignCol)
				if constraint.ForeignSchema != nil && *constraint.ForeignSchema != "" {
					key = fmt.Sprintf(
						"%s.%s(%s)",
						*constraint.ForeignSchema,
						*constraint.ForeignTable,
						*constraint.ForeignCol,
					)
				}
				info.ForeignKey = &key
			}
		}
	}
}

func (p *Postgres) GetDatabaseInfo() (database.Info, error) {
	var version, db string
	err := p.conn.Get(&version, "SELECT current_setting('server_version')")
	if err != nil {
		return database.Info{}, err
	}
	err = p.conn.Get(&db, "SELECT current_database()")

	return database.Info{
		Engine:   p.engine,
		Version:  version,
		Database: db,
	}, err
}

func (p *Postgres) CountCollectionData(table database.Table) (int, error) {
	var result int
	var filterClause string
	var args []interface{}
	if len(table.Filters) == 0 {
		var estimated int64
		const estQuery = `SELECT COALESCE(cls.reltuples::bigint, 0)
			FROM pg_catalog.pg_class cls
			JOIN pg_catalog.pg_namespace ns ON ns.oid = cls.relnamespace
			WHERE ns.nspname = $1 AND cls.relname = $2 AND cls.relkind IN ('r', 'p', 'm')`
		if err := p.conn.Get(&estimated, estQuery, table.Schema, table.Name); err == nil &&
			estimated > fastEstimatedCountThreshold {
			return int(estimated), nil
		}
	} else {
		columns, err := p.getCollectionStructuresCached(table)
		if err != nil {
			return 0, err
		}
		filterClause, args, err = buildPostgresFilterClause(
			table.Filters,
			structuresFromColumns(columns),
			1,
		)
		if err != nil {
			return 0, err
		}
	}
	query := fmt.Sprintf(
		"SELECT COUNT(*) FROM %s",
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
	)
	query += filterClause
	err := p.conn.Get(&result, query, args...)
	return result, err
}

func structuresFromColumns(columns Columns) database.Structures {
	structures := make(database.Structures, 0, len(columns))
	for _, column := range columns {
		primaryLabel := ""
		if column.IsPrimary {
			primaryLabel = "PRI"
		}

		structure := database.Structure{
			Name:           column.ColumnName,
			Length:         column.MaxLength,
			Nullable:       column.IsNullable == "YES",
			Default:        column.ColumnDefault,
			IsPrimary:      column.IsPrimary,
			IsPrimaryLabel: primaryLabel,
		}
		applyColumnType(&structure, column)
		applyColumnGeneration(&structure, column)
		structures = append(structures, structure)
	}
	return structures
}

func isAutoIncrementColumn(column Column) bool {
	return strings.EqualFold(column.IsIdentity, "YES") ||
		(column.ColumnDefault != nil &&
			strings.HasPrefix(*column.ColumnDefault, "nextval("))
}

func (p *Postgres) GetCollectionData(table database.Table) (database.Structures, []map[string]interface{}, error) {
	if table.Limit < 0 {
		return nil, nil, fmt.Errorf("table limit cannot be negative")
	}
	if table.Offset < 0 {
		return nil, nil, fmt.Errorf("table offset cannot be negative")
	}

	columns, err := p.getCollectionStructuresCached(table)
	if err != nil {
		return nil, nil, err
	}
	structures := structuresFromColumns(columns)

	orderClause, err := buildPostgresOrderClause(table.Sorts, structures)
	if err != nil {
		return nil, nil, err
	}

	filterClause, args, err := buildPostgresFilterClause(
		table.Filters,
		structures,
		1,
	)
	if err != nil {
		return nil, nil, err
	}

	query := fmt.Sprintf(
		`SELECT * FROM %s`,
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
	)
	query += filterClause
	query += orderClause
	query += fmt.Sprintf(" LIMIT %d OFFSET %d", table.Limit, table.Offset)
	rows, err := p.conn.Queryx(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var results []map[string]interface{}
	for rows.Next() {
		row := make(map[string]interface{})
		if err := rows.MapScan(row); err != nil {
			return nil, nil, fmt.Errorf("error scanning row: %v", err)
		}
		results = append(results, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("error reading rows: %w", err)
	}

	return structures, results, nil
}

// InsertRow inserts a new row into the table
func (p *Postgres) InsertRow(table database.Table, data map[string]interface{}) error {
	if len(data) == 0 {
		return errors.New("no data to insert")
	}

	columns := make([]string, 0, len(data))
	placeholders := make([]string, 0, len(data))
	values := make([]interface{}, 0, len(data))
	i := 1

	for col, val := range data {
		// Skip internal fields
		if col == "id" && val == nil {
			continue
		}
		if col == "_isNew" || strings.HasPrefix(col, "temp_") {
			continue
		}
		columns = append(columns, quotePostgresIdentifier(col))
		placeholders = append(placeholders, fmt.Sprintf("$%d", i))
		values = append(values, val)
		i++
	}

	query := fmt.Sprintf(
		`INSERT INTO %s (%s) VALUES (%s)`,
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
	)

	_, err := p.conn.Exec(query, values...)
	return err
}

// UpdateRow updates an existing row in the table
func (p *Postgres) UpdateRow(table database.Table, data map[string]interface{}, primaryKey string) error {
	if len(data) == 0 {
		return errors.New("no data to update")
	}
	primaryKey = strings.TrimSpace(primaryKey)
	if primaryKey == "" {
		return errors.New("a primary key is required for row updates")
	}

	primaryValue, ok := data[primaryKey]
	if !ok {
		return fmt.Errorf("primary key '%s' not found in data", primaryKey)
	}

	setClauses := make([]string, 0, len(data))
	values := make([]interface{}, 0, len(data))
	i := 1

	for col, val := range data {
		if col == primaryKey {
			continue
		}
		// Skip internal fields
		if col == "_isNew" || strings.HasPrefix(col, "temp_") {
			continue
		}
		setClauses = append(
			setClauses,
			fmt.Sprintf("%s = $%d", quotePostgresIdentifier(col), i),
		)
		values = append(values, val)
		i++
	}
	if len(setClauses) == 0 {
		return errors.New("no mutable columns to update")
	}

	values = append(values, primaryValue)
	query := fmt.Sprintf(
		`UPDATE %s SET %s WHERE %s = $%d`,
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
		strings.Join(setClauses, ", "),
		quotePostgresIdentifier(primaryKey),
		i,
	)

	result, err := p.conn.Exec(query, values...)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf(
			"row update affected %d rows instead of exactly one",
			affected,
		)
	}
	return nil
}

// DeleteRow deletes a row from the table by primary key
func (p *Postgres) DeleteRow(table database.Table, primaryKey string, primaryValue interface{}) error {
	primaryKey = strings.TrimSpace(primaryKey)
	if primaryKey == "" {
		return errors.New("a primary key is required for row deletion")
	}
	query := fmt.Sprintf(
		`DELETE FROM %s WHERE %s = $1`,
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
		quotePostgresIdentifier(primaryKey),
	)

	result, err := p.conn.Exec(query, primaryValue)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf(
			"row deletion affected %d rows instead of exactly one",
			affected,
		)
	}
	return nil
}

type mappedRows interface {
	Next() bool
	Columns() ([]string, error)
	MapScan(dest map[string]interface{}) error
	Err() error
}

func collectQueryResults(rows mappedRows, maxRows int) (database.QueryResult, error) {
	columns, err := rows.Columns()
	if err != nil {
		return database.QueryResult{}, fmt.Errorf("read query result columns: %w", err)
	}
	result := database.QueryResult{
		Rows:     make([]map[string]interface{}, 0),
		RowLimit: maxRows,
		Columns:  columns,
	}

	for rows.Next() {
		if maxRows > 0 && len(result.Rows) >= maxRows {
			result.Truncated = true
			break
		}

		row := make(map[string]interface{})
		if err := rows.MapScan(row); err != nil {
			return database.QueryResult{}, fmt.Errorf("error scanning row: %w", err)
		}
		result.Rows = append(result.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return database.QueryResult{}, fmt.Errorf("error reading query results: %w", err)
	}

	return result, nil
}

type queryContextRunner interface {
	QueryxContext(
		context.Context,
		string,
		...interface{},
	) (*sqlx.Rows, error)
}

func executePostgresQuery(
	ctx context.Context,
	runner queryContextRunner,
	query string,
	options database.QueryOptions,
) (database.QueryResult, error) {
	rows, err := runner.QueryxContext(ctx, query, options.Args...)
	if err != nil {
		return database.QueryResult{}, err
	}
	defer rows.Close()

	return collectQueryResults(rows, options.MaxRows)
}

// ExecuteQuery executes a raw SQL query and returns a bounded result set.
func (p *Postgres) ExecuteQuery(
	ctx context.Context,
	query string,
	options database.QueryOptions,
) (database.QueryResult, error) {
	return executePostgresQuery(ctx, p.conn, query, options)
}

type postgresTransaction struct {
	tx *sqlx.Tx
}

func (transaction *postgresTransaction) ExecuteQuery(
	ctx context.Context,
	query string,
	options database.QueryOptions,
) (database.QueryResult, error) {
	return executePostgresQuery(ctx, transaction.tx, query, options)
}

func (transaction *postgresTransaction) Commit() error {
	return transaction.tx.Commit()
}

func (transaction *postgresTransaction) Rollback() error {
	return transaction.tx.Rollback()
}

func (p *Postgres) BeginTransaction(
	ctx context.Context,
) (database.Transaction, error) {
	transaction, err := p.conn.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &postgresTransaction{tx: transaction}, nil
}

type sqlxExportRows struct {
	rows *sqlx.Rows
}

func (r *sqlxExportRows) Columns() ([]string, error) {
	return r.rows.Columns()
}

func (r *sqlxExportRows) Next() bool {
	return r.rows.Next()
}

func (r *sqlxExportRows) Values() ([]interface{}, error) {
	return r.rows.SliceScan()
}

func (r *sqlxExportRows) Err() error {
	return r.rows.Err()
}

func buildPostgresExportQuery(
	table database.Table,
	scope database.ExportScope,
	structures database.Structures,
) (postgresQuery, error) {
	return buildPostgresExportQueryWithProjection(table, scope, structures, "*")
}

func buildPostgresExportQueryWithProjection(
	table database.Table,
	scope database.ExportScope,
	structures database.Structures,
	projection string,
) (postgresQuery, error) {
	if strings.TrimSpace(table.Schema) == "" || strings.TrimSpace(table.Name) == "" {
		return postgresQuery{}, fmt.Errorf("schema and table are required")
	}
	if strings.TrimSpace(projection) == "" {
		return postgresQuery{}, fmt.Errorf("export projection is required")
	}
	if table.Offset < 0 {
		return postgresQuery{}, fmt.Errorf("table offset cannot be negative")
	}

	orderClause, err := buildPostgresOrderClause(table.Sorts, structures)
	if err != nil {
		return postgresQuery{}, err
	}
	filterClause, args, err := buildPostgresFilterClause(
		table.Filters,
		structures,
		1,
	)
	if err != nil {
		return postgresQuery{}, err
	}

	query := fmt.Sprintf(
		"SELECT %s FROM %s",
		projection,
		quotePostgresQualifiedIdentifier(table.Schema, table.Name),
	)
	query += filterClause
	query += orderClause

	switch scope {
	case database.ExportScopePage:
		if table.Limit <= 0 {
			return postgresQuery{}, fmt.Errorf("current-page export requires a positive table limit")
		}
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", table.Limit, table.Offset)
	case database.ExportScopeSelected:
		if table.Limit <= 0 {
			return postgresQuery{}, fmt.Errorf("selected-row export requires a positive table limit")
		}
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", table.Limit, table.Offset)
	case database.ExportScopeAll:
	default:
		return postgresQuery{}, fmt.Errorf("unsupported table export scope %q", scope)
	}

	return postgresQuery{SQL: query, Args: args}, nil
}

func (p *Postgres) ExportTable(
	ctx context.Context,
	request database.TableExportRequest,
	writer io.Writer,
) (database.ExportStats, error) {
	if err := database.ValidateExportOptions(request.Options); err != nil {
		return database.ExportStats{}, err
	}

	columns, err := p.getCollectionStructures(request.Table)
	if err != nil {
		return database.ExportStats{}, err
	}
	projection := "*"
	insertColumns := columns
	if request.Options.Format == database.ExportFormatSQL {
		insertColumns = postgresInsertableColumns(columns)
		projection, err = postgresSQLLiteralProjection(insertColumns)
		if err != nil {
			return database.ExportStats{}, err
		}
	}

	query, err := buildPostgresExportQueryWithProjection(
		request.Table,
		request.Scope,
		structuresFromColumns(columns),
		projection,
	)
	if err != nil {
		return database.ExportStats{}, err
	}

	rows, err := p.conn.QueryxContext(ctx, query.SQL, query.Args...)
	if err != nil {
		return database.ExportStats{}, err
	}
	defer rows.Close()

	var exportRows database.RowStream = &sqlxExportRows{rows: rows}
	if request.Scope == database.ExportScopeSelected {
		exportRows, err = newSelectedRowStream(
			exportRows,
			request.SelectedRowIndexes,
			request.Table.Limit,
		)
		if err != nil {
			return database.ExportStats{}, err
		}
	}

	if request.Options.Format == database.ExportFormatSQL {
		return writePostgresInsertStreamContext(
			ctx,
			writer,
			exportRows,
			request.Table,
			insertColumns,
			request.Options.SQL,
		)
	}

	return database.WriteExportStreamContext(ctx, writer, exportRows, request.Options)
}

// CreateTable creates a new table in the database
func (p *Postgres) CreateTable(table database.Table, columns []database.ColumnDefinition) error {
	if strings.TrimSpace(table.Name) == "" {
		return errors.New("table name is required")
	}
	schema := strings.TrimSpace(table.Schema)
	if schema == "" {
		schema = "public"
	}

	if len(columns) == 0 {
		return errors.New("at least one column is required")
	}

	colDefs := make([]string, 0, len(columns)+1)
	primaryKeys := make([]string, 0)

	for _, col := range columns {
		name := strings.TrimSpace(col.Name)
		dataType := strings.TrimSpace(col.Type)
		if name == "" {
			continue
		}
		if dataType == "" {
			return fmt.Errorf("data type is required for column %q", name)
		}
		if err := database.ValidateDDLFragment(
			dataType,
			"column data type",
		); err != nil {
			return err
		}
		def := quotePostgresIdentifier(name) + " " + dataType

		if !col.Nullable {
			def += " NOT NULL"
		}

		if strings.TrimSpace(col.Default) != "" {
			if err := database.ValidateDDLFragment(
				col.Default,
				"column default",
			); err != nil {
				return err
			}
			def += " DEFAULT " + strings.TrimSpace(col.Default)
		}

		if col.Unique {
			def += " UNIQUE"
		}

		if col.PrimaryKey {
			primaryKeys = append(
				primaryKeys,
				quotePostgresIdentifier(name),
			)
		}

		colDefs = append(colDefs, def)
	}

	if len(colDefs) == 0 {
		return errors.New("at least one column with a name is required")
	}

	if len(primaryKeys) > 0 {
		colDefs = append(
			colDefs,
			"PRIMARY KEY ("+strings.Join(primaryKeys, ", ")+")",
		)
	}

	query := "CREATE TABLE " +
		quotePostgresQualifiedIdentifier(schema, strings.TrimSpace(table.Name)) +
		" (" + strings.Join(colDefs, ", ") + ")"

	_, err := p.conn.Exec(query)
	if err != nil {
		return fmt.Errorf("failed to create table: %v", err)
	}
	p.invalidateStructureCache(schema, strings.TrimSpace(table.Name))

	return nil
}

// DropTable drops a table from the database
func (p *Postgres) DropTable(table database.Table) error {
	if strings.TrimSpace(table.Name) == "" {
		return errors.New("table name is required")
	}

	schema := strings.TrimSpace(table.Schema)
	if schema == "" {
		schema = "public"
	}

	query := "DROP TABLE IF EXISTS " +
		quotePostgresQualifiedIdentifier(schema, strings.TrimSpace(table.Name))
	_, err := p.conn.Exec(query)
	if err != nil {
		return fmt.Errorf("failed to drop table: %v", err)
	}
	p.invalidateStructureCache(schema, strings.TrimSpace(table.Name))

	return nil
}

// TruncateTable removes all rows from a table
func (p *Postgres) TruncateTable(table database.Table) error {
	if strings.TrimSpace(table.Name) == "" {
		return errors.New("table name is required")
	}

	schema := strings.TrimSpace(table.Schema)
	if schema == "" {
		schema = "public"
	}

	query := "TRUNCATE TABLE " +
		quotePostgresQualifiedIdentifier(schema, strings.TrimSpace(table.Name)) +
		" CASCADE"
	_, err := p.conn.Exec(query)
	if err != nil {
		return fmt.Errorf("failed to truncate table: %v", err)
	}

	return nil
}

// GetDataTypes returns available PostgreSQL data types
func (p *Postgres) GetDataTypes() []database.DataType {
	return []database.DataType{
		// Numeric Types
		{Name: "smallint", Category: "Numeric", Description: "2 bytes, -32768 to 32767"},
		{Name: "integer", Category: "Numeric", Description: "4 bytes, -2147483648 to 2147483647"},
		{Name: "bigint", Category: "Numeric", Description: "8 bytes, large range"},
		{Name: "decimal", Category: "Numeric", Description: "Variable precision"},
		{Name: "numeric", Category: "Numeric", Description: "Variable precision"},
		{Name: "real", Category: "Numeric", Description: "4 bytes floating-point"},
		{Name: "double precision", Category: "Numeric", Description: "8 bytes floating-point"},
		{Name: "smallserial", Category: "Numeric", Description: "Auto-increment 2 bytes"},
		{Name: "serial", Category: "Numeric", Description: "Auto-increment 4 bytes"},
		{Name: "bigserial", Category: "Numeric", Description: "Auto-increment 8 bytes"},

		// Character Types
		{Name: "varchar", Category: "Character", Description: "Variable length with limit"},
		{Name: "char", Category: "Character", Description: "Fixed length, blank padded"},
		{Name: "text", Category: "Character", Description: "Variable unlimited length"},

		// Binary Types
		{Name: "bytea", Category: "Binary", Description: "Binary data"},

		// Date/Time Types
		{Name: "date", Category: "Date/Time", Description: "Date only"},
		{Name: "time", Category: "Date/Time", Description: "Time of day"},
		{Name: "time with time zone", Category: "Date/Time", Description: "Time with timezone"},
		{Name: "timestamp", Category: "Date/Time", Description: "Date and time"},
		{Name: "timestamp with time zone", Category: "Date/Time", Description: "Date and time with timezone"},
		{Name: "interval", Category: "Date/Time", Description: "Time interval"},

		// Boolean
		{Name: "boolean", Category: "Boolean", Description: "true/false"},

		// UUID
		{Name: "uuid", Category: "UUID", Description: "Universally unique identifier"},

		// JSON Types
		{Name: "json", Category: "JSON", Description: "JSON data"},
		{Name: "jsonb", Category: "JSON", Description: "Binary JSON (faster)"},

		// Array Types
		{Name: "integer[]", Category: "Array", Description: "Array of integers"},
		{Name: "text[]", Category: "Array", Description: "Array of text"},

		// Network Types
		{Name: "inet", Category: "Network", Description: "IPv4/IPv6 host address"},
		{Name: "cidr", Category: "Network", Description: "IPv4/IPv6 network"},
		{Name: "macaddr", Category: "Network", Description: "MAC address"},

		// Geometric Types
		{Name: "point", Category: "Geometric", Description: "Point on plane"},
		{Name: "line", Category: "Geometric", Description: "Infinite line"},
		{Name: "box", Category: "Geometric", Description: "Rectangular box"},
		{Name: "circle", Category: "Geometric", Description: "Circle"},

		// Other
		{Name: "money", Category: "Monetary", Description: "Currency amount"},
		{Name: "xml", Category: "XML", Description: "XML data"},
		{Name: "tsquery", Category: "Full Text", Description: "Text search query"},
		{Name: "tsvector", Category: "Full Text", Description: "Text search document"},
	}
}

// GetTableDDL generates CREATE TABLE DDL statement for a table
func (p *Postgres) GetTableDDL(table database.Table) (string, error) {
	if strings.TrimSpace(table.Name) == "" {
		return "", errors.New("table name is required")
	}

	schema := strings.TrimSpace(table.Schema)
	if schema == "" {
		schema = "public"
	}

	// Get columns
	columns, err := p.GetCollectionStructures(table)
	if err != nil {
		return "", fmt.Errorf("failed to get table structure: %v", err)
	}

	if len(columns) == 0 {
		return "", errors.New("table has no columns")
	}

	definitions := make([]string, 0, len(columns)+1)
	primaryKeys := make([]string, 0)
	for _, col := range columns {
		definition := quotePostgresIdentifier(col.Name) + " " + col.DataType
		switch {
		case col.IsGenerated:
			if strings.TrimSpace(col.Generation) == "" {
				return "", fmt.Errorf(
					"generated column %q has no stored expression",
					col.Name,
				)
			}
			definition += " GENERATED ALWAYS AS (" +
				strings.TrimSpace(col.Generation) + ") STORED"
		case strings.HasPrefix(col.Generation, "IDENTITY"):
			mode := strings.TrimSpace(strings.TrimPrefix(
				col.Generation,
				"IDENTITY",
			))
			if mode == "" {
				mode = "BY DEFAULT"
			}
			definition += " GENERATED " + mode + " AS IDENTITY"
		}
		if !col.Nullable {
			definition += " NOT NULL"
		}
		if col.Default != nil &&
			strings.TrimSpace(*col.Default) != "" &&
			!strings.HasPrefix(col.Generation, "IDENTITY") &&
			!col.IsGenerated {
			definition += " DEFAULT " + strings.TrimSpace(*col.Default)
		}
		if col.IsUnique && !col.IsPrimary {
			definition += " UNIQUE"
		}
		definitions = append(definitions, definition)
		if col.IsPrimary {
			primaryKeys = append(
				primaryKeys,
				quotePostgresIdentifier(col.Name),
			)
		}
	}
	if len(primaryKeys) > 0 {
		definitions = append(
			definitions,
			"PRIMARY KEY ("+strings.Join(primaryKeys, ", ")+")",
		)
	}
	return "CREATE TABLE " +
		quotePostgresQualifiedIdentifier(schema, strings.TrimSpace(table.Name)) +
		" (\n    " + strings.Join(definitions, ",\n    ") + "\n);", nil
}
