package workflow

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// lockForUpdate returns a row lock clause on dialects that support it. The
// embedded SQLite dev store serializes writers already, so no clause is added.
func lockForUpdate(db *gorm.DB) clause.Locking {
	if db != nil && db.Name() == "sqlite" {
		return clause.Locking{}
	}
	return clause.Locking{Strength: "UPDATE"}
}
