// Package repository implements the service repository interfaces with GORM.
// Every method uses WithContext(ctx) and maps GORM errors to service errors.
package repository

import (
	"errors"

	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
)

// notFound turns GORM's not-found error into the service's sentinel error.
func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return service.ErrNotFound
	}
	return err
}
