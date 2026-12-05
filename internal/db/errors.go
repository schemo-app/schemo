package db

import (
	"errors"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func isUniqueViolation(err error) bool {
	sqliteError, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return false
	}
	return sqliteError.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE ||
		sqliteError.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}
