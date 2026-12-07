package agent

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

// toInt coerces a DB-driver numeric value (int64 / float64 / []byte / string)
// to int64.
func toInt(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case []byte:
		n, _ := strconv.ParseInt(string(t), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	default:
		return 0
	}
}

// sqlReader is the subset of ports.SQLConnector the read tools need (kept small
// so tests can fake it without implementing the full connector).
type sqlReader interface {
	ListTables(ctx context.Context, p domain.ConnectionProfile, password, database string) ([]ports.TableInfo, error)
	DescribeTable(ctx context.Context, p domain.ConnectionProfile, password, database, table string) (ports.TableDescription, error)
	GetTableDDL(ctx context.Context, p domain.ConnectionProfile, password, database, table string) (string, error)
	ListIndexes(ctx context.Context, p domain.ConnectionProfile, password, database, table string) ([]ports.Index, error)
	ListForeignKeys(ctx context.Context, p domain.ConnectionProfile, password, database, table string) ([]ports.ForeignKey, error)
	ListColumns(ctx context.Context, p domain.ConnectionProfile, password, database string) ([]ports.ColumnRef, error)
	ExecuteQueryStream(ctx context.Context, p domain.ConnectionProfile, password string, query string, readOnly bool, onSessionStart func(sessionID int64), onHeader func(columns []string) error, onRow func(row []any) error) (int64, error)
}

// quoteIdent quotes a SQL identifier for the given driver.
func quoteIdent(driver, ident string) string {
	if driver == "sqlserver" {
		return "[" + strings.ReplaceAll(ident, "]", "]]") + "]"
	}
	if driver == "postgres" || driver == "sqlite" {
		return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
	}
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}

// readQueryLimit caps how many rows a read tool collects into the model context.
const readQueryLimit = 200

type queryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	RowCount  int      `json:"rowCount"`
	Truncated bool     `json:"truncated"`
}

type queryRecorderContextKey struct{}

// WithQueryRecorder attaches a callback used to audit the actual SQL sent to
// the connector. It is context-scoped so normal tool execution has no shared
// mutable trace state.
func WithQueryRecorder(ctx context.Context, record func(string)) context.Context {
	return context.WithValue(ctx, queryRecorderContextKey{}, record)
}

func recordQuery(ctx context.Context, sql string) {
	if record, ok := ctx.Value(queryRecorderContextKey{}).(func(string)); ok && record != nil {
		record(sql)
	}
}

// diagnostic runs a read-only diagnostic query, degrading to an availability
// note when the source (perf schema / extension) is missing rather than erroring.
func diagnosticInDatabase(ctx context.Context, conn sqlReader, p domain.ConnectionProfile, password, database, sql string) (any, error) {
	res, err := runReadQueryInDatabase(ctx, conn, p, password, database, sql)
	if _, bounded := ports.SQLReadBudgetFrom(ctx); bounded && errors.Is(err, ports.ErrSQLReadTimeout) {
		return nil, err
	}
	if err != nil {
		return map[string]any{"available": false, "reason": err.Error()}, nil
	}
	return res, nil
}

// runReadQuery executes a read-only query and collects up to readQueryLimit rows.
func runReadQuery(ctx context.Context, conn sqlReader, p domain.ConnectionProfile, password, sql string) (queryResult, error) {
	return runReadQueryInDatabase(ctx, conn, p, password, p.Database, sql)
}

func runReadQueryInDatabase(ctx context.Context, conn sqlReader, p domain.ConnectionProfile, password, database, sql string) (queryResult, error) {
	res, _, err := runQueryInDatabase(ctx, conn, p, password, database, sql, true)
	return res, err
}

