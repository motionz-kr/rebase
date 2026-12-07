package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlread"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

func (c *MySQLConnector) connectRead(ctx context.Context, p domain.ConnectionProfile, password, database string) (sqlread.ReadConnection, error) {
	ioTimeout := 5 * time.Second
	if _, bounded := ports.SQLReadBudgetFrom(ctx); bounded {
		ioTimeout = 0
	}
	db, err := c.connectWithTimeout(ctx, p, password, database, ioTimeout)
	if err != nil {
		return nil, err
	}
	return sqlread.OpenBoundedRead(ctx, db, func(conn *sql.Conn) (func(), error) {
		var id int64
		if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id); err != nil {
			return nil, c.normalizeError(err)
		}
		return c.boundRead(ctx, db, conn, id, "")
	})
}

func (c *MySQLConnector) boundRead(ctx context.Context, db *sql.DB, conn *sql.Conn, id int64, query string) (func(), error) {
	budget, bounded := ports.SQLReadBudgetFrom(ctx)
	if !bounded {
		return func() {}, nil
	}
	milliseconds := time.Until(budget.Deadline).Milliseconds()
	if milliseconds <= 0 {
		return nil, ports.ErrSQLReadTimeout
	}
	if err := domain.ValidateMySQLReadTimeoutHints(query, milliseconds); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET SESSION max_execution_time = %d", milliseconds)); err != nil {
		return nil, c.normalizeError(err)
	}
	return sqlread.WatchSQLRead(ctx, func(cleanup context.Context) error {
		err := killQuery(cleanup, db, id)
		var serverError *mysqlDriver.MySQLError
		if errors.As(err, &serverError) && serverError.Number == 1094 {
			return nil // the target thread is already gone
		}
		if err != nil {
			return err
		}
		return sqlread.WaitForSQLReadStop(cleanup, func() (bool, error) {
			var active bool
			err := db.QueryRowContext(cleanup, `SELECT EXISTS (
				SELECT 1 FROM information_schema.PROCESSLIST WHERE ID = ? AND COMMAND <> 'Sleep'
			)`, id).Scan(&active)
			return active, err
		})
	}), nil
}

func killQuery(ctx context.Context, db *sql.DB, id int64) error {
	_, err := db.ExecContext(ctx, fmt.Sprintf("KILL QUERY %d", id))
	return err
}
