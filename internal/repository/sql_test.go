package repository

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// These tests need no database: GORM's DryRun mode builds the SQL without
// sending it, and a logger records it. They guard details that in-memory
// fakes cannot check, such as the full-text ranking and WHERE clauses.

type sqlRecorder struct {
	logger.Interface
	mu  sync.Mutex
	sql []string
}

func (r *sqlRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	s, _ := fc()
	r.mu.Lock()
	r.sql = append(r.sql, s)
	r.mu.Unlock()
}

func (r *sqlRecorder) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := strings.Join(r.sql, "\n")
	r.sql = nil
	return out
}

func dryRunDB(t *testing.T) (*gorm.DB, *sqlRecorder) {
	t.Helper()
	rec := &sqlRecorder{Interface: logger.Discard}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x sslmode=disable"}), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, rec
}

func TestGeneratedSQL(t *testing.T) {
	ctx := context.Background()
	db, rec := dryRunDB(t)
	store := NewStore(db)
	staff := uint(3)

	tests := []struct {
		name string
		run  func()
		want []string
	}{
		{"kb search is ranked by relevance", func() { _, _ = NewKBRepository(db).Search(ctx, "reset password", 3) },
			[]string{"WHERE search @@ websearch_to_tsquery('english', 'reset password')", "ORDER BY ts_rank(search, websearch_to_tsquery('english', 'reset password')) DESC, id", "LIMIT 3"}},
		{"staff queue: filters, priority order, paging", func() {
			_, _, _ = store.Tickets().List(ctx, service.TicketFilter{AssigneeID: 3, Status: "open", Queue: true, Page: 2, Limit: 10})
		}, []string{
			"SELECT count(*) FROM \"tickets\" WHERE assignee_id = 3 AND status = 'open'\n",
			"ORDER BY CASE priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, created_at ASC, id ASC LIMIT 10 OFFSET 10",
		}},
		{"customer list: own tickets, newest first", func() {
			_, _, _ = store.Tickets().List(ctx, service.TicketFilter{CustomerID: 7, Page: 1, Limit: 20})
		}, []string{"WHERE customer_id = 7 ORDER BY created_at DESC, id DESC LIMIT 20"}},
		{"customer view hides internal notes", func() { _, _ = store.Tickets().Messages(ctx, 5, false) },
			[]string{"WHERE ticket_id = 5 AND internal = FALSE"}},
		{"ticket update targets one row, even id 0", func() { _, _ = store.Tickets().Update(ctx, model.Ticket{ID: 0, AssigneeID: &staff}) },
			[]string{`UPDATE "tickets" SET`, `"assignee_id"=3`, "WHERE id = 0"}},
		{"triage status changes only triage columns", func() { _ = store.Tickets().SetTriageStatus(ctx, 5, "failed", "boom") },
			[]string{`UPDATE "tickets" SET "triage_error"='boom',"triage_status"='failed',"updated_at"=`, "WHERE id = 5"}},
		{"resume finds pending and interrupted tickets", func() { _, _ = store.Tickets().NeedingTriage(ctx) },
			[]string{"WHERE triage_status IN ('pending','running')"}},
		{"draft update targets one row", func() { _, _ = store.Drafts().Update(ctx, model.AIDraft{ID: 7, Status: "approved"}) },
			[]string{`UPDATE "ai_drafts" SET`, "WHERE id = 7"}},
		{"new draft supersedes pending ones", func() { _ = store.Drafts().SupersedePending(ctx, 5) },
			[]string{`UPDATE "ai_drafts" SET "status"='superseded' WHERE ticket_id = 5 AND status = 'pending'`}},
		{"kb update targets one row", func() { _, _ = NewKBRepository(db).Update(ctx, model.KBArticle{ID: 2, Title: "t", Body: "b"}) },
			[]string{`UPDATE "kb_articles" SET`, "WHERE id = 2"}},
		{"refresh token is consumed in one statement", func() { _, _ = NewRefreshTokenRepository(db).Consume(ctx, "abc") },
			[]string{`DELETE FROM "refresh_tokens" WHERE token_hash = 'abc' RETURNING *`}},
		{"role change targets one user", func() { _, _ = NewUserRepository(db).UpdateRole(ctx, 4, "staff") },
			[]string{`UPDATE "users" SET "role"='staff'`, "WHERE id = 4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec.take()
			tt.run()
			got := rec.take() + "\n"
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("SQL does not contain %q:\n%s", w, got)
				}
			}
		})
	}
}
