package fake

import (
	"context"
	"errors"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

// The service and handler tests are only as good as these fakes, so this
// checks that each fake keeps the same contract as its GORM repository.

var (
	_ service.UserRepository         = (*UserRepo)(nil)
	_ service.RefreshTokenRepository = (*TokenRepo)(nil)
)

func TestUserRepoContract(t *testing.T) {
	ctx := context.Background()
	r := NewUserRepo()

	a, err := r.Create(ctx, model.User{Email: "a@x.com", Role: "user"})
	if err != nil || a.ID != 1 || a.CreatedAt.IsZero() {
		t.Fatalf("Create() = %+v, %v", a, err)
	}
	if _, err := r.Create(ctx, model.User{Email: "a@x.com"}); !errors.Is(err, service.ErrEmailTaken) {
		t.Errorf("duplicate email: %v, want ErrEmailTaken", err)
	}
	if _, err := r.Create(ctx, model.User{Email: "b@x.com"}); err != nil {
		t.Fatal(err)
	}

	if u, err := r.GetByEmail(ctx, "a@x.com"); err != nil || u.ID != 1 {
		t.Errorf("GetByEmail() = %+v, %v", u, err)
	}
	if _, err := r.GetByEmail(ctx, "none@x.com"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetByEmail(missing): %v, want ErrNotFound", err)
	}
	if _, err := r.GetByID(ctx, 9); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetByID(missing): %v, want ErrNotFound", err)
	}

	r.SetRole(2, model.RoleAdmin)
	all, _ := r.List(ctx)
	if len(all) != 2 || all[0].ID != 1 || all[1].Role != model.RoleAdmin {
		t.Errorf("List() = %+v", all)
	}

	if u, err := r.UpdateRole(ctx, 1, model.RoleStaff); err != nil || u.Role != model.RoleStaff {
		t.Errorf("UpdateRole() = %+v, %v", u, err)
	}
	if _, err := r.UpdateRole(ctx, 9, model.RoleStaff); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("UpdateRole(missing): %v, want ErrNotFound", err)
	}

	r.Delete(1)
	if _, err := r.GetByID(ctx, 1); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("GetByID after Delete: %v, want ErrNotFound", err)
	}
}

func TestTokenRepoContract(t *testing.T) {
	ctx := context.Background()
	r := NewTokenRepo()

	if err := r.Create(ctx, model.RefreshToken{UserID: 1, TokenHash: "h1"}); err != nil {
		t.Fatal(err)
	}
	if r.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", r.Len())
	}
	if tok, err := r.Consume(ctx, "h1"); err != nil || tok.UserID != 1 {
		t.Errorf("Consume() = %+v, %v", tok, err)
	}
	if _, err := r.Consume(ctx, "h1"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("second Consume: %v, want ErrNotFound (single use)", err)
	}

	_ = r.Create(ctx, model.RefreshToken{TokenHash: "h2"})
	if err := r.DeleteByHash(ctx, "h2"); err != nil || r.Len() != 0 {
		t.Errorf("DeleteByHash: %v, Len %d", err, r.Len())
	}
	if err := r.DeleteByHash(ctx, "missing"); err != nil {
		t.Errorf("DeleteByHash(missing): %v, want nil", err)
	}
}
