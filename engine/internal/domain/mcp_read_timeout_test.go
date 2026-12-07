package domain

import "testing"

func TestMCPReadTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting *int
		want    int
		valid   bool
	}{
		{"default", nil, 30, true},
		{"custom", timeoutValue(4), 4, true},
		{"unlimited", timeoutValue(0), 30, false},
		{"negative", timeoutValue(-1), 30, false},
		{"overflow", timeoutValue(2147484), 30, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if valid := ValidateMCPReadTimeout(tc.setting) == nil; valid != tc.valid {
				t.Fatalf("valid = %v, want %v", valid, tc.valid)
			}
			if got := EffectiveMCPReadTimeout(tc.setting); got != tc.want {
				t.Fatalf("seconds = %d, want %d", got, tc.want)
			}
		})
	}
}

func timeoutValue(seconds int) *int { return &seconds }

func TestValidateMySQLReadTimeoutHints(t *testing.T) {
	for _, query := range []string{
		"SELECT /*+ MAX_EXECUTION_TIME(2000) */ 1",
		"SELECT /*+ SET_VAR(max_execution_time = 0) */ 1",
		"WITH t AS (SELECT 1) SELECT /*+ max_execution_time(999999999999999999999) */ * FROM t",
	} {
		if err := ValidateMySQLReadTimeoutHints(query, 1000); err == nil {
			t.Errorf("accepted time override in %q", query)
		}
	}
	for _, query := range []string{
		"SELECT /*+ MAX_EXECUTION_TIME(100) */ 1",
		"SELECT /*+ MAX_EXECUTION_TIME(0) */ 1",
		"SELECT /*+ NO_RANGE_OPTIMIZATION(t PRIMARY) */ * FROM t",
		"SELECT '/*+ MAX_EXECUTION_TIME(9000) */'",
		"SELECT 1 # /*+ MAX_EXECUTION_TIME(9000) */",
	} {
		if err := ValidateMySQLReadTimeoutHints(query, 1000); err != nil {
			t.Errorf("rejected %q: %v", query, err)
		}
	}
}
