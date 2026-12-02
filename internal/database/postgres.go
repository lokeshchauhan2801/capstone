// Package database connects to PostgreSQL and applies the SQL migrations.
package database

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Connect opens a GORM connection to PostgreSQL using the given DSN.
func Connect(dsn string) (*gorm.DB, error) {
	return gorm.Open(postgres.Open(dsn), &gorm.Config{
		// Turn driver errors such as unique violations into gorm.ErrDuplicatedKey.
		TranslateError: true,
		// Query logging goes through zap (request logs) instead of stdout.
		Logger: logger.Default.LogMode(logger.Silent),
	})
}