func runQueryInDatabase(ctx context.Context, conn sqlReader, p domain.ConnectionProfile, password, database, sql string, readOnly bool) (queryResult, int64, error) {
	res := queryResult{Rows: [][]any{}}
	recordQuery(ctx, sql)
	queryProfile := p
	queryProfile.Database = database
	rowsAffected, err := conn.ExecuteQueryStream(ctx, queryProfile, password, sql, readOnly,
		func(int64) {},
		func(cols []string) error { res.Columns = cols; return nil },
		func(row []any) error {
			if len(res.Rows) >= readQueryLimit {
				res.Truncated = true
				return nil
			}
			res.Rows = append(res.Rows, row)
			return nil
		},
	)
	if err != nil {
		return queryResult{}, 0, err
	}
	res.RowCount = len(res.Rows)
	return res, rowsAffected, nil
}

type Tool struct {
	Spec ports.ToolSpec
	Run  func(ctx context.Context, args map[string]any) (any, error)
}

type Registry struct {
	tools map[string]Tool
	order []string
}

type MCPWriteConfig struct {
	Mode        string
	WorkspaceID string
	ProfileID   string
	Proposals   ports.MCPWriteProposalRepository
}

func (r *Registry) Specs() []ports.ToolSpec {
	specs := make([]ports.ToolSpec, 0, len(r.order))
	for _, name := range r.order {
		specs = append(specs, r.tools[name].Spec)
	}
	return specs
}

