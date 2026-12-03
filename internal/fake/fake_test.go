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

func TestStoreContract(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	var _ service.Store = s

	if _, err := s.Tickets().Get(ctx, 1); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Get(missing): %v", err)
	}
	if _, err := s.Tickets().Update(ctx, model.Ticket{ID: 1}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}
	if _, err := s.Tickets().AddMessage(ctx, model.Message{TicketID: 1}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("AddMessage(missing ticket): %v", err)
	}

	tk, _ := s.Tickets().Create(ctx, model.Ticket{CustomerID: 7, Subject: "s", Priority: model.PriorityLow})
	err := s.Transaction(ctx, func(tx service.Store) error {
		_, _ = tx.Tickets().AddMessage(ctx, model.Message{TicketID: tk.ID, Body: "x"})
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatal("want error")
	}
	if msgs, _ := s.Tickets().Messages(ctx, tk.ID, true); len(msgs) != 0 {
		t.Errorf("rollback kept %d messages", len(msgs))
	}

	tk.Subject = "changed"
	updated, _ := s.Tickets().Update(ctx, tk)
	if updated.Subject != "s" || updated.CustomerID != 7 {
		t.Errorf("Update changed immutable fields: %+v", updated)
	}
}

func TestKBRepoContract(t *testing.T) {
	ctx := context.Background()
	r := NewKBRepo()
	var _ service.KBRepository = r
	a, _ := r.Create(ctx, model.KBArticle{Title: "Reset your password", Body: "Use the forgot password link."})
	_, _ = r.Create(ctx, model.KBArticle{Title: "Refunds", Body: "Refunds take 5 days; password not needed."})

	if hits, _ := r.Search(ctx, "PASSWORD", 10); len(hits) != 2 || hits[0].ID != a.ID {
		t.Errorf("Search ranks title matches first: %+v", hits)
	}
	if hits, _ := r.Search(ctx, "password refunds", 10); len(hits) != 1 {
		t.Errorf("all words must match: %+v", hits)
	}
	if hits, _ := r.Search(ctx, "password", 1); len(hits) != 1 {
		t.Errorf("limit ignored: %d", len(hits))
	}
	if all, _ := r.List(ctx); len(all) != 2 || all[0].Title != "Refunds" {
		t.Errorf("List() = %+v", all)
	}
	a.Title = "New"
	if got, err := r.Update(ctx, a); err != nil || got.Title != "New" {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if _, err := r.Update(ctx, model.KBArticle{ID: 99}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}
	if err := r.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, a.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Get after delete: %v", err)
	}
	if err := r.Delete(ctx, a.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Delete(missing): %v", err)
	}
}

func TestDraftsAndStatsContract(t *testing.T) {
	ctx := context.Background()
	s := NewStore()
	if _, err := s.Drafts().Create(ctx, model.AIDraft{TicketID: 1}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Create for missing ticket: %v", err)
	}
	tk, _ := s.Tickets().Create(ctx, model.Ticket{Status: model.StatusOpen, TriageStatus: model.TriagePending})
	done, _ := s.Tickets().Create(ctx, model.Ticket{Status: model.StatusOpen, TriageStatus: model.TriageDone})

	if ids, _ := s.Tickets().NeedingTriage(ctx); len(ids) != 1 || ids[0] != tk.ID {
		t.Errorf("NeedingTriage() = %v", ids)
	}
	if err := s.Tickets().SetTriageStatus(ctx, 99, model.TriageDone, ""); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("SetTriageStatus(missing): %v", err)
	}
	_ = s.Tickets().SetTriageStatus(ctx, done.ID, model.TriageFailed, "boom")

	if _, err := s.Drafts().Latest(ctx, tk.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Latest(none): %v", err)
	}
	first, _ := s.Drafts().Create(ctx, model.AIDraft{TicketID: tk.ID, Status: model.DraftPending})
	_ = s.Drafts().SupersedePending(ctx, tk.ID)
	second, _ := s.Drafts().Create(ctx, model.AIDraft{TicketID: tk.ID, Status: model.DraftPending})
	if latest, _ := s.Drafts().Latest(ctx, tk.ID); latest.ID != second.ID {
		t.Errorf("Latest() = %d, want %d", latest.ID, second.ID)
	}
	second.Status = model.DraftApproved
	if got, err := s.Drafts().Update(ctx, second); err != nil || got.Status != model.DraftApproved || got.TicketID != tk.ID {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if _, err := s.Drafts().Update(ctx, model.AIDraft{ID: 99}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}

	st, _ := s.Stats(ctx)
	if st.DraftsByStatus[model.DraftSuperseded] != 1 || st.DraftsByStatus[model.DraftApproved] != 1 ||
		st.DraftApprovalRate == nil || *st.DraftApprovalRate != 1 || st.TriageFailed != 1 || st.TicketsByStatus[model.StatusOpen] != 2 {
		t.Errorf("Stats() = %+v (first draft %d)", st, first.ID)
	}
}
