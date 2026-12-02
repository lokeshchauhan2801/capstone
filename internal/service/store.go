package service

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/model"
)

// TicketFilter selects tickets for a list. Zero values mean "any".
type TicketFilter struct {
	CustomerID uint // only this customer's tickets
	AssigneeID uint // only tickets assigned to this user
	Status     string
	Priority   string
	Category   string
	Queue      bool // staff queue order (priority, oldest first) instead of newest first
	Page       int
	Limit      int
}

// TicketRepository stores tickets and messages. Get returns ErrNotFound.
type TicketRepository interface {
	Create(ctx context.Context, t model.Ticket) (model.Ticket, error)
	Get(ctx context.Context, id uint) (model.Ticket, error)
	List(ctx context.Context, f TicketFilter) ([]model.Ticket, int64, error)
	Update(ctx context.Context, t model.Ticket) (model.Ticket, error)
	AddMessage(ctx context.Context, m model.Message) (model.Message, error)
	Messages(ctx context.Context, ticketID uint, includeInternal bool) ([]model.Message, error)
}

// Store gives access to the repositories that must change together, and
// runs a function in one database transaction: if fn returns an error,
// nothing it wrote is kept.
type Store interface {
	Tickets() TicketRepository
	Transaction(ctx context.Context, fn func(tx Store) error) error
}
