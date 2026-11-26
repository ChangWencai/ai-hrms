package store

import (
	"errors"

	"gorm.io/gorm"
)

// AutoMigrate is a development helper for the embedded SQLite profile only.
// Production schema changes must use ordered SQL migrations.
func AutoMigrate(db *gorm.DB, models ...any) error {
	if db == nil {
		return errors.New("database is required")
	}
	if db.Name() != "sqlite" {
		return errors.New("auto migration is only supported by the embedded SQLite profile")
	}
	if len(models) == 0 {
		return errors.New("no models to migrate")
	}
	if err := db.AutoMigrate(models...); err != nil {
		return errors.New("could not apply embedded database schema")
	}
	return nil
}
