// Package service holds the business rules: who may do what, ticket status
// changes, and AI draft approval. It depends on repository interfaces that
// are declared here, never on GORM.
package service

import (
	"errors"
	"net/http"

	"github.com/lokeshchauhan2801/capstone/pkg/response"
)

// ErrNotFound is returned by repositories for missing rows. Services also
// return it when a caller may not know a resource exists.
var ErrNotFound = errors.New("not found")

func appErr(status int, code, msg string) *response.AppError {
	return &response.AppError{Status: status, Code: code, Message: msg}
}

var (
	ErrUnauthorized = appErr(http.StatusUnauthorized, "unauthorized", "missing or invalid access token")
	ErrForbidden    = appErr(http.StatusForbidden, "forbidden", "you are not allowed to do this")

	ErrEmailTaken          = appErr(http.StatusConflict, "email_taken", "email is already registered")
	ErrInvalidCredentials  = appErr(http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
	ErrInvalidRefreshToken = appErr(http.StatusUnauthorized, "invalid_refresh_token", "refresh token is invalid or expired")
	ErrInvalidRole         = appErr(http.StatusBadRequest, "invalid_role", "role must be customer, staff or admin")
	ErrOwnRole             = appErr(http.StatusConflict, "own_role", "you cannot change your own role")
)
