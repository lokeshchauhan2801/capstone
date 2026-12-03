package service

import (
	"context"
	"time"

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
	// NeedingTriage returns IDs of tickets whose triage is pending or was
	// running when the server stopped, oldest first.
	NeedingTriage(ctx context.Context) ([]uint, error)
	// SetTriageStatus changes only the triage columns, so it never
	// overwrites changes staff made while the agent was running.
	SetTriageStatus(ctx context.Context, id uint, status, errMsg string) error
}

// DraftRepository stores AI drafts. Latest returns ErrNotFound when a
// ticket has no draft.
type DraftRepository interface {
	Create(ctx context.Context, d model.AIDraft) (model.AIDraft, error)
	Latest(ctx context.Context, ticketID uint) (model.AIDraft, error)
	Update(ctx context.Context, d model.AIDraft) (model.AIDraft, error)
	// SupersedePending marks the ticket's pending drafts superseded.
	SupersedePending(ctx context.Context, ticketID uint) error
}

// Stats are the admin dashboard numbers.
type Stats struct {
	TicketsByStatus map[string]int64
	// AvgFirstResponse is the mean time from ticket creation to the first
	// public staff reply, over tickets that have one; nil if none do.
	AvgFirstResponse *time.Duration
	DraftsByStatus   map[string]int64
	// DraftApprovalRate is approved / (approved + rejected); nil if no draft
	// has been reviewed yet.
	DraftApprovalRate *float64
	TriageFailed      int64
}

// Store gives access to the repositories that must change together, and
// runs a function in one database transaction: if fn returns an error,
// nothing it wrote is kept.
type Store interface {
	Tickets() TicketRepository
	Drafts() DraftRepository
	Stats(ctx context.Context) (Stats, error)
	Transaction(ctx context.Context, fn func(tx Store) error) error
}
