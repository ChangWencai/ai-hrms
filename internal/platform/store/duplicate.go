package store

import (
	"errors"
	"strings"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

// IsDuplicate reports whether the database rejected a write because a unique
// key already exists. Both MySQL and the embedded SQLite dev store are handled.
func IsDuplicate(err error) bool {
	if err == nil {
		return false
	}
	var mysqlError *mysqlDriver.MySQLError
	if errors.As(err, &mysqlError) && mysqlError.Number == 1062 {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "unique constraint failed") ||
		strings.Contains(message, "constraint failed: unique")
}
