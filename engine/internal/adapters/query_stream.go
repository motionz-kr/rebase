package adapters

import (
	"database/sql"
	"errors"

	"github.com/smlee/database-local-engine/engine/internal/domain"
)

// StreamRows forwards one result set without buffering it in memory.
func StreamRows(rows *sql.Rows, onHeader func([]string) error, onRow func([]any) error) (int64, error) {
	columns, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	if onHeader != nil {
		if err := onHeader(columns); err != nil {
			return 0, err
		}
	}
	return streamResultRows(rows, len(columns), onRow)
}

func streamResultRows(rows *sql.Rows, columnCount int, onRow func([]any) error) (int64, error) {
	values := make([]any, columnCount)
	valuePointers := make([]any, columnCount)
	for i := range values {
		valuePointers[i] = &values[i]
	}
	var rowsAffected int64
	for rows.Next() {
		if err := rows.Scan(valuePointers...); err != nil {
			return rowsAffected, err
		}
		row := make([]any, len(values))
		for i, value := range values {
			if bytes, ok := value.([]byte); ok {
				row[i] = string(bytes)
			} else {
				row[i] = value
			}
		}
		if err := onRow(row); err != nil {
			return rowsAffected, err
		}
		rowsAffected++
	}
	return rowsAffected, rows.Err()
}

// streamResultSets skips command-only completions between data sets. The
// callback can cap a grid without hiding the next one in the same execution.
func streamResultSets(rows *sql.Rows, onHeader func([]string) error, onRow func([]any) error) (int64, error) {
	var count int64
	hasGrid := false
	for {
		columns, err := rows.Columns()
		if err != nil {
			return count, err
		}
		drain := len(columns) == 0
		if !drain {
			hasGrid = true
			if onHeader != nil {
				if err := onHeader(columns); err != nil {
					return count, err
				}
			}
			n, err := streamResultRows(rows, len(columns), onRow)
			count += n
			drain = errors.Is(err, domain.ErrRowLimitReached)
			if err != nil && !drain {
				return count, err
			}
		}
		// Some drivers discover the next result set only when Next reaches
		// the end of the current one. Discard any capped tail without scanning.
		if drain {
			for rows.Next() {
			}
		}
		if !rows.NextResultSet() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return count, err
	}
	if !hasGrid && onHeader != nil {
		return count, onHeader([]string{})
	}
	return count, nil
}
