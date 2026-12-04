package adapters

import (
	"context"

	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlsession"
	"github.com/smlee/database-local-engine/engine/internal/domain"
)

// ExecuteSessionQuery delivers every result set from the query console. A
// statement's result shape can depend on server state (e.g. CALL or EXECUTE).
func ExecuteSessionQuery(
	ctx context.Context,
	queryer sqlsession.Queryer,
	query string,
	onHeader func([]string) error,
	onRow func([]any) error,
) (int64, error) {
	return executeSQLQuery(ctx, queryer, query, onHeader, onRow, true)
}

// ExecuteStatelessQuery keeps the single-result contract for callers such as
// schema analysis and agent tools.
func ExecuteStatelessQuery(
	ctx context.Context,
	queryer sqlsession.Queryer,
	query string,
	onHeader func([]string) error,
	onRow func([]any) error,
) (int64, error) {
	return executeSQLQuery(ctx, queryer, query, onHeader, onRow, false)
}

func executeSQLQuery(
	ctx context.Context,
	queryer sqlsession.Queryer,
	query string,
	onHeader func([]string) error,
	onRow func([]any) error,
	streamAll bool,
) (int64, error) {
	if IsPlainDMLWrite(query) {
		result, err := queryer.ExecContext(ctx, query) // codeql[go/sql-injection]
		if err != nil {
			return 0, err
		}
		rowsAffected, err := result.RowsAffected()
		if err == nil && onHeader != nil {
			err = onHeader([]string{})
		}
		return rowsAffected, err
	}

	rows, err := queryer.QueryContext(ctx, query) // codeql[go/sql-injection]
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if streamAll {
		return streamResultSets(rows, onHeader, onRow)
	}
	return StreamRows(rows, onHeader, onRow)
}

// IsPlainDMLWrite reports whether query is certainly a single INSERT / UPDATE /
// DELETE / REPLACE / MERGE (also behind WITH ...) that returns no rows (no
// RETURNING / OUTPUT). Only such statements may be run with ExecContext to get
// RowsAffected(); everything else (EXEC, DECLARE, PREPARE/EXECUTE, T-SQL batches,
// ...) must keep streaming rows with QueryContext, otherwise result sets are lost.
func IsPlainDMLWrite(query string) bool {
	tokens, complete := domain.SQLTokens(query)
	// Ambiguous tokenisation (odd escapes, unterminated quotes, nested or
	// executable comments) cannot prove the statement returns no rows.
	if !complete {
		return false
	}
	for len(tokens) > 0 && tokens[0] == ";" {
		tokens = tokens[1:]
	}
	// A second statement (anything after a ';') could be a SELECT: not plain.
	for i, token := range tokens {
		if token == ";" {
			for _, rest := range tokens[i+1:] {
				if rest != ";" {
					return false
				}
			}
			tokens = tokens[:i]
			break
		}
	}
	if len(tokens) == 0 || tokens[0] == "(" {
		return false
	}
	depth := 0
	var outer []string
	for _, token := range tokens {
		switch token {
		case "(":
			depth++
		case ")":
			depth--
		default:
			if depth == 0 {
				outer = append(outer, token)
			}
		}
	}
	if depth != 0 || len(outer) == 0 {
		return false
	}
	verb := outer[0]
	if verb == "WITH" {
		verb = ""
		for i, token := range outer[1:] {
			switch token {
			case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
				verb = token
				outer = outer[i+1:]
			}
			if verb != "" {
				break
			}
		}
	}
	switch verb {
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
	default:
		return false
	}
	// RETURNING / OUTPUT decided on the same normalised tokens.
	tail := outer[1:]
	insertSelect := (verb == "INSERT" || verb == "REPLACE")
	for i, token := range tail {
		switch token {
		case "EXEC", "EXECUTE":
			return false // T-SQL can start a new command without a semicolon.
		case "VALUES", "DEFAULT":
			insertSelect = false
		case "SELECT":
			if !insertSelect && !followsSetOperator(tail[:i]) {
				return false
			}
			insertSelect = false
		case "RETURNING":
			return false
		case "OUTPUT":
			if i+1 < len(tail) && tail[i+1] == "=" {
				continue // ordinary unquoted column named output
			}
			// OUTPUT ... INTO @t writes to a destination rather than returning rows.
			into := false
			for _, following := range tail[i+1:] {
				if following == "OUTPUT" || following == "SELECT" {
					break
				}
				if following == "INTO" {
					into = true
					break
				}
			}
			if !into {
				return false
			}
		}
	}
	return true
}

func followsSetOperator(tokens []string) bool {
	for i := len(tokens) - 1; i >= 0; i-- {
		switch tokens[i] {
		case "ALL", "DISTINCT":
			continue
		case "UNION", "INTERSECT", "EXCEPT":
			return true
		default:
			return false
		}
	}
	return false
}
