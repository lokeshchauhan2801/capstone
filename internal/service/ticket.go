package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
)

const (
	DefaultPageLimit = 20
	MaxPageLimit     = 100
)

var (
	ErrTicketClosed      = appErr(http.StatusConflict, "ticket_closed", "the ticket is closed")
	ErrInvalidTransition = appErr(http.StatusConflict, "invalid_transition", "that status change is not allowed")
	ErrInvalidAssignee   = appErr(http.StatusBadRequest, "invalid_assignee", "assignee must be a staff member or admin")
	ErrEmptyUpdate       = appErr(http.StatusBadRequest, "empty_update", "send at least one of status, priority, category, assignee_id")
	ErrBlankText         = appErr(http.StatusBadRequest, "blank_text", "subject and message must not be blank")
	ErrCustomerOnly      = appErr(http.StatusForbidden, "customers_only", "only customers can raise tickets")
	ErrInternalStaffOnly = appErr(http.StatusForbidden, "internal_staff_only", "only staff can send internal notes")
)

// TicketDetail is a ticket with the messages the caller may see.
type TicketDetail struct {
	Ticket   model.Ticket
	Messages []model.Message
}

// TicketUpdate is a staff change; nil fields are left as they are.
// AssigneeID 0 unassigns the ticket.
type TicketUpdate struct {
	Status     *string
	Priority   *string
	Category   *string
	AssigneeID *uint
}

// Enqueuer queues a ticket for AI triage. nil means no triage.
type Enqueuer interface {
	Enqueue(ticketID uint) bool
}

type TicketService struct {
	store  Store
	users  UserRepository
	triage Enqueuer
	now    func() time.Time
}

func NewTicketService(store Store, users UserRepository, triage Enqueuer) *TicketService {
	return &TicketService{store: store, users: users, triage: triage, now: time.Now}
}

// Create raises a ticket for the calling customer with its first message.
// It returns at once; AI triage runs in the background.
func (s *TicketService) Create(ctx context.Context, actor Actor, subject, body string) (TicketDetail, error) {
	if actor.Role != model.RoleCustomer {
		return TicketDetail{}, ErrCustomerOnly
	}
	subject, body = strings.TrimSpace(subject), strings.TrimSpace(body)
	if subject == "" || body == "" {
		return TicketDetail{}, ErrBlankText
	}

	var out TicketDetail
	err := s.store.Transaction(ctx, func(tx Store) error {
		t, err := tx.Tickets().Create(ctx, model.Ticket{
			CustomerID:   actor.UserID,
			Subject:      subject,
			Status:       model.StatusOpen,
			Priority:     model.PriorityMedium,
			Category:     model.CategoryGeneral,
			TriageStatus: model.TriagePending,
		})
		if err != nil {
			return err
		}
		m, err := tx.Tickets().AddMessage(ctx, model.Message{TicketID: t.ID, AuthorID: actor.UserID, Body: body})
		if err != nil {
			return err
		}
		out = TicketDetail{Ticket: t, Messages: []model.Message{m}}
		return nil
	})
	if err != nil {
		return TicketDetail{}, err
	}
	if s.triage != nil {
		// If the queue is full the ticket stays pending and is picked up by
		// the pool's next Resume, so it is never lost.
		s.triage.Enqueue(out.Ticket.ID)
	}
	return out, nil
}

// List returns customers their own tickets (newest first) and staff the
// queue (urgent first, then oldest first), with filters and paging.
func (s *TicketService) List(ctx context.Context, actor Actor, f TicketFilter, assignedToMe bool) ([]model.Ticket, int64, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 {
		f.Limit = DefaultPageLimit
	}
	if f.Limit > MaxPageLimit {
		f.Limit = MaxPageLimit
	}
	f.AssigneeID, f.CustomerID, f.Queue = 0, 0, false
	if actor.IsStaff() {
		f.Queue = true
		if assignedToMe {
			f.AssigneeID = actor.UserID
		}
	} else {
		f.CustomerID = actor.UserID
	}
	return s.store.Tickets().List(ctx, f)
}

