package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/smlee/database-local-engine/engine/internal/adapters"
	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlsession"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

type MySQLConnector struct {
	querySessions *sqlsession.Manager
	endpoints     ports.ConnectionEndpointResolver
	ssmHostBlocks ssmHostBlocks
}

func NewMySQLConnector(resolvers ...ports.ConnectionEndpointResolver) *MySQLConnector {
	c := &MySQLConnector{querySessions: sqlsession.NewManager(15 * time.Minute)}
	if len(resolvers) > 0 {
		c.endpoints = resolvers[0]
	}
	return c
}

func (c *MySQLConnector) TestConnection(ctx context.Context, p domain.ConnectionProfile, password string) error {
	db, err := c.connect(ctx, p, password, p.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	return c.normalizeError(db.PingContext(ctx))
}

func (c *MySQLConnector) connect(ctx context.Context, p domain.ConnectionProfile, password string, database string) (*sql.DB, error) {
	return c.connectWithTimeout(ctx, p, password, database, 5*time.Second)
}

func (c *MySQLConnector) connectWithTimeout(ctx context.Context, p domain.ConnectionProfile, password, database string, ioTimeout time.Duration) (*sql.DB, error) {
	var route ssmDBRoute
	if p.ConnectionMode == "ssm" {
		if err := p.ValidateConnectionRoute(); err != nil {
			return nil, err
		}
		route = mysqlSSMRoute(p)
		if c.ssmHostBlocks.blocked(route) {
			return nil, errSSMHostBlocked
		}
	}
	if c.endpoints != nil {
		endpoint, err := c.endpoints.ResolveEndpoint(ctx, p)
		if err != nil {
			return nil, err
		}
		p.Host, p.Port = endpoint.Host, endpoint.Port
	} else if p.ConnectionMode != "" && p.ConnectionMode != "direct" {
		return nil, fmt.Errorf("connection endpoint resolver is unavailable")
	}
	cfg := mysqlDriver.NewConfig()
	cfg.User = p.Username
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(p.Host, fmt.Sprint(p.Port))
	cfg.DBName = database
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = ioTimeout
	cfg.WriteTimeout = ioTimeout
	cfg.AllowNativePasswords = true

	// Use the driver's built-in TLS modes so we don't mutate the driver's
	// global TLS-config registry on every connect (which is racy). "skip-verify"
	// forces encryption; "preferred" uses TLS opportunistically with plaintext
	// fallback. Certificate verification needs a configurable CA bundle, which
	// is an explicitly deferred "advanced certificate profile" (see product-brief).
	switch p.TLSMode {
	case "require":
		cfg.TLSConfig = "skip-verify"
	case "prefer":
		cfg.TLSConfig = "preferred"
	}

	// go-sql-driver v1.10 auto-requests the server's public key for
	// caching_sha2_password over a non-TLS connection (MySQL 8 default), so no
	// allowPublicKeyRetrieval flag is needed — and that flag is not a recognized
	// DSN param in this version, so appending it would be sent to the server as
	// an unknown system variable and rejected (Error 1193) after auth.
	if p.ConnectionMode == "ssm" {
		cfg.DialFunc = (adapters.SSMDialer{}).DialContext
		connector, err := mysqlDriver.NewConnector(cfg)
		if err != nil {
			return nil, c.normalizeError(err)
		}
		return sql.OpenDB(ssmMySQLConnector{Connector: connector, blocks: &c.ssmHostBlocks, route: route}), nil
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, c.normalizeError(err)
	}
	return db, nil
}

func (c *MySQLConnector) ListDatabases(ctx context.Context, p domain.ConnectionProfile, password string) ([]ports.DatabaseInfo, error) {
	db, err := c.connect(ctx, p, password, "")
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()

	var list []ports.DatabaseInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, c.normalizeError(err)
		}
		list = append(list, ports.DatabaseInfo{Name: name})
	}
	return list, nil
}

func (c *MySQLConnector) ListTables(ctx context.Context, p domain.ConnectionProfile, password string, database string) ([]ports.TableInfo, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = ? AND table_type <> 'VIEW'", database)
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()

	var list []ports.TableInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, c.normalizeError(err)
		}
		list = append(list, ports.TableInfo{Name: name})
	}
	return list, nil
}

