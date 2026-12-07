package ports

import (
	"context"
	"errors"
	"time"
)

var ErrSQLReadTimeout = errors.New("SQL read deadline exceeded")

const SQLReadCleanupTime = 500 * time.Millisecond

type SQLReadBudget struct {
	Deadline       time.Time
	OnCancelFailed func()
}

type sqlReadBudgetKey struct{}

func WithSQLReadBudget(ctx context.Context, budget SQLReadBudget) context.Context {
	return context.WithValue(ctx, sqlReadBudgetKey{}, budget)
}

func SQLReadBudgetFrom(ctx context.Context) (SQLReadBudget, bool) {
	budget, ok := ctx.Value(sqlReadBudgetKey{}).(SQLReadBudget)
	return budget, ok
}
