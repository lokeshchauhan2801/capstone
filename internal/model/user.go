// Package model holds the database models. Tables are created by the SQL
// files in migrations/, not by AutoMigrate.
package model

import "time"

// Roles.
const (
	RoleCustomer = "customer"
	RoleStaff    = "staff"
	RoleAdmin    = "admin"
)

type User struct {
	ID           uint `gorm:"primaryKey"`
	Email        string
	PasswordHash string `json:"-"`
	Role         string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// RefreshToken stores only the SHA-256 hash of a refresh token.
type RefreshToken struct {
	ID        uint `gorm:"primaryKey"`
	UserID    uint
	TokenHash string
	ExpiresAt time.Time
	CreatedAt time.Time
}