func (c *MySQLConnector) DescribeTable(ctx context.Context, p domain.ConnectionProfile, password string, database string, table string) (ports.TableDescription, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return ports.TableDescription{}, err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		SELECT column_name, data_type, is_nullable, column_key 
		FROM information_schema.columns 
		WHERE table_schema = ? AND table_name = ?
		ORDER BY ordinal_position
	`, database, table)
	if err != nil {
		return ports.TableDescription{}, c.normalizeError(err)
	}
	defer rows.Close()

	var columns []ports.ColumnInfo
	for rows.Next() {
		var colName, dataType, isNullable, colKey string
		if err := rows.Scan(&colName, &dataType, &isNullable, &colKey); err != nil {
			return ports.TableDescription{}, c.normalizeError(err)
		}

		columns = append(columns, ports.ColumnInfo{
			Name:       colName,
			Type:       dataType,
			Nullable:   isNullable == "YES",
			PrimaryKey: colKey == "PRI",
		})
	}

	return ports.TableDescription{Columns: columns}, nil
}

func (c *MySQLConnector) ListColumns(ctx context.Context, p domain.ConnectionProfile, password string, database string) ([]ports.ColumnRef, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, `
		SELECT table_name, column_name, data_type
		FROM information_schema.columns
		WHERE table_schema = ?
		ORDER BY table_name, ordinal_position
	`, database)
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()

	var out []ports.ColumnRef
	for rows.Next() {
		var ref ports.ColumnRef
		if err := rows.Scan(&ref.Table, &ref.Column, &ref.Type); err != nil {
			return nil, c.normalizeError(err)
		}
		out = append(out, ref)
	}
	return out, nil
}

func (c *MySQLConnector) GetTableDDL(ctx context.Context, p domain.ConnectionProfile, password string, database string, table string) (string, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return "", err
	}
	defer db.Close()

	// Identifiers can't be parameterized in SHOW CREATE TABLE; quote with
	// backticks and escape any embedded backtick to prevent injection.
	q := fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", escapeMySQLIdent(database), escapeMySQLIdent(table))
	var name, ddl string
	if err := db.QueryRowContext(ctx, q).Scan(&name, &ddl); err != nil {
		return "", c.normalizeError(err)
	}
	return ddl, nil
}

func escapeMySQLIdent(s string) string {
	return strings.ReplaceAll(s, "`", "``")
}

func (c *MySQLConnector) ListViews(ctx context.Context, p domain.ConnectionProfile, password string, database string) ([]ports.TableInfo, error) {
	db, err := c.connect(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "SELECT table_name FROM information_schema.views WHERE table_schema = ?", database)
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()
	var list []ports.TableInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, c.normalizeError(err)
		}
		list = append(list, ports.TableInfo{Name: name})
	}
	return list, nil
}

func (c *MySQLConnector) GetViewDDL(ctx context.Context, p domain.ConnectionProfile, password string, database string, view string) (string, error) {
	db, err := c.connect(ctx, p, password, database)
	if err != nil {
		return "", err
	}
	defer db.Close()
	q := fmt.Sprintf("SHOW CREATE VIEW `%s`.`%s`", escapeMySQLIdent(database), escapeMySQLIdent(view))
	var name, ddl, cs, col string
	if err := db.QueryRowContext(ctx, q).Scan(&name, &ddl, &cs, &col); err != nil {
		return "", c.normalizeError(err)
	}
	return ddl, nil
}

func (c *MySQLConnector) connectForQuery(ctx context.Context, p domain.ConnectionProfile, password string) (*sql.DB, error) {
	// Long-running queries keep unlimited I/O deadlines, but share the same
	// endpoint resolution and authentication configuration as metadata calls.
	return c.connectWithTimeout(ctx, p, password, p.Database, 0)
}