// Get returns a ticket and its messages. Customers only see their own
// tickets (others are reported as not found, so IDs leak nothing) and never
// see internal notes.
func (s *TicketService) Get(ctx context.Context, actor Actor, id uint) (TicketDetail, error) {
	t, err := s.visibleTicket(ctx, s.store.Tickets(), actor, id)
	if err != nil {
		return TicketDetail{}, err
	}
	msgs, err := s.store.Tickets().Messages(ctx, id, actor.IsStaff())
	if err != nil {
		return TicketDetail{}, err
	}
	return TicketDetail{Ticket: t, Messages: msgs}, nil
}

// Reply adds a message. Status rules:
//   - closed tickets take no replies;
//   - a public staff reply sets waiting_customer and, the first time,
//     first_response_at;
//   - a customer reply to a waiting_customer or resolved ticket reopens it;
//   - internal notes (staff only) never change the status.
func (s *TicketService) Reply(ctx context.Context, actor Actor, id uint, body string, internal bool) (model.Message, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return model.Message{}, ErrBlankText
	}
	if internal && !actor.IsStaff() {
		return model.Message{}, ErrInternalStaffOnly
	}

	var out model.Message
	err := s.store.Transaction(ctx, func(tx Store) error {
		t, err := s.visibleTicket(ctx, tx.Tickets(), actor, id)
		if err != nil {
			return err
		}
		if t.Status == model.StatusClosed {
			return ErrTicketClosed
		}
		out, err = tx.Tickets().AddMessage(ctx, model.Message{TicketID: id, AuthorID: actor.UserID, Body: body, Internal: internal})
		if err != nil {
			return err
		}
		if internal {
			return nil
		}
		if actor.IsStaff() {
			s.markStaffReplied(&t)
		} else if t.Status == model.StatusWaitingCustomer || t.Status == model.StatusResolved {
			t.Status = model.StatusOpen
		}
		_, err = tx.Tickets().Update(ctx, t)
		return err
	})
	return out, err
}

// Update lets staff change status (following the allowed transitions),
// priority, category and assignee.
func (s *TicketService) Update(ctx context.Context, actor Actor, id uint, u TicketUpdate) (model.Ticket, error) {
	if !actor.IsStaff() {
		return model.Ticket{}, ErrForbidden
	}
	if u.Status == nil && u.Priority == nil && u.Category == nil && u.AssigneeID == nil {
		return model.Ticket{}, ErrEmptyUpdate
	}
	t, err := s.store.Tickets().Get(ctx, id)
	if err != nil {
		return model.Ticket{}, err
	}
	if u.Status != nil {
		if !model.CanTransition(t.Status, *u.Status) {
			return model.Ticket{}, ErrInvalidTransition
		}
		t.Status = *u.Status
	}
	if u.Priority != nil {
		t.Priority = *u.Priority
	}
	if u.Category != nil {
		t.Category = *u.Category
	}
	if u.AssigneeID != nil {
		if *u.AssigneeID == 0 {
			t.AssigneeID = nil
		} else {
			assignee, err := s.users.GetByID(ctx, *u.AssigneeID)
			if err != nil || (assignee.Role != model.RoleStaff && assignee.Role != model.RoleAdmin) {
				return model.Ticket{}, ErrInvalidAssignee
			}
			t.AssigneeID = &assignee.ID
		}
	}
	return s.store.Tickets().Update(ctx, t)
}

// markStaffReplied applies the effects of a public staff reply.
func (s *TicketService) markStaffReplied(t *model.Ticket) {
	t.Status = model.StatusWaitingCustomer
	if t.FirstResponseAt == nil {
		now := s.now()
		t.FirstResponseAt = &now
	}
}

// visibleTicket loads a ticket the caller may see. A customer asking for
// someone else's ticket gets ErrNotFound, exactly like a missing ID.
func (s *TicketService) visibleTicket(ctx context.Context, tickets TicketRepository, actor Actor, id uint) (model.Ticket, error) {
	t, err := tickets.Get(ctx, id)
	if err != nil {
		return model.Ticket{}, err
	}
	if !actor.IsStaff() && t.CustomerID != actor.UserID {
		return model.Ticket{}, ErrNotFound
	}
	return t, nil
}
