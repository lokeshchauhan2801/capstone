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

func TestTicketRepository(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	store := NewStore(db)
	users := NewUserRepository(db)
	cust, err := users.Create(ctx, model.User{Email: "it-cust@example.com", PasswordHash: "x", Role: model.RoleCustomer})
	if err != nil {
		t.Fatal(err)
	}
	staff, _ := users.Create(ctx, model.User{Email: "it-staff@example.com", PasswordHash: "x", Role: model.RoleStaff})

	var ids []uint
	for _, p := range []string{model.PriorityLow, model.PriorityUrgent, model.PriorityHigh} {
		tk, err := store.Tickets().Create(ctx, model.Ticket{
			CustomerID: cust.ID, Subject: "it " + p, Status: model.StatusOpen, Priority: p,
			Category: model.CategoryGeneral, TriageStatus: model.TriagePending,
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		ids = append(ids, tk.ID)
	}

	queue, total, err := store.Tickets().List(ctx, service.TicketFilter{CustomerID: cust.ID, Queue: true, Page: 1, Limit: 10})
	if err != nil || total != 3 {
		t.Fatalf("List: %d, %v", total, err)
	}
	if queue[0].Priority != model.PriorityUrgent || queue[1].Priority != model.PriorityHigh || queue[2].Priority != model.PriorityLow {
		t.Errorf("queue order = %s, %s, %s", queue[0].Priority, queue[1].Priority, queue[2].Priority)
	}
	page2, _, _ := store.Tickets().List(ctx, service.TicketFilter{CustomerID: cust.ID, Page: 2, Limit: 2})
	if len(page2) != 1 || page2[0].ID != ids[0] {
		t.Errorf("newest-first page 2 = %+v", page2)
	}

	tk, _ := store.Tickets().Get(ctx, ids[0])
	now := time.Now()
	tk.Status, tk.AssigneeID, tk.FirstResponseAt = model.StatusWaitingCustomer, &staff.ID, &now
	if got, err := store.Tickets().Update(ctx, tk); err != nil || got.Status != model.StatusWaitingCustomer || got.AssigneeID == nil {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if mine, n, _ := store.Tickets().List(ctx, service.TicketFilter{AssigneeID: staff.ID, Page: 1, Limit: 10}); n != 1 || mine[0].ID != ids[0] {
		t.Errorf("assignee filter = %d tickets", n)
	}
	if _, err := store.Tickets().Update(ctx, model.Ticket{ID: 0, Status: model.StatusOpen, Priority: model.PriorityLow, Category: model.CategoryGeneral, TriageStatus: model.TriagePending}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}

	_, _ = store.Tickets().AddMessage(ctx, model.Message{TicketID: ids[0], AuthorID: cust.ID, Body: "public"})
	_, _ = store.Tickets().AddMessage(ctx, model.Message{TicketID: ids[0], AuthorID: staff.ID, Body: "secret", Internal: true})
	if pub, _ := store.Tickets().Messages(ctx, ids[0], false); len(pub) != 1 || pub[0].Body != "public" {
		t.Errorf("public messages = %+v", pub)
	}
	if all, _ := store.Tickets().Messages(ctx, ids[0], true); len(all) != 2 {
		t.Errorf("all messages = %d", len(all))
	}

	// A failed transaction keeps nothing.
	err = store.Transaction(ctx, func(tx service.Store) error {
		if _, err := tx.Tickets().AddMessage(ctx, model.Message{TicketID: ids[1], AuthorID: cust.ID, Body: "rolled back"}); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("want the transaction error")
	}
	if msgs, _ := store.Tickets().Messages(ctx, ids[1], true); len(msgs) != 0 {
		t.Errorf("rolled-back message was kept: %+v", msgs)
	}
}

func TestKBFullTextSearch(t *testing.T) {
	ctx := context.Background()
	repo := NewKBRepository(newTestDB(t))

	pw, err := repo.Create(ctx, model.KBArticle{Title: "Resetting your password", Body: "Click forgot password on the login page."})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	refund, _ := repo.Create(ctx, model.KBArticle{Title: "Refunds", Body: "If you were charged twice, refunds take five days. Your password is not needed."})

	// Stemming: "reset" matches "Resetting"; title matches rank first.
	hits, err := repo.Search(ctx, "reset passwords", 5)
	if err != nil || len(hits) != 1 || hits[0].ID != pw.ID {
		t.Errorf("Search(reset passwords) = %+v, %v", hits, err)
	}
	hits, _ = repo.Search(ctx, "password", 5)
	if len(hits) != 2 || hits[0].ID != pw.ID {
		t.Errorf("ranking = %+v", hits)
	}
	if hits, _ = repo.Search(ctx, "charged -password", 5); len(hits) != 0 {
		t.Errorf("websearch negation ignored: %+v", hits)
	}
	if hits, _ = repo.Search(ctx, "'; DROP TABLE kb_articles;--", 5); len(hits) != 0 {
		t.Errorf("injection text matched: %+v", hits)
	}
	if _, err := repo.Get(ctx, refund.ID); err != nil {
		t.Errorf("table damaged: %v", err)
	}

	// The GIN index exists.
	var n int64
	repo.db.Raw(`SELECT count(*) FROM pg_indexes WHERE tablename = 'kb_articles' AND indexdef ILIKE '%USING gin%'`).Scan(&n)
	if n != 1 {
		t.Errorf("GIN index missing")
	}

	pw.Title = "Password help"
	if got, err := repo.Update(ctx, pw); err != nil || got.Title != "Password help" {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if hits, _ = repo.Search(ctx, "help", 5); len(hits) != 1 {
		t.Errorf("search column not regenerated after update: %+v", hits)
	}
	if _, err := repo.Update(ctx, model.KBArticle{ID: 0, Title: "x", Body: "y"}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}
	if all, _ := repo.List(ctx); len(all) < 2 {
		t.Errorf("List() = %d", len(all))
	}
	if err := repo.Delete(ctx, pw.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, pw.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Delete(missing): %v", err)
	}
}

func TestDraftsTriageAndStats(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	store := NewStore(db)
	users := NewUserRepository(db)
	cust, _ := users.Create(ctx, model.User{Email: "it-drafts@example.com", PasswordHash: "x", Role: model.RoleCustomer})
	staff, _ := users.Create(ctx, model.User{Email: "it-drafts-staff@example.com", PasswordHash: "x", Role: model.RoleStaff})
	tk, err := store.Tickets().Create(ctx, model.Ticket{CustomerID: cust.ID, Subject: "it drafts", Status: model.StatusOpen,
		Priority: model.PriorityMedium, Category: model.CategoryGeneral, TriageStatus: model.TriageRunning})
	if err != nil {
		t.Fatal(err)
	}

	ids, err := store.Tickets().NeedingTriage(ctx)
	if err != nil || !containsID(ids, tk.ID) {
		t.Errorf("NeedingTriage() = %v, %v; want it to include the interrupted ticket", ids, err)
	}
	if err := store.Tickets().SetTriageStatus(ctx, tk.ID, model.TriageDone, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.Tickets().SetTriageStatus(ctx, 0, model.TriageDone, ""); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("SetTriageStatus(missing): %v", err)
	}

	if _, err := store.Drafts().Latest(ctx, tk.ID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Latest(none): %v", err)
	}
	first, err := store.Drafts().Create(ctx, model.AIDraft{TicketID: tk.ID, Category: "billing", Priority: "high", Reply: "r1", Status: model.DraftPending})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Drafts().SupersedePending(ctx, tk.ID); err != nil {
		t.Fatal(err)
	}
	second, _ := store.Drafts().Create(ctx, model.AIDraft{TicketID: tk.ID, Category: "billing", Priority: "high", Reply: "r2", Status: model.DraftPending})
	latest, _ := store.Drafts().Latest(ctx, tk.ID)
	if latest.ID != second.ID || latest.ID == first.ID {
		t.Errorf("Latest() = %d", latest.ID)
	}
	now := time.Now()
	latest.Status, latest.ReviewedBy, latest.ReviewedAt = model.DraftApproved, &staff.ID, &now
	if got, err := store.Drafts().Update(ctx, latest); err != nil || got.Status != model.DraftApproved || got.ReviewedBy == nil {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if _, err := store.Drafts().Update(ctx, model.AIDraft{ID: 0}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("Update(missing): %v", err)
	}

	tk, _ = store.Tickets().Get(ctx, tk.ID)
	answered := tk.CreatedAt.Add(90 * time.Second)
	tk.FirstResponseAt = &answered
	_, _ = store.Tickets().Update(ctx, tk)

	st, err := store.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.TicketsByStatus[model.StatusOpen] < 1 || st.DraftsByStatus[model.DraftSuperseded] < 1 || st.DraftApprovalRate == nil || st.AvgFirstResponse == nil {
		t.Errorf("Stats() = %+v", st)
	}
}

func containsID(ids []uint, id uint) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
