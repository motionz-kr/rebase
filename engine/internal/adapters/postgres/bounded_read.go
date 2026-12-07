package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlread"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

func (c *PostgreSQLConnector) connectRead(ctx context.Context, p domain.ConnectionProfile, password, database string) (sqlread.ReadConnection, error) {
	db, err := c.connect(ctx, p, password, database)
	if err != nil {
		return nil, err
	}
	return sqlread.OpenBoundedRead(ctx, db, func(conn *sql.Conn) (func(), error) {
		var id int64
		if err := conn.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&id); err != nil {
			return nil, c.normalizeError(err)
		}
		return c.boundRead(ctx, db, conn, id)
	})
}

func (c *PostgreSQLConnector) boundRead(ctx context.Context, db *sql.DB, conn *sql.Conn, id int64) (func(), error) {
	budget, bounded := ports.SQLReadBudgetFrom(ctx)
	if !bounded {
		return func() {}, nil
	}
	milliseconds := time.Until(budget.Deadline).Milliseconds()
	if milliseconds <= 0 {
		return nil, ports.ErrSQLReadTimeout
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET statement_timeout = %d", milliseconds)); err != nil {
		return nil, c.normalizeError(err)
	}
	return sqlread.WatchSQLRead(ctx, func(cleanup context.Context) error {
		if _, err := cancelBackend(cleanup, db, id); err != nil {
			return err
		}
		return sqlread.WaitForSQLReadStop(cleanup, func() (bool, error) {
			var active bool
			err := db.QueryRowContext(cleanup, `SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity WHERE pid = $1 AND state = 'active'
			)`, id).Scan(&active)
			return active, err
		})
	}), nil
}

func cancelBackend(ctx context.Context, db *sql.DB, id int64) (bool, error) {
	var signalled bool
	err := db.QueryRowContext(ctx, "SELECT pg_cancel_backend($1)", id).Scan(&signalled)
	return signalled, err
}
