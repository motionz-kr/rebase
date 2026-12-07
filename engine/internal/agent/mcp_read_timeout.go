package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/ports"
)

func boundedMCPRead(seconds int, run func(context.Context, map[string]any) (any, error)) func(context.Context, map[string]any) (any, error) {
	return func(parent context.Context, args map[string]any) (any, error) {
		timeout := time.Duration(seconds) * time.Second
		deadline := time.Now().Add(timeout)
		ctx, cancel := context.WithDeadlineCause(parent, deadline.Add(-ports.SQLReadCleanupTime), ports.ErrSQLReadTimeout)
		defer cancel()

		cancelFailed := false
		ctx = ports.WithSQLReadBudget(ctx, ports.SQLReadBudget{
			Deadline:       deadline,
			OnCancelFailed: func() { cancelFailed = true },
		})
		result, err := run(ctx, args)
		timedOut := errors.Is(context.Cause(ctx), ports.ErrSQLReadTimeout) || errors.Is(err, ports.ErrSQLReadTimeout)
		if timedOut {
			if cancelFailed {
				return nil, fmt.Errorf("실행 시간 상한 %d초에 도달했습니다. DB 쿼리 중단을 확인하지 못했습니다", seconds)
			}
			return nil, fmt.Errorf("실행 시간 상한 %d초로 조회가 중단되었습니다. 병원 또는 ID 범위로 나눠 다시 실행하세요", seconds)
		}
		if ctx.Err() != nil {
			if cancelFailed {
				return nil, fmt.Errorf("DB 쿼리 중단을 확인하지 못했습니다: %w", ctx.Err())
			}
			return nil, ctx.Err()
		}
		return result, err
	}
}