func (c *MySQLConnector) ExecuteQueryStream(
	ctx context.Context,
	p domain.ConnectionProfile,
	password string,
	query string,
	readOnly bool,
	onSessionStart func(sessionID int64),
	onHeader func(columns []string) error,
	onRow func(row []any) error,
) (int64, error) {
	if domain.ParseTransactionCommand(query).Action != "" {
		return 0, adapters.ErrQuerySessionRequired
	}

	db, err := c.connectForQuery(ctx, p, password)
	if err != nil {
		return 0, err
	}
	defer db.Close()

	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, c.normalizeError(err)
	}
	defer conn.Close()

	// 1. Get Connection ID for cancellation mapping
	var threadID int64
	err = conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&threadID)
	if err != nil {
		return 0, c.normalizeError(err)
	}

	if onSessionStart != nil {
		onSessionStart(threadID)
	}

	// Defense-in-depth (security.md): enforce read-only at the DB session so a
	// statement the app classifier misjudges still cannot write. With autocommit
	// each statement is its own transaction, so this applies to the user query.
	if readOnly {
		if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY"); err != nil {
			return 0, c.normalizeError(err)
		}
	}

	finish, err := c.boundRead(ctx, db, conn, threadID, query)
	if err != nil {
		return 0, err
	}
	defer finish()

	rowsAffected, err := adapters.ExecuteStatelessQuery(ctx, conn, query, onHeader, onRow)
	if _, bounded := ports.SQLReadBudgetFrom(ctx); bounded {
		var serverError *mysqlDriver.MySQLError
		if errors.As(err, &serverError) && serverError.Number == 3024 {
			return 0, ports.ErrSQLReadTimeout
		}
	}
	return rowsAffected, c.normalizeError(err)
}

func (c *MySQLConnector) OpenQuerySession(ctx context.Context, p domain.ConnectionProfile, password, ownerID, database string, readOnly bool, autoCommit ...bool) (string, error) {
	if database != "" {
		p.Database = database
	}
	db, err := c.connectForQuery(ctx, p, password)
	if err != nil {
		return "", err
	}
	return c.querySessions.Open(ctx, ownerID, p.Database, db, readOnly || p.ReadOnly, sqlsession.Options{
		AutoCommit: len(autoCommit) > 0 && autoCommit[0], BeginSQL: "START TRANSACTION", Dialect: "mysql",
		IsConnectionLost: isConnectionLost,
		Initialize: func(ctx context.Context, conn *sql.Conn) (int64, error) {
			if readOnly || p.ReadOnly {
				if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY"); err != nil {
					return 0, err
				}
			}
			var id int64
			err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id)
			return id, err
		},
	})
}

// isConnectionLost reports whether err means the pinned server connection is gone.
// go-sql-driver/mysql returns ErrInvalidConn for the statement that discovers a
// closed tunnel, proxy restart or server-side KILL (it read EOF/reset from the
// socket) and closes the connection; later statements get driver.ErrBadConn,
// which sqlsession already treats as lost. A partial packet write that fails
// (tunnel dropped while a large statement is being sent) closes the connection
// but returns the raw socket error, so terminal socket errors count too.
func isConnectionLost(err error) bool {
	return errors.Is(err, mysqlDriver.ErrInvalidConn) || adapters.IsTerminalNetworkError(err)
}

func (c *MySQLConnector) ExecuteQuerySessionStream(
	ctx context.Context,
	_ domain.ConnectionProfile,
	_ string,
	ownerID, database, sessionID, query string,
	readOnly bool,
	onSessionStart func(sessionID int64),
	onHeader func(columns []string) error,
	onRow func(row []any) error,
) (int64, error) {
	lease, err := c.querySessions.Acquire(ctx, ownerID, database, sessionID, readOnly, query)
	if err != nil {
		return 0, c.normalizeError(err)
	}
	defer lease.Close()

	if onSessionStart != nil {
		onSessionStart(lease.ServerID)
	}
	rowsAffected, err := adapters.ExecuteSessionQuery(ctx, lease.Queryer, query, onHeader, onRow)
	err = lease.Complete(query, err)
	return rowsAffected, c.normalizeError(err)
}

func (c *MySQLConnector) QuerySessionState(ownerID, sessionID string) (string, error) {
	return c.querySessions.State(ownerID, sessionID)
}

func (c *MySQLConnector) SetQuerySessionAutoCommit(ownerID, sessionID string, autoCommit bool) error {
	return c.querySessions.SetAutoCommit(ownerID, sessionID, autoCommit)
}

func (c *MySQLConnector) CommitQuerySession(ctx context.Context, ownerID, sessionID string) error {
	return c.normalizeError(c.querySessions.Commit(ctx, ownerID, sessionID))
}

