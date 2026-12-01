package db

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

// querier reads from either *sql.DB or *writeTx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// execer writes through either *sql.DB or *writeTx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// rowScanner is a *sql.Row or the current row of *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// queryAll reads every row of a query with scan.
func queryAll[T any](
	ctx context.Context,
	q querier,
	scan func(rowScanner) (T, error),
	query string,
	args ...any,
) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// scanString reads a row of one text column.
func scanString(row rowScanner) (string, error) {
	var value string
	err := row.Scan(&value)
	return value, err
}

// column is a column of a written row and its value.
type column struct {
	name  string
	value any
}

// insertRow is an INSERT of the columns as named parameters, for a caller to add its own conflict
// clause to. Its own parameters must be named too: SQLite numbers `?` after the named ones.
func insertRow(table string, columns []column) (string, []any) {
	names := make([]string, len(columns))
	params := make([]string, len(columns))
	args := make([]any, len(columns))
	for i, c := range columns {
		names[i], params[i], args[i] = c.name, ":"+c.name, sql.Named(c.name, c.value)
	}
	return `INSERT INTO ` + table + ` (` + strings.Join(names, ", ") + `)
	VALUES (` + strings.Join(params, ", ") + `)`, args
}

// upsert inserts a row, or overwrites every other column of the row that has the same key.
func upsert(ctx context.Context, q execer, table string, columns []column, key ...string) error {
	query, args := insertRow(table, columns)
	updates := []string{}
	for _, c := range columns {
		if !slices.Contains(key, c.name) {
			updates = append(updates, c.name)
		}
	}
	_, err := q.ExecContext(ctx, query+`
	ON CONFLICT(`+strings.Join(key, ", ")+`) DO UPDATE SET `+excluded(updates...), args...)
	return err
}

// excluded sets each named column to the value of the row that conflicted.
func excluded(names ...string) string {
	sets := make([]string, len(names))
	for i, name := range names {
		sets[i] = name + " = excluded." + name
	}
	return strings.Join(sets, ", ")
}

// placeholders is a list of `?` for an IN clause of the given length.
func placeholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}

func now() int64 { return time.Now().UnixMilli() }

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullIfZero[T int | int64](value T) any {
	if value == 0 {
		return nil
	}
	return value
}
