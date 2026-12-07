package agent

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/smlee/database-local-engine/engine/internal/adapters/postgres"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

func TestMCPPostgresReadTimeout(t *testing.T) {
	port, err := strconv.Atoi(os.Getenv("REBASE_TEST_POSTGRES_PORT"))
	user, password, database := os.Getenv("REBASE_TEST_POSTGRES_USER"), os.Getenv("REBASE_TEST_POSTGRES_PASSWORD"), os.Getenv("REBASE_TEST_POSTGRES_DATABASE")
	if err != nil || user == "" || database == "" {
		t.Skip("requires the dedicated loopback PostgreSQL fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	observer, err := sql.Open("postgres", fmt.Sprintf("host=127.0.0.1 port=%d user=%s dbname=%s password=%s sslmode=disable", port, pq.QuoteLiteral(user), pq.QuoteLiteral(database), pq.QuoteLiteral(password)))
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	seconds := 2
	profile := domain.ConnectionProfile{Driver: "postgres", Host: "127.0.0.1", Port: port, Username: user, Database: database, McpReadTimeoutSeconds: &seconds}
	registry := NewSQLRegistryWithMCPWrites(postgres.NewPostgreSQLConnector(), profile, password, database, MCPWriteConfig{})
	if _, err := registry.Dispatch(ctx, "run_select", map[string]any{"sql": "SET statement_timeout = 0; SELECT 1"}); err == nil || !strings.Contains(err.Error(), "single read-only statement") {
		t.Fatalf("expected the read tool to reject a batch that changes the session limit, got %v", err)
	}
	args := map[string]any{"sql": "SELECT pg_sleep(60) /* task6460_postgres_probe */"}
	started := time.Now()
	if _, err := registry.Dispatch(ctx, "run_select", args); err == nil || !strings.Contains(err.Error(), "상한 2초") || strings.Contains(err.Error(), "확인하지 못했습니다") {
		t.Fatalf("unexpected timeout response: %v", err)
	}
	if elapsed := time.Since(started); elapsed >= 2*time.Second {
		t.Fatalf("response exceeded the configured budget: %v", elapsed)
	}
	var active bool
	err = observer.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND state = 'active' AND query LIKE $1)`, "%task6460_postgres_probe%").Scan(&active)
	if err != nil || active {
		t.Fatalf("query still active or observation failed: active=%v, err=%v", active, err)
	}
	result, err := registry.Dispatch(ctx, "run_select", map[string]any{"sql": "SELECT 19 AS result"})
	if value, ok := result.(queryResult); err != nil || !ok || value.RowCount != 1 || value.Rows[0][0] != int64(19) {
		t.Fatalf("unexpected normal result: %v (%v)", result, err)
	}
	if table := os.Getenv("REBASE_TEST_POSTGRES_TABLE"); table != "" {
		description, err := registry.Dispatch(ctx, "describe_table", map[string]any{"table": table})
		columns, ok := description.([]ports.ColumnInfo)
		if err != nil || !ok || len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "label" {
			t.Fatalf("unexpected table description: %v (%v)", description, err)
		}
	}
}