func (c *MySQLConnector) RollbackQuerySession(ctx context.Context, ownerID, sessionID string) error {
	return c.normalizeError(c.querySessions.Rollback(ctx, ownerID, sessionID))
}

func (c *MySQLConnector) CloseQuerySession(ownerID, sessionID string) error {
	return c.normalizeError(c.querySessions.Close(ownerID, sessionID))
}

func (c *MySQLConnector) CancelSession(ctx context.Context, p domain.ConnectionProfile, password string, sessionID int64) error {
	db, err := c.connect(ctx, p, password, "")
	if err != nil {
		return err
	}
	defer db.Close()

	err = killQuery(ctx, db, sessionID)
	return c.normalizeError(err)
}

// ExecuteBatch runs all statements inside a single transaction. On the first
// failure it rolls back and returns the 0-based index of the failed statement;
// on success it commits and returns the total rows affected with failedIndex -1.
func (c *MySQLConnector) ExecuteBatch(ctx context.Context, p domain.ConnectionProfile, password string, statements []string) (int64, int, error) {
	db, err := c.connectForQuery(ctx, p, password)
	if err != nil {
		return 0, -1, err
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, -1, c.normalizeError(err)
	}

	var total int64
	for i, stmt := range statements {
		res, execErr := tx.ExecContext(ctx, stmt)
		if execErr != nil {
			_ = tx.Rollback()
			return total, i, c.normalizeError(execErr)
		}
		if n, aerr := res.RowsAffected(); aerr == nil {
			total += n
		}
	}
	if err := tx.Commit(); err != nil {
		return total, -1, c.normalizeError(err)
	}
	return total, -1, nil
}

// GetSchemaGraph returns every table (with columns + PK flags) and all FK
// relationships in the database, using two information_schema queries.
func (c *MySQLConnector) GetSchemaGraph(ctx context.Context, p domain.ConnectionProfile, password string, database string) (ports.SchemaGraph, error) {
	db, err := c.connect(ctx, p, password, database)
	if err != nil {
		return ports.SchemaGraph{}, err
	}
	defer db.Close()

	colRows, err := db.QueryContext(ctx, `
		SELECT table_name, column_name, column_type, is_nullable, column_key, column_default
		FROM information_schema.columns
		WHERE table_schema = ?
		ORDER BY table_name, ordinal_position
	`, database)
	if err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}
	defer colRows.Close()

	order := []string{}
	byTable := map[string]*ports.SchemaGraphTable{}
	for colRows.Next() {
		var tbl, col, typ, nullable, key string
		var defaultValue sql.NullString
		if err := colRows.Scan(&tbl, &col, &typ, &nullable, &key, &defaultValue); err != nil {
			return ports.SchemaGraph{}, c.normalizeError(err)
		}
		t, ok := byTable[tbl]
		if !ok {
			t = &ports.SchemaGraphTable{Name: tbl}
			byTable[tbl] = t
			order = append(order, tbl)
		}
		t.Columns = append(t.Columns, ports.ColumnInfo{
			Name: col, Type: typ, Nullable: nullable == "YES", PrimaryKey: key == "PRI", DefaultValue: defaultValue.String,
		})
	}
	if err := colRows.Err(); err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}

	fkRows, err := db.QueryContext(ctx, `
		SELECT table_name, column_name, referenced_table_name, referenced_column_name
		FROM information_schema.key_column_usage
		WHERE table_schema = ? AND referenced_table_name IS NOT NULL
	`, database)
	if err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}
	defer fkRows.Close()

	var fks []ports.SchemaGraphFK
	for fkRows.Next() {
		var fk ports.SchemaGraphFK
		if err := fkRows.Scan(&fk.FromTable, &fk.FromColumn, &fk.ToTable, &fk.ToColumn); err != nil {
			return ports.SchemaGraph{}, c.normalizeError(err)
		}
		fks = append(fks, fk)
	}
	if err := fkRows.Err(); err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}

	indexRows, err := db.QueryContext(ctx, `
		SELECT table_name, index_name, column_name, non_unique, sub_part
		FROM information_schema.statistics
		WHERE table_schema = ?
		ORDER BY table_name, index_name, seq_in_index
	`, database)
	if err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}
	defer indexRows.Close()
	var currentTable, currentIndex string
	for indexRows.Next() {
		var tableName, indexName string
		var columnName sql.NullString
		var prefixLength sql.NullInt64
		var nonUnique int
		if err := indexRows.Scan(&tableName, &indexName, &columnName, &nonUnique, &prefixLength); err != nil {
			return ports.SchemaGraph{}, c.normalizeError(err)
		}
		table := byTable[tableName]
		if table == nil {
			continue
		}
		if tableName != currentTable || indexName != currentIndex {
			table.Indexes = append(table.Indexes, ports.Index{Name: indexName, Unique: nonUnique == 0, Primary: indexName == "PRIMARY"})
			currentTable, currentIndex = tableName, indexName
		}
		if prefixLength.Valid {
			table.Indexes[len(table.Indexes)-1].Prefix = true
		}
		if columnName.Valid && columnName.String != "" {
			last := &table.Indexes[len(table.Indexes)-1]
			last.Columns = append(last.Columns, columnName.String)
		}
	}
	if err := indexRows.Err(); err != nil {
		return ports.SchemaGraph{}, c.normalizeError(err)
	}

	g := ports.SchemaGraph{ForeignKeys: fks}
	for _, name := range order {
		g.Tables = append(g.Tables, *byTable[name])
	}
	return g, nil
}

