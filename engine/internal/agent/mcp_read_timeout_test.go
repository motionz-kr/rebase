package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/ports"
)

func TestBoundedMCPRead(t *testing.T) {
	for _, tc := range []struct {
		name         string
		cancelFailed bool
		message      string
	}{
		{"time limit", false, "병원 또는 ID 범위"},
		{"unconfirmed cancellation", true, "DB 쿼리 중단을 확인하지 못했습니다"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := time.Now()
			run := boundedMCPRead(2, func(ctx context.Context, _ map[string]any) (any, error) {
				budget, ok := ports.SQLReadBudgetFrom(ctx)
				if !ok || budget.Deadline.Before(started.Add(2*time.Second)) {
					t.Fatalf("missing or shortened database budget: %+v", budget)
				}
				if tc.cancelFailed {
					budget.OnCancelFailed()
				}
				return nil, ports.ErrSQLReadTimeout
			})
			if _, err := run(context.Background(), nil); err == nil || !strings.Contains(err.Error(), tc.message) || !strings.Contains(err.Error(), "2초") {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}
