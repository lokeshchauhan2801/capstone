package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

type draftEnv struct {
	*ticketEnv
	drafts *service.DraftService
	id     uint // ana's ticket with a pending draft
}

func newDrafts(t *testing.T) *draftEnv {
	t.Helper()
	env := newTickets(t)
	id := env.raise(t, env.ana, "Charged twice")
	if _, err := env.store.Drafts().Create(context.Background(), model.AIDraft{
		TicketID: id, Category: model.CategoryBilling, Priority: model.PriorityHigh,
		Reply: "We will refund the extra charge.", Summary: "double charge", Status: model.DraftPending,
	}); err != nil {
		t.Fatal(err)
	}
	return &draftEnv{ticketEnv: env, drafts: service.NewDraftService(env.store, env.queue), id: id}
}

func TestLatestDraft(t *testing.T) {
	ctx := context.Background()
	env := newDrafts(t)
	if d, err := env.drafts.Latest(ctx, env.sam, env.id); err != nil || d.Status != model.DraftPending {
		t.Errorf("Latest() = %+v, %v", d, err)
	}
	other := env.raise(t, env.bob, "No draft yet")
	for _, tt := range []struct {
		name    string
		actor   service.Actor
		id      uint
		wantErr error
	}{
		{"customer cannot see drafts", env.ana, env.id, service.ErrForbidden},
		{"no draft yet", env.sam, other, service.ErrNoDraft},
		{"missing ticket", env.sam, 999, service.ErrNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := env.drafts.Latest(ctx, tt.actor, tt.id); !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestApproveDraft(t *testing.T) {
	ctx := context.Background()

	t.Run("posts the reply as staff, applies the draft and waits for the customer", func(t *testing.T) {
		env := newDrafts(t)
		res, err := env.drafts.Approve(ctx, env.sam, env.id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.Message.AuthorID != env.sam.UserID || res.Message.Body != "We will refund the extra charge." || res.Message.Internal {
			t.Errorf("message = %+v", res.Message)
		}
		tk := res.Ticket
		if tk.Status != model.StatusWaitingCustomer || tk.Category != model.CategoryBilling || tk.Priority != model.PriorityHigh || tk.FirstResponseAt == nil {
			t.Errorf("ticket = %+v", tk)
		}
		if d := res.Draft; d.Status != model.DraftApproved || d.ReviewedBy == nil || *d.ReviewedBy != env.sam.UserID || d.ReviewedAt == nil || d.Edited {
			t.Errorf("draft = %+v", d)
		}
		// The customer now sees the reply.
		detail, _ := env.svc.Get(ctx, env.ana, env.id)
		if last := detail.Messages[len(detail.Messages)-1]; last.Body != "We will refund the extra charge." {
			t.Errorf("customer sees %+v", last)
		}
		if _, err := env.drafts.Approve(ctx, env.sam, env.id, nil); !errors.Is(err, service.ErrDraftNotPending) {
			t.Errorf("second approve: %v, want ErrDraftNotPending", err)
		}
	})

	t.Run("edited reply", func(t *testing.T) {
		env := newDrafts(t)
		res, err := env.drafts.Approve(ctx, env.root, env.id, ptr("  Refund sent today.  "))
		if err != nil || res.Message.Body != "Refund sent today." || !res.Draft.Edited || res.Draft.Reply != "Refund sent today." {
			t.Errorf("Approve() = %+v, %v", res, err)
		}
	})

	for _, tt := range []struct {
		name    string
		setup   func(*draftEnv)
		actor   func(*draftEnv) service.Actor
		reply   *string
		wantErr error
	}{
		{"customer cannot approve", nil, func(e *draftEnv) service.Actor { return e.ana }, nil, service.ErrForbidden},
		{"blank edited reply", nil, func(e *draftEnv) service.Actor { return e.sam }, ptr("  "), service.ErrBlankText},
		{"closed ticket", func(e *draftEnv) { e.setStatus(t, e.id, model.StatusClosed) }, func(e *draftEnv) service.Actor { return e.sam }, nil, service.ErrTicketClosed},
		{"rejected draft", func(e *draftEnv) { _, _ = e.drafts.Reject(ctx, e.sam, e.id, "") }, func(e *draftEnv) service.Actor { return e.sam }, nil, service.ErrDraftNotPending},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newDrafts(t)
			if tt.setup != nil {
				tt.setup(env)
			}
			if _, err := env.drafts.Approve(ctx, tt.actor(env), env.id, tt.reply); !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}

	t.Run("one transaction: a failure keeps nothing", func(t *testing.T) {
		env := newDrafts(t)
		env.store.FailNextMessage = errors.New("db error")
		if _, err := env.drafts.Approve(ctx, env.sam, env.id, nil); err == nil {
			t.Fatal("want an error")
		}
		d, _ := env.drafts.Latest(ctx, env.sam, env.id)
		tk, _ := env.svc.Get(ctx, env.sam, env.id)
		if d.Status != model.DraftPending || tk.Ticket.Status != model.StatusOpen || tk.Ticket.Category != model.CategoryGeneral {
			t.Errorf("after rollback: draft %s, ticket %s/%s", d.Status, tk.Ticket.Status, tk.Ticket.Category)
		}
	})

	t.Run("no draft", func(t *testing.T) {
		env := newDrafts(t)
		other := env.raise(t, env.bob, "Other")
		if _, err := env.drafts.Approve(ctx, env.sam, other, nil); !errors.Is(err, service.ErrNoDraft) {
			t.Errorf("error = %v", err)
		}
		if _, err := env.drafts.Approve(ctx, env.sam, 999, nil); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("missing ticket: %v", err)
		}
	})
}

func TestRejectDraft(t *testing.T) {
	ctx := context.Background()
	env := newDrafts(t)
	if _, err := env.drafts.Reject(ctx, env.ana, env.id, "x"); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("customer reject: %v", err)
	}
	d, err := env.drafts.Reject(ctx, env.sam, env.id, "  wrong refund policy ")
	if err != nil || d.Status != model.DraftRejected || d.RejectReason != "wrong refund policy" || d.ReviewedBy == nil {
		t.Errorf("Reject() = %+v, %v", d, err)
	}
	if detail, _ := env.svc.Get(ctx, env.ana, env.id); len(detail.Messages) != 1 {
		t.Error("rejecting sent a message")
	}
	if _, err := env.drafts.Reject(ctx, env.sam, env.id, ""); !errors.Is(err, service.ErrDraftNotPending) {
		t.Errorf("second reject: %v", err)
	}
}

func TestRerunTriage(t *testing.T) {
	ctx := context.Background()
	env := newDrafts(t)
	_ = env.store.Tickets().SetTriageStatus(ctx, env.id, model.TriageFailed, "llm status 500")
	env.queue.ids = nil

	tk, err := env.drafts.Rerun(ctx, env.sam, env.id)
	if err != nil || tk.TriageStatus != model.TriagePending || tk.TriageError != "" {
		t.Fatalf("Rerun() = %+v, %v", tk, err)
	}
	if len(env.queue.ids) != 1 || env.queue.ids[0] != env.id {
		t.Errorf("queued %v", env.queue.ids)
	}
	if _, err := env.drafts.Rerun(ctx, env.ana, env.id); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("customer: %v", err)
	}
	if _, err := env.drafts.Rerun(ctx, env.sam, 999); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	env.setStatus(t, env.id, model.StatusClosed)
	if _, err := env.drafts.Rerun(ctx, env.sam, env.id); !errors.Is(err, service.ErrTicketClosed) {
		t.Errorf("closed: %v", err)
	}
}

func TestStats(t *testing.T) {
	ctx := context.Background()
	env := newDrafts(t)
	if _, err := env.drafts.Stats(ctx, env.sam); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("staff: %v", err)
	}
	st, err := env.drafts.Stats(ctx, env.root)
	if err != nil || st.DraftApprovalRate != nil || st.AvgFirstResponse != nil {
		t.Fatalf("empty stats = %+v, %v", st, err)
	}

	_, _ = env.drafts.Approve(ctx, env.sam, env.id, nil) // approved, first response set
	second := env.raise(t, env.bob, "Second")
	_, _ = env.store.Drafts().Create(ctx, model.AIDraft{TicketID: second, Category: "general", Priority: "low", Reply: "r", Status: model.DraftPending})
	_, _ = env.drafts.Reject(ctx, env.sam, second, "")
	_ = env.store.Tickets().SetTriageStatus(ctx, second, model.TriageFailed, "x")

	st, _ = env.drafts.Stats(ctx, env.root)
	if st.TicketsByStatus[model.StatusWaitingCustomer] != 1 || st.TicketsByStatus[model.StatusOpen] != 1 {
		t.Errorf("tickets by status = %v", st.TicketsByStatus)
	}
	if st.DraftApprovalRate == nil || *st.DraftApprovalRate != 0.5 {
		t.Errorf("approval rate = %v, want 0.5", st.DraftApprovalRate)
	}
	if st.AvgFirstResponse == nil || *st.AvgFirstResponse <= 0 || st.TriageFailed != 1 {
		t.Errorf("avg first response = %v, failed = %d", st.AvgFirstResponse, st.TriageFailed)
	}
}