func (c *MySQLConnector) ListForeignKeys(ctx context.Context, p domain.ConnectionProfile, password string, database string, table string) ([]ports.ForeignKey, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT column_name, referenced_table_name, referenced_column_name
		FROM information_schema.key_column_usage
		WHERE table_schema = ? AND table_name = ? AND referenced_table_name IS NOT NULL`, database, table)
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()
	var list []ports.ForeignKey
	for rows.Next() {
		var fk ports.ForeignKey
		if err := rows.Scan(&fk.Column, &fk.RefTable, &fk.RefColumn); err != nil {
			return nil, c.normalizeError(err)
		}
		list = append(list, fk)
	}
	return list, nil
}

// ListIndexes returns the table's indexes, one entry per index with its columns
// in order. PRIMARY is reported with Primary=true.
func (c *MySQLConnector) ListIndexes(ctx context.Context, p domain.ConnectionProfile, password string, database string, table string) ([]ports.Index, error) {
	db, err := c.connectRead(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT index_name, column_name, non_unique
		FROM information_schema.statistics
		WHERE table_schema = ? AND table_name = ?
		ORDER BY index_name, seq_in_index`, database, table)
	if err != nil {
		return nil, c.normalizeError(err)
	}
	defer rows.Close()

	order := []string{}
	byName := map[string]*ports.Index{}
	for rows.Next() {
		var name, col string
		var nonUnique int
		if err := rows.Scan(&name, &col, &nonUnique); err != nil {
			return nil, c.normalizeError(err)
		}
		idx, ok := byName[name]
		if !ok {
			idx = &ports.Index{Name: name, Unique: nonUnique == 0, Primary: name == "PRIMARY"}
			byName[name] = idx
			order = append(order, name)
		}
		idx.Columns = append(idx.Columns, col)
	}
	list := make([]ports.Index, 0, len(order))
	for _, name := range order {
		list = append(list, *byName[name])
	}
	return list, rows.Err()
}

func (c *MySQLConnector) normalizeError(err error) error {
	if err == nil {
		return nil
	}

	errStr := err.Error()

	if mysqlErr, ok := err.(*mysqlDriver.MySQLError); ok {
		switch mysqlErr.Number {
		case 1045:
			return adapters.ErrAuthFailed
		}
	}

	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return adapters.ErrTimeout
	}

	if strings.Contains(errStr, "connection refused") || strings.Contains(errStr, "no such host") || strings.Contains(errStr, "i/o timeout") {
		return adapters.ErrNetworkUnreachable
	}

	if strings.Contains(errStr, "Access denied") {
		return adapters.ErrAuthFailed
	}

	if strings.Contains(errStr, "tls") || strings.Contains(errStr, "certificate") || strings.Contains(errStr, "ssl") {
		return adapters.ErrTLSFailed
	}

	return err
}

type MySQLAdapter = MySQLConnector
