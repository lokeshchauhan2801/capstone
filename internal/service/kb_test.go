package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

func TestKBService(t *testing.T) {
	ctx := context.Background()
	svc := service.NewKBService(fake.NewKBRepo())
	admin := service.Actor{UserID: 1, Role: model.RoleAdmin}
	staff := service.Actor{UserID: 2, Role: model.RoleStaff}
	customer := service.Actor{UserID: 3, Role: model.RoleCustomer}

	a, err := svc.Create(ctx, admin, "  Reset your password ", " Use the link. ")
	if err != nil || a.Title != "Reset your password" || a.Body != "Use the link." {
		t.Fatalf("Create() = %+v, %v", a, err)
	}
	_, _ = svc.Create(ctx, admin, "Refunds", "Refunds take 5 days.")

	tests := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{"staff list", func() error { _, err := svc.List(ctx, staff, ""); return err }, nil},
		{"staff search", func() error {
			hits, err := svc.List(ctx, staff, " refund ")
			if err == nil && (len(hits) != 1 || hits[0].Title != "Refunds") {
				return errors.New("wrong search result")
			}
			return err
		}, nil},
		{"staff get", func() error { _, err := svc.Get(ctx, staff, a.ID); return err }, nil},
		{"customer cannot read", func() error { _, err := svc.List(ctx, customer, ""); return err }, service.ErrForbidden},
		{"customer cannot get", func() error { _, err := svc.Get(ctx, customer, a.ID); return err }, service.ErrForbidden},
		{"staff cannot write", func() error { _, err := svc.Create(ctx, staff, "T", "B"); return err }, service.ErrForbidden},
		{"staff cannot delete", func() error { return svc.Delete(ctx, staff, a.ID) }, service.ErrForbidden},
		{"blank title", func() error { _, err := svc.Create(ctx, admin, " ", "B"); return err }, service.ErrBlankText},
		{"admin update", func() error { _, err := svc.Update(ctx, admin, a.ID, "Reset password", "New body"); return err }, nil},
		{"update missing", func() error { _, err := svc.Update(ctx, admin, 99, "T", "B"); return err }, service.ErrNotFound},
		{"admin delete", func() error { return svc.Delete(ctx, admin, a.ID) }, nil},
		{"get deleted", func() error { _, err := svc.Get(ctx, staff, a.ID); return err }, service.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
