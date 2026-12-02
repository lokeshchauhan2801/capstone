package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/database"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/migrations"
	"gorm.io/gorm"
)

// Integration tests run real SQL against PostgreSQL, because fakes cannot
// catch SQL or migration mistakes. Start a database, e.g.
//
//	docker compose up -d postgres
//	export TEST_DATABASE_URL='postgres://helpdesk:helpdesk@localhost:5432/helpdesk?sslmode=disable'
//
// go test ./... runs them; go test -short ./... skips them. They are also
// skipped when TEST_DATABASE_URL is not set. Each test runs inside a
// transaction that is rolled back, so no data is kept.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: TEST_DATABASE_URL not set")
	}
	db, err := database.Connect(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	tx := db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

func TestUserAndRefreshTokenRepositories(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	users := NewUserRepository(db)
	tokens := NewRefreshTokenRepository(db)

	u, err := users.Create(ctx, model.User{Email: "it-user@example.com", PasswordHash: "x", Role: model.RoleCustomer})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := users.Create(ctx, model.User{Email: "it-user@example.com", PasswordHash: "y", Role: model.RoleCustomer}); !errors.Is(err, service.ErrEmailTaken) {
		t.Fatalf("duplicate: %v, want ErrEmailTaken", err)
	}
	if got, err := users.GetByEmail(ctx, "it-user@example.com"); err != nil || got.ID != u.ID {
		t.Errorf("GetByEmail() = %+v, %v", got, err)
	}
	if _, err := users.GetByID(ctx, 0); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetByID(0): %v", err)
	}
	if got, err := users.UpdateRole(ctx, u.ID, model.RoleStaff); err != nil || got.Role != model.RoleStaff {
		t.Errorf("UpdateRole() = %+v, %v", got, err)
	}
	if _, err := users.UpdateRole(ctx, 0, model.RoleStaff); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("UpdateRole(missing): %v", err)
	}
	if all, err := users.List(ctx); err != nil || len(all) == 0 {
		t.Errorf("List() = %d, %v", len(all), err)
	}

	tok := model.RefreshToken{UserID: u.ID, TokenHash: strings.Repeat("b", 64), ExpiresAt: time.Now().Add(time.Hour)}
	if err := tokens.Create(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if got, err := tokens.Consume(ctx, tok.TokenHash); err != nil || got.UserID != u.ID {
		t.Fatalf("Consume() = %+v, %v", got, err)
	}
	if _, err := tokens.Consume(ctx, tok.TokenHash); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("second Consume: %v", err)
	}
	if err := tokens.DeleteByHash(ctx, tok.TokenHash); err != nil {
		t.Error(err)
	}
}
