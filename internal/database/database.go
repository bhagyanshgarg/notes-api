// Package database opens the PostgreSQL connection and migrates the schema.
package database

import (
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

func Connect(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return db, nil
}

// Migrate creates or updates the notes table.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(&model.Note{}); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
