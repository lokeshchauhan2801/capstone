package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

func TestUserService(t *testing.T) {
	ctx := context.Background()
	env := newAuth(t) // ana@example.com, customer, ID 1
	if _, err := env.svc.Register(ctx, "bob@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.EnsureAdmin(ctx, "root@example.com", "admin-password"); err != nil {
		t.Fatal(err)
	}
	users := service.NewUserService(env.users)
	admin := service.Actor{UserID: 3, Role: model.RoleAdmin}

	me, err := users.Me(ctx, service.Actor{UserID: 2})
	if err != nil || me.Email != "bob@example.com" {
		t.Errorf("Me() = %q, %v", me.Email, err)
	}
	if all, err := users.List(ctx); err != nil || len(all) != 3 {
		t.Errorf("List() = %d users, %v", len(all), err)
	}

	tests := []struct {
		name    string
		userID  uint
		role    string
		wantErr error
	}{
		{"make staff", 1, model.RoleStaff, nil},
		{"back to customer", 1, model.RoleCustomer, nil},
		{"make admin", 2, model.RoleAdmin, nil},
		{"unknown role", 1, "superuser", service.ErrInvalidRole},
		{"own role", 3, model.RoleCustomer, service.ErrOwnRole},
		{"missing user", 99, model.RoleStaff, service.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := users.ChangeRole(ctx, admin, tt.userID, tt.role)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ChangeRole() error = %v, want %v", err, tt.wantErr)
			}
			if err == nil && u.Role != tt.role {
				t.Errorf("role = %q, want %q", u.Role, tt.role)
			}
		})
	}
}

func TestActor(t *testing.T) {
	tests := []struct {
		role           string
		staff, isAdmin bool
	}{
		{model.RoleCustomer, false, false},
		{model.RoleStaff, true, false},
		{model.RoleAdmin, true, true},
	}
	for _, tt := range tests {
		a := service.Actor{Role: tt.role}
		if a.IsStaff() != tt.staff || a.IsAdmin() != tt.isAdmin {
			t.Errorf("%s: IsStaff=%v IsAdmin=%v", tt.role, a.IsStaff(), a.IsAdmin())
		}
	}
}
