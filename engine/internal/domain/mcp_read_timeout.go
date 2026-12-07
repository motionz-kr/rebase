package domain

import (
	"errors"
	"fmt"
	"strconv"
)

const DefaultMCPReadTimeoutSeconds = 30

// PostgreSQL's statement_timeout is represented as a signed, 32-bit millisecond value.
const maxMCPReadTimeoutSeconds = 2147483

func ValidateMCPReadTimeout(seconds *int) error {
	if seconds != nil && (*seconds < 1 || *seconds > maxMCPReadTimeoutSeconds) {
		return fmt.Errorf("MCP read timeout must be between 1 and %d seconds", maxMCPReadTimeoutSeconds)
	}
	return nil
}

func EffectiveMCPReadTimeout(seconds *int) int {
	if seconds == nil || ValidateMCPReadTimeout(seconds) != nil {
		return DefaultMCPReadTimeoutSeconds
	}
	return *seconds
}

// ValidateMySQLReadTimeoutHints preserves optimizer hints that do not override
// the session deadline. MAX_EXECUTION_TIME(0) inherits the session value.
func ValidateMySQLReadTimeoutHints(query string, milliseconds int64) error {
	overridesTimeout := false
	sqlTokens(query, func(hint string) {
		tokens, _ := SQLTokens(hint)
		for i, token := range tokens {
			if token != "MAX_EXECUTION_TIME" {
				continue
			}
			if i+3 >= len(tokens) || tokens[i+1] != "(" || tokens[i+3] != ")" {
				overridesTimeout = true // also covers SET_VAR(max_execution_time = ...)
				continue
			}
			value, err := strconv.ParseInt(tokens[i+2], 10, 64)
			if err != nil || value < 0 || value > milliseconds {
				overridesTimeout = true
			}
		}
	})
	if overridesTimeout {
		return errors.New("MySQL optimizer hint cannot override the MCP read timeout")
	}
	return nil
}
