package sqlread

import (
	"context"
	"database/sql"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/ports"
)

// ReadConnection is satisfied by both a pool and a connection pinned for one read.
type ReadConnection interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	Close() error
}

type boundedReadConnection struct {
	*sql.Conn
	db     *sql.DB
	finish func()
}

func (c boundedReadConnection) Close() error {
	c.finish()
	defer c.db.Close()
	return c.Conn.Close()
}

// OpenBoundedRead takes ownership of db. Existing callers without a read
// budget retain their original pool behavior.
func OpenBoundedRead(ctx context.Context, db *sql.DB, prepare func(*sql.Conn) (func(), error)) (ReadConnection, error) {
	if _, ok := ports.SQLReadBudgetFrom(ctx); !ok {
		return db, nil
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	finish, err := prepare(conn)
	if err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, err
	}
	return boundedReadConnection{Conn: conn, db: db, finish: finish}, nil
}

// WatchSQLRead uses a second connection to interrupt a read even if the driver
// abandons its socket. The caller must finish before releasing the target connection.
func WatchSQLRead(ctx context.Context, cancelQuery func(context.Context) error) func() {
	budget, bounded := ports.SQLReadBudgetFrom(ctx)
	if !bounded {
		return func() {}
	}
	done := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), ports.SQLReadCleanupTime)
		defer cancel()
		done <- cancelQuery(cleanup)
	})
	return func() {
		if !stop() && <-done != nil && budget.OnCancelFailed != nil {
			budget.OnCancelFailed()
		}
	}
}

// WaitForSQLReadStop confirms that the database acted on its cancellation signal.
func WaitForSQLReadStop(ctx context.Context, active func() (bool, error)) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		running, err := active()
		if err != nil || !running {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
