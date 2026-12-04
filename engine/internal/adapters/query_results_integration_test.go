//go:build integration

package adapters

import (
	"context"
	"database/sql"
	"os"
	"reflect"
	"testing"
	"time"

	_ "github.com/lib/pq"
	_ "github.com/microsoft/go-mssqldb"
	"github.com/smlee/database-local-engine/engine/internal/domain"
)

func TestConsoleResultsFromLiveDrivers(t *testing.T) {
	for _, fixture := range []struct {
		driver string
		dsnEnv string
		setup  string
		query  string
		batch  string
	}{
		{"postgres", "REBASE_E2E_POSTGRES_DSN", "PREPARE e2e_query AS SELECT 42 AS answer", "EXECUTE e2e_query", "SELECT n AS preview FROM generate_series(1, 4) n; SELECT 7 AS tail"},
		{"sqlserver", "SQLSERVER_TEST_DSN", "CREATE TABLE #e2e_query (id int)", "EXEC ('SELECT 42 AS answer')", "INSERT INTO #e2e_query VALUES (1)\nSELECT id AS preview FROM #e2e_query UNION ALL SELECT 2; SELECT 7 AS tail"},
	} {
		t.Run(fixture.driver, func(t *testing.T) {
			dsn := os.Getenv(fixture.dsnEnv)
			if dsn == "" {
				t.Skipf("%s is unset", fixture.dsnEnv)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			db, err := sql.Open(fixture.driver, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := ExecuteSessionQuery(ctx, conn, fixture.setup, nil, nil); err != nil {
				t.Fatal(err)
			}
			var grids [][]string
			onHeader := func(columns []string) error { grids = append(grids, columns); return nil }
			var values []any
			onRow := func(row []any) error { values = append(values, row[0]); return nil }
			_, err = ExecuteSessionQuery(ctx, conn, fixture.query, onHeader, onRow)
			if err != nil || !reflect.DeepEqual(grids, [][]string{{"answer"}}) || len(values) != 1 || !isDriverInteger(values[0], 42) {
				t.Fatalf("dynamic result: grids=%v rows=%v err=%v", grids, values, err)
			}

			grids, values = nil, nil
			n, err := ExecuteSessionQuery(ctx, conn, fixture.batch, onHeader, func(row []any) error {
				if len(grids) == 1 && len(values) == 1 {
					return domain.ErrRowLimitReached
				}
				return onRow(row)
			})
			if err != nil || n != 2 || !reflect.DeepEqual(grids, [][]string{{"preview"}, {"tail"}}) || len(values) != 2 || !isDriverInteger(values[1], 7) {
				t.Fatalf("capped results: grids=%v rows=%v count=%d err=%v", grids, values, n, err)
			}
		})
	}
}

func isDriverInteger(value any, want int64) bool {
	switch number := value.(type) {
	case int32:
		return int64(number) == want
	case int64:
		return number == want
	}
	return false
}
