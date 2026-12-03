package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
)

var (
	ErrNoDraft         = appErr(http.StatusNotFound, "no_draft", "this ticket has no AI draft yet")
	ErrDraftNotPending = appErr(http.StatusConflict, "draft_not_pending", "the latest draft was already approved, rejected or replaced")
)

// ApproveResult is what approving a draft produced.
type ApproveResult struct {
	Draft   model.AIDraft
	Message model.Message
	Ticket  model.Ticket
}

// DraftService lets staff review AI drafts. The agent can never send a
// reply on its own: the only code path that turns a draft into a message
// to the customer is Approve, which requires a staff caller.
type DraftService struct {
	store  Store
	triage Enqueuer
	now    func() time.Time
}

func NewDraftService(store Store, triage Enqueuer) *DraftService {
	return &DraftService{store: store, triage: triage, now: time.Now}
}

// Latest returns the newest draft for a ticket.
func (s *DraftService) Latest(ctx context.Context, actor Actor, ticketID uint) (model.AIDraft, error) {
	if !actor.IsStaff() {
		return model.AIDraft{}, ErrForbidden
	}
	if _, err := s.store.Tickets().Get(ctx, ticketID); err != nil {
		return model.AIDraft{}, err
	}
	d, err := s.store.Drafts().Latest(ctx, ticketID)
	if err == ErrNotFound {
		return model.AIDraft{}, ErrNoDraft
	}
	return d, err
}

// Approve posts the draft's reply (or the staff member's edited version) to
// the customer as the staff member, applies the draft's category and
// priority, sets the ticket to waiting_customer and marks the draft
// approved — all in one transaction, so it all happens or none of it does.
func (s *DraftService) Approve(ctx context.Context, actor Actor, ticketID uint, editedReply *string) (ApproveResult, error) {
	if !actor.IsStaff() {
		return ApproveResult{}, ErrForbidden
	}
	var out ApproveResult
	err := s.store.Transaction(ctx, func(tx Store) error {
		t, d, err := s.pendingDraft(ctx, tx, ticketID)
		if err != nil {
			return err
		}
		if t.Status == model.StatusClosed {
			return ErrTicketClosed
		}
		reply := d.Reply
		if editedReply != nil {
			edited := strings.TrimSpace(*editedReply)
			if edited == "" {
				return ErrBlankText
			}
			d.Edited = edited != d.Reply
			reply = edited
		}

		msg, err := tx.Tickets().AddMessage(ctx, model.Message{TicketID: t.ID, AuthorID: actor.UserID, Body: reply})
		if err != nil {
			return err
		}
		now := s.now()
		t.Category, t.Priority, t.Status = d.Category, d.Priority, model.StatusWaitingCustomer
		if t.FirstResponseAt == nil {
			t.FirstResponseAt = &now
		}
		if t, err = tx.Tickets().Update(ctx, t); err != nil {
			return err
		}
		d.Reply = reply
		d.Status, d.ReviewedBy, d.ReviewedAt = model.DraftApproved, &actor.UserID, &now
		if d, err = tx.Drafts().Update(ctx, d); err != nil {
			return err
		}
		out = ApproveResult{Draft: d, Message: msg, Ticket: t}
		return nil
	})
	return out, err
}

// Reject marks the latest draft rejected; nothing is sent.
func (s *DraftService) Reject(ctx context.Context, actor Actor, ticketID uint, reason string) (model.AIDraft, error) {
	if !actor.IsStaff() {
		return model.AIDraft{}, ErrForbidden
	}
	var out model.AIDraft
	err := s.store.Transaction(ctx, func(tx Store) error {
		_, d, err := s.pendingDraft(ctx, tx, ticketID)
		if err != nil {
			return err
		}
		now := s.now()
		d.Status, d.RejectReason = model.DraftRejected, strings.TrimSpace(reason)
		d.ReviewedBy, d.ReviewedAt = &actor.UserID, &now
		out, err = tx.Drafts().Update(ctx, d)
		return err
	})
	return out, err
}

// Rerun queues the ticket for triage again, e.g. after a failure.
func (s *DraftService) Rerun(ctx context.Context, actor Actor, ticketID uint) (model.Ticket, error) {
	if !actor.IsStaff() {
		return model.Ticket{}, ErrForbidden
	}
	t, err := s.store.Tickets().Get(ctx, ticketID)
	if err != nil {
		return model.Ticket{}, err
	}
	if t.Status == model.StatusClosed {
		return model.Ticket{}, ErrTicketClosed
	}
	if err := s.store.Tickets().SetTriageStatus(ctx, t.ID, model.TriagePending, ""); err != nil {
		return model.Ticket{}, err
	}
	t.TriageStatus, t.TriageError = model.TriagePending, ""
	if s.triage != nil {
		s.triage.Enqueue(t.ID)
	}
	return t, nil
}

// Stats returns the admin dashboard numbers.
func (s *DraftService) Stats(ctx context.Context, actor Actor) (Stats, error) {
	if !actor.IsAdmin() {
		return Stats{}, ErrForbidden
	}
	return s.store.Stats(ctx)
}

func (s *DraftService) pendingDraft(ctx context.Context, tx Store, ticketID uint) (model.Ticket, model.AIDraft, error) {
	t, err := tx.Tickets().Get(ctx, ticketID)
	if err != nil {
		return model.Ticket{}, model.AIDraft{}, err
	}
	d, err := tx.Drafts().Latest(ctx, ticketID)
	if err == ErrNotFound {
		return model.Ticket{}, model.AIDraft{}, ErrNoDraft
	}
	if err != nil {
		return model.Ticket{}, model.AIDraft{}, err
	}
	if d.Status != model.DraftPending {
		return model.Ticket{}, model.AIDraft{}, ErrDraftNotPending
	}
	return t, d, nil
}
