package seed

import (
	"context"
	"errors"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"golang.org/x/crypto/bcrypt"
)

func deps() (Deps, *fake.UserRepo, *fake.Store, *fake.KBRepo) {
	users, store, kb := fake.NewUserRepo(), fake.NewStore(), fake.NewKBRepo()
	auth := service.NewAuthService(users, fake.NewTokenRepo(), "test-secret-that-is-at-least-32-chars", service.WithBcryptCost(bcrypt.MinCost))
	return Deps{Auth: auth, Users: users, Tickets: service.NewTicketService(store, users, nil), KB: kb}, users, store, kb
}

func TestRunIsCompleteAndIdempotent(t *testing.T) {
	ctx := context.Background()
	d, users, store, kb := deps()

	sum, err := Run(ctx, d, "admin@example.com", "admin-password")
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Users) != 4 || sum.Articles != len(demoArticles) || sum.Tickets != 4 {
		t.Errorf("first run = %+v", sum)
	}
	roles := map[string]string{}
	all, _ := users.List(ctx)
	for _, u := range all {
		roles[u.Email] = u.Role
	}
	if roles["admin@example.com"] != model.RoleAdmin || roles["staff@example.com"] != model.RoleStaff || roles["alice@example.com"] != model.RoleCustomer {
		t.Errorf("roles = %v", roles)
	}
	if _, err := d.Auth.Login(ctx, "staff@example.com", DemoPassword); err != nil {
		t.Errorf("staff cannot log in with the demo password: %v", err)
	}
	if ids, _ := store.Tickets().NeedingTriage(ctx); len(ids) != 4 {
		t.Errorf("%d tickets pending triage, want 4", len(ids))
	}
	if hits, _ := kb.Search(ctx, "refund", 3); len(hits) == 0 {
		t.Error("KB has no refund article")
	}

	sum, err = Run(ctx, d, "admin@example.com", "admin-password")
	if err != nil || sum.Articles != 0 || sum.Tickets != 0 {
		t.Errorf("second run = %+v, %v; want nothing new", sum, err)
	}
	if all, _ := users.List(ctx); len(all) != 4 {
		t.Errorf("%d users after second run", len(all))
	}
}

func TestRunWithoutAdminAndFixesRoles(t *testing.T) {
	ctx := context.Background()
	d, users, _, _ := deps()
	// staff@example.com registered itself as a customer before seeding.
	if _, err := d.Auth.Register(ctx, "staff@example.com", "something-else"); err != nil {
		t.Fatal(err)
	}
	sum, err := Run(ctx, d, "", "")
	if err != nil || len(sum.Users) != 3 {
		t.Fatalf("Run() = %+v, %v", sum, err)
	}
	u, _ := users.GetByEmail(ctx, "staff@example.com")
	if u.Role != model.RoleStaff {
		t.Errorf("role = %q, want staff", u.Role)
	}
}

func TestRunReportsErrors(t *testing.T) {
	d, _, _, _ := deps()
	d.Auth = service.NewAuthService(fake.NewUserRepo(), fake.NewTokenRepo(), "x", service.WithBcryptCost(100)) // invalid cost
	if _, err := Run(context.Background(), d, "admin@example.com", "admin-password"); err == nil {
		t.Error("want an error")
	}
	if _, err := ensureUser(context.Background(), d, "x@example.com", model.RoleStaff); err == nil || errors.Is(err, service.ErrNotFound) {
		t.Errorf("ensureUser error = %v", err)
	}
}