func (r *Registry) Dispatch(ctx context.Context, name string, args map[string]any) (any, error) {
	t, ok := r.tools[name]
	if !ok {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	return t.Run(ctx, args)
}

func (r *Registry) add(t Tool) {
	r.tools[t.Spec.Name] = t
	r.order = append(r.order, t.Spec.Name)
}

func strArg(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// intArg reads a numeric tool argument (JSON numbers decode to float64),
// falling back to def when the key is absent or not a positive number.
func intArg(args map[string]any, key string, def int64) int64 {
	switch v := args[key].(type) {
	case float64:
		if v > 0 {
			return int64(v)
		}
	case int64:
		if v > 0 {
			return v
		}
	case int:
		if v > 0 {
			return int64(v)
		}
	}
	return def
}

func storageSummaryQueries(driver string, limit int64) (string, string) {
	switch driver {
	case "postgres":
		return "SELECT current_database() AS database_name, pg_database_size(current_database()) AS total_bytes",
			fmt.Sprintf("SELECT schemaname || '.' || relname AS table_name, n_live_tup::bigint AS table_rows, pg_relation_size(relid) AS data_bytes, pg_indexes_size(relid) AS index_bytes, pg_total_relation_size(relid) AS total_bytes FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT %d", limit)
	case "sqlite":
		return "SELECT 'sqlite' AS database_name, (SELECT page_count FROM pragma_page_count()) * (SELECT page_size FROM pragma_page_size()) AS total_bytes",
			"SELECT name AS table_name, NULL AS table_rows, NULL AS data_bytes, NULL AS index_bytes, NULL AS total_bytes FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name"
	case "sqlserver":
		return "SELECT DB_NAME() AS database_name, SUM(size) * 8 * 1024 AS total_bytes FROM sys.database_files",
			fmt.Sprintf("SELECT TOP %d s.name + '.' + t.name AS table_name, SUM(p.rows) AS table_rows, SUM(a.used_pages) * 8 * 1024 AS total_bytes, SUM(a.data_pages) * 8 * 1024 AS data_bytes, (SUM(a.used_pages) - SUM(a.data_pages)) * 8 * 1024 AS index_bytes FROM sys.tables t JOIN sys.schemas s ON s.schema_id = t.schema_id JOIN sys.indexes i ON t.object_id = i.object_id JOIN sys.partitions p ON i.object_id = p.object_id AND i.index_id = p.index_id JOIN sys.allocation_units a ON p.partition_id = a.container_id GROUP BY s.name, t.name ORDER BY total_bytes DESC", limit)
	default:
		return "SELECT DATABASE() AS database_name, COUNT(*) AS table_count, COALESCE(SUM(data_length), 0) AS data_bytes, COALESCE(SUM(index_length), 0) AS index_bytes, COALESCE(SUM(data_length + index_length), 0) AS total_bytes FROM information_schema.tables WHERE table_schema = DATABASE()",
			fmt.Sprintf("SELECT table_name, table_rows, data_length AS data_bytes, index_length AS index_bytes, data_length + index_length AS total_bytes FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY total_bytes DESC LIMIT %d", limit)
	}
}

func sqlLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// tableStatsQuery builds the read-only catalog query used by table_stats. The
// table argument has already passed MCP scope validation, but it can still be
// qualified (for example, public.orders or analytics.orders). Keep parsing and
// quoting here so every driver uses the same table-reference semantics.
func tableStatsQuery(driver, defaultDatabase, rawTable string) (string, error) {
	ref, err := parseMCPTableRef(driver, defaultDatabase, rawTable)
	if err != nil {
		return "", err
	}

	trimmed := strings.TrimSpace(strings.TrimRight(rawTable, "."))
	qualified := strings.Contains(trimmed, ".")
	tableName := sqlLiteral(ref.table)
	schemaName := sqlLiteral(ref.schema)

	switch driver {
	case "postgres":
		schemaPredicate := "n.nspname = current_schema()"
		if qualified {
			schemaPredicate = "n.nspname = " + schemaName
		}
		return "SELECT c.reltuples::bigint AS rows, pg_total_relation_size(c.oid) AS bytes " +
			"FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace " +
			"WHERE c.relname = " + tableName + " AND " + schemaPredicate, nil
	case "sqlite":
		from := quoteIdent(driver, ref.table)
		if qualified {
			from = quoteIdent(driver, ref.schema) + "." + from
		}
		return "SELECT (SELECT COUNT(*) FROM " + from + ") AS rows, 0 AS bytes", nil
	case "sqlserver":
		return "SELECT SUM(p.rows) AS rows, 0 AS bytes FROM sys.partitions p " +
			"JOIN sys.tables t ON t.object_id = p.object_id " +
			"JOIN sys.schemas s ON s.schema_id = t.schema_id " +
			"WHERE s.name = " + schemaName + " AND t.name = " + tableName + " AND p.index_id IN (0,1)", nil
	default:
		return "SELECT table_rows AS rows, data_length + index_length AS bytes " +
			"FROM information_schema.tables WHERE table_schema = " + sqlLiteral(ref.database) + " AND table_name = " + tableName, nil
	}
}

// NewSQLRegistry builds the read-only tool set bound to one connection profile.
func NewSQLRegistry(conn sqlReader, p domain.ConnectionProfile, password, database string) *Registry {
	return newSQLRegistry(conn, p, password, database, nil)
}

func NewSQLRegistryWithMCPWrites(conn sqlReader, p domain.ConnectionProfile, password, database string, writeConfig MCPWriteConfig) *Registry {
	return newSQLRegistry(conn, p, password, database, &writeConfig)
}

func newSQLRegistry(conn sqlReader, p domain.ConnectionProfile, password, database string, writeConfig *MCPWriteConfig) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	scope := p.MCPAccessScope()
	targetDatabase := func(args map[string]any) string {
		if selected := strings.TrimSpace(strArg(args, "database")); selected != "" {
			return selected
		}
		return database
	}
	authorizeDatabaseFor := func(target string) error {
		if !scope.AllowsDatabase(target) {
			return fmt.Errorf("MCP database access denied: %s", target)
		}
		return nil
	}
	authorizeTable := func(target, table string) error {
		if err := authorizeDatabaseFor(target); err != nil {
			return err
		}
		return ValidateMCPTableRef(p.Driver, target, scope, table)
	}
	authorizeQuery := func(target, query string) error {
		if err := authorizeDatabaseFor(target); err != nil {
			return err
		}
		return ValidateMCPQueryScope(p.Driver, target, scope, query)
	}
	authorizeReadQuery := func(target, query string) error {
		if err := authorizeQuery(target, query); err != nil {
			return err
		}
		if writeConfig != nil && !domain.ClassifyQuery(query).ReadOnly {
			return fmt.Errorf("MCP read tools require a single read-only statement")
		}
		return nil
	}
	denyUnscopedDiagnostics := func(target string) error {
		if len(scope.AllowedSchemas) > 0 || len(scope.AllowedTables) > 0 {
			return fmt.Errorf("MCP diagnostic tool is unavailable when schema/table scope is configured")
		}
		return authorizeDatabaseFor(target)
	}
	databaseArgSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
		},
	}

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "list_tables",
			Description: "List table names in the current database.",
			Schema:      databaseArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeDatabaseFor(target); err != nil {
				return nil, err
			}
			tables, err := conn.ListTables(ctx, p, password, target)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(tables))
			for i, t := range tables {
				names[i] = t.Name
			}
			return FilterMCPTableNames(p.Driver, target, scope, names), nil
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "describe_table",
			Description: "Return the columns (name, type, nullable, primaryKey) of a table.",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"table":    map[string]any{"type": "string"},
					"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
				},
				"required": []string{"table"},
			},
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeTable(target, strArg(args, "table")); err != nil {
				return nil, err
			}
			desc, err := conn.DescribeTable(ctx, p, password, target, strArg(args, "table"))
			if err != nil {
				return nil, err
			}
			return desc.Columns, nil
		},
	})

	tableArgSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"table":    map[string]any{"type": "string"},
			"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
		},
		"required": []string{"table"},
	}

	r.add(Tool{
		Spec: ports.ToolSpec{Name: "get_table_ddl", Description: "Return the CREATE TABLE statement (DDL) for a table.", Schema: tableArgSchema},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeTable(target, strArg(args, "table")); err != nil {
				return nil, err
			}
			return conn.GetTableDDL(ctx, p, password, target, strArg(args, "table"))
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{Name: "list_indexes", Description: "List the indexes (name, columns, unique, primary) of a table.", Schema: tableArgSchema},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeTable(target, strArg(args, "table")); err != nil {
				return nil, err
			}
			return conn.ListIndexes(ctx, p, password, target, strArg(args, "table"))
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{Name: "list_foreign_keys", Description: "List the foreign keys (column, referenced table/column) of a table.", Schema: tableArgSchema},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeTable(target, strArg(args, "table")); err != nil {
				return nil, err
			}
			return conn.ListForeignKeys(ctx, p, password, target, strArg(args, "table"))
		},
	})

	sqlArgSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"sql":      map[string]any{"type": "string"},
			"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
		},
		"required": []string{"sql"},
	}

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "run_select",
			Description: "Run a read-only SELECT and return up to 200 rows. Rejects writes.",
			Schema:      sqlArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeReadQuery(target, strArg(args, "sql")); err != nil {
				return nil, err
			}
			return runReadQueryInDatabase(ctx, conn, p, password, target, strArg(args, "sql"))
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name: "database_storage_summary",
			Description: "Read database-visible storage usage: current database total bytes and largest tables. " +
				"Does not report OS/cloud free disk space; use the returned diskFreeAvailable flag to explain that limitation.",
			Schema: map[string]any{"type": "object", "properties": map[string]any{
				"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
				"limit":    map[string]any{"type": "integer"},
			}},
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := denyUnscopedDiagnostics(target); err != nil {
				return nil, err
			}
			limit := intArg(args, "limit", 10)
			if limit > 50 {
				limit = 50
			}
			totalSQL, topTablesSQL := storageSummaryQueries(p.Driver, limit)
			total, err := runReadQueryInDatabase(ctx, conn, p, password, target, totalSQL)
			if err != nil {
				return nil, err
			}
			topTables, err := runReadQueryInDatabase(ctx, conn, p, password, target, topTablesSQL)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"databaseUsage":     total,
				"largestTables":     topTables,
				"diskFreeAvailable": false,
				"diskFreeNote":      "OS or cloud free disk space is outside the current database tools. Use host metrics such as df -h or managed database free-storage metrics.",
			}, nil
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "explain_query",
			Description: "Return the database's execution plan for a query (runs EXPLAIN).",
			Schema:      sqlArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeReadQuery(target, strArg(args, "sql")); err != nil {
				return nil, err
			}
			return runReadQueryInDatabase(ctx, conn, p, password, target, "EXPLAIN "+strArg(args, "sql"))
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "find_column",
			Description: "Find every table that has a column whose name contains the given text (reverse lookup).",
			Schema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":     map[string]any{"type": "string"},
					"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
				},
				"required": []string{"name"},
			},
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := authorizeDatabaseFor(target); err != nil {
				return nil, err
			}
			cols, err := conn.ListColumns(ctx, p, password, target)
			if err != nil {
				return nil, err
			}
			needle := strings.ToLower(strArg(args, "name"))
			out := make([]ports.ColumnRef, 0)
			for _, c := range cols {
				if strings.Contains(strings.ToLower(c.Column), needle) && scope.AllowsTable(mcpDefaultSchema(p.Driver, target), c.Table) {
					out = append(out, c)
				}
			}
			return out, nil
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "profile_table",
			Description: "Profile a table: total row count and the null fraction of each column.",
			Schema:      tableArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			table := strArg(args, "table")
			target := targetDatabase(args)
			if err := authorizeTable(target, table); err != nil {
				return nil, err
			}
			desc, err := conn.DescribeTable(ctx, p, password, target, table)
			if err != nil {
				return nil, err
			}
			cols := desc.Columns
			if len(cols) > 40 {
				cols = cols[:40]
			}
			sel := []string{"COUNT(*) AS n"}
			for i, c := range cols {
				sel = append(sel, fmt.Sprintf("COUNT(%s) AS c%d", quoteIdent(p.Driver, c.Name), i))
			}
			sql := "SELECT " + strings.Join(sel, ", ") + " FROM " + quoteIdent(p.Driver, table)
			res, err := runReadQueryInDatabase(ctx, conn, p, password, target, sql)
			if err != nil {
				return nil, err
			}
			if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
				return map[string]any{"rowCount": 0, "columns": []any{}}, nil
			}
			row := res.Rows[0]
			total := toInt(row[0])
			profile := make([]map[string]any, 0, len(cols))
			for i, c := range cols {
				nonNull := toInt(row[i+1])
				nullPct := 0.0
				if total > 0 {
					nullPct = float64(total-nonNull) / float64(total)
				}
				profile = append(profile, map[string]any{"column": c.Name, "type": c.Type, "nulls": total - nonNull, "nullFraction": nullPct})
			}
			return map[string]any{"rowCount": total, "columns": profile}, nil
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "table_stats",
			Description: "Estimated row count and on-disk size (bytes) of a table.",
			Schema:      tableArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			table := strArg(args, "table")
			target := targetDatabase(args)
			if err := authorizeTable(target, table); err != nil {
				return nil, err
			}
			sql, err := tableStatsQuery(p.Driver, target, table)
			if err != nil {
				return nil, err
			}
			res, err := runReadQueryInDatabase(ctx, conn, p, password, target, sql)
			if err != nil {
				return nil, err
			}
			if len(res.Rows) == 0 || len(res.Rows[0]) < 2 {
				return map[string]any{"exists": false}, nil
			}
			row := res.Rows[0]
			return map[string]any{"tableRows": toInt(row[0]), "totalBytes": toInt(row[1])}, nil
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "find_duplicate_indexes",
			Description: "Find redundant indexes on a table — distinct indexes covering the same column list.",
			Schema:      tableArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			table := strArg(args, "table")
			if err := authorizeTable(target, table); err != nil {
				return nil, err
			}
			idxs, err := conn.ListIndexes(ctx, p, password, target, table)
			if err != nil {
				return nil, err
			}
			groups := map[string][]string{}
			var order []string
			for _, ix := range idxs {
				key := strings.Join(ix.Columns, ",")
				if _, ok := groups[key]; !ok {
					order = append(order, key)
				}
				groups[key] = append(groups[key], ix.Name)
			}
			dups := make([]map[string]any, 0)
			for _, key := range order {
				if len(groups[key]) > 1 {
					dups = append(dups, map[string]any{"columns": strings.Split(key, ","), "indexes": groups[key]})
				}
			}
			return map[string]any{"duplicates": dups}, nil
		},
	})

	limitSchema := map[string]any{"type": "object", "properties": map[string]any{
		"database": map[string]any{"type": "string", "description": "Optional allowed database; defaults to the connection database."},
		"limit":    map[string]any{"type": "integer"},
	}}

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "slow_queries",
			Description: "Top statements by average latency. Needs performance_schema (MySQL) / pg_stat_statements (Postgres); reports if unavailable.",
			Schema:      limitSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := denyUnscopedDiagnostics(target); err != nil {
				return nil, err
			}
			limit := 20
			if l, ok := args["limit"].(float64); ok && l > 0 {
				limit = int(l)
			}
			var sql string
			if p.Driver == "postgres" {
				sql = fmt.Sprintf("SELECT query, calls, round(mean_exec_time::numeric, 2) AS mean_ms FROM pg_stat_statements ORDER BY mean_exec_time DESC LIMIT %d", limit)
			} else {
				sql = fmt.Sprintf("SELECT digest_text, count_star AS calls, round(avg_timer_wait/1000000000, 2) AS avg_ms FROM performance_schema.events_statements_summary_by_digest WHERE schema_name = DATABASE() ORDER BY avg_timer_wait DESC LIMIT %d", limit)
			}
			return diagnosticInDatabase(ctx, conn, p, password, target, sql)
		},
	})

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name:        "find_unused_indexes",
			Description: "Indexes with no recorded reads. Needs performance_schema (MySQL) / pg_stat_user_indexes (Postgres); reports if unavailable.",
			Schema:      databaseArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			target := targetDatabase(args)
			if err := denyUnscopedDiagnostics(target); err != nil {
				return nil, err
			}
			var sql string
			if p.Driver == "postgres" {
				sql = "SELECT relname AS table_name, indexrelname AS index_name FROM pg_stat_user_indexes WHERE idx_scan = 0 ORDER BY relname"
			} else {
				sql = "SELECT object_name AS table_name, index_name FROM performance_schema.table_io_waits_summary_by_index_usage WHERE object_schema = DATABASE() AND index_name IS NOT NULL AND index_name <> 'PRIMARY' AND count_star = 0 ORDER BY object_name"
			}
			return diagnosticInDatabase(ctx, conn, p, password, target, sql)
		},
	})

	if writeConfig != nil {
		// These are the SQL reads registered above. Write and proposal tools
		// retain their own execution policy.
		seconds := domain.EffectiveMCPReadTimeout(p.McpReadTimeoutSeconds)
		for name, tool := range r.tools {
			tool.Run = boundedMCPRead(seconds, tool.Run)
			r.tools[name] = tool
		}
	}

	r.add(Tool{
		Spec: ports.ToolSpec{
			Name: "propose_write",
			Description: "Propose an INSERT/UPDATE/DELETE or DDL (CREATE/ALTER/DROP) statement. " +
				"Returns the SQL with a safety assessment. This does NOT execute — the user reviews and runs it.",
			Schema: sqlArgSchema,
		},
		Run: func(ctx context.Context, args map[string]any) (any, error) {
			sql := strArg(args, "sql")
			target := targetDatabase(args)
			if err := authorizeQuery(target, sql); err != nil {
				return nil, err
			}
			c := ClassifyStatement(sql)
			out := map[string]any{
				"proposed": true,
				"sql":      sql,
				"risk":     c.Risk,
				"reasons":  c.Reasons,
			}
			if writeConfig != nil && domain.NormalizeMCPWriteMode(writeConfig.Mode) == domain.MCPWriteModeApproval && writeConfig.Proposals != nil {
				now := time.Now().UTC()
				proposal := &domain.MCPWriteProposal{
					ID: uuid.NewString(), WorkspaceID: writeConfig.WorkspaceID, ProfileID: writeConfig.ProfileID,
					SQL: sql, Risk: string(c.Risk), Reasons: c.Reasons, Status: domain.MCPWritePending,
					CreatedAt: now, UpdatedAt: now,
				}
				if err := writeConfig.Proposals.Create(ctx, proposal); err != nil {
					return nil, fmt.Errorf("create MCP write proposal: %w", err)
				}
				out["proposalId"] = proposal.ID
				out["status"] = proposal.Status
				out["approvalRequired"] = true
				out["message"] = "Waiting for approval in Rebase MCP activity before execution."
			}
			return out, nil
		},
	})

	// Full access is intentionally a separate tool. That makes the capability
	// explicit to MCP clients and keeps disabled/approval_required proposal
	// semantics unchanged.
	if writeConfig != nil && domain.NormalizeMCPWriteMode(writeConfig.Mode) == domain.MCPWriteModeFullAccess && !p.ReadOnly {
		r.add(Tool{
			Spec: ports.ToolSpec{
				Name: "execute_write",
				Description: "Execute an INSERT/UPDATE/DELETE or DDL statement immediately without approval. " +
					"The connection's MCP database/schema/table scope still applies.",
				Schema: sqlArgSchema,
			},
			Run: func(ctx context.Context, args map[string]any) (any, error) {
				sql := strArg(args, "sql")
				target := targetDatabase(args)
				if err := authorizeQuery(target, sql); err != nil {
					return nil, err
				}
				classification := domain.ClassifyQuery(sql)
				if classification.ReadOnly {
					return nil, fmt.Errorf("execute_write requires a write statement; use run_select or explain_query for read-only SQL")
				}
				assessment := ClassifyStatement(sql)
				result, rowsAffected, err := runQueryInDatabase(ctx, conn, p, password, target, sql, false)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"executed":     true,
					"sql":          sql,
					"risk":         string(assessment.Risk),
					"reasons":      assessment.Reasons,
					"rowsAffected": rowsAffected,
					"result":       result,
				}, nil
			},
		})
	}

	if writeConfig != nil && writeConfig.Proposals != nil && domain.NormalizeMCPWriteMode(writeConfig.Mode) == domain.MCPWriteModeApproval {
		r.add(Tool{
			Spec: ports.ToolSpec{
				Name:        "write_proposal_status",
				Description: "Check whether a proposed write was approved, rejected, executed, or failed.",
				Schema:      map[string]any{"type": "object", "properties": map[string]any{"proposalId": map[string]any{"type": "string"}}, "required": []string{"proposalId"}},
			},
			Run: func(ctx context.Context, args map[string]any) (any, error) {
				id := strArg(args, "proposalId")
				proposal, err := writeConfig.Proposals.Get(ctx, writeConfig.WorkspaceID, id)
				if err != nil {
					return nil, err
				}
				if proposal == nil || proposal.ProfileID != writeConfig.ProfileID {
					return nil, fmt.Errorf("MCP write proposal not found: %s", id)
				}
				return map[string]any{
					"proposalId": proposal.ID, "status": proposal.Status, "sql": proposal.SQL,
					"risk": proposal.Risk, "reasons": proposal.Reasons,
					"rowsAffected": proposal.RowsAffected, "error": proposal.Error,
				}, nil
			},
		})
	}

	return r
}
