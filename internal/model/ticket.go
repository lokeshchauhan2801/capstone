package model

import (
	"slices"
	"time"
)

// Ticket statuses.
const (
	StatusOpen            = "open"
	StatusInProgress      = "in_progress"
	StatusWaitingCustomer = "waiting_customer"
	StatusResolved        = "resolved"
	StatusClosed          = "closed"
)

// Priorities, highest first.
const (
	PriorityUrgent = "urgent"
	PriorityHigh   = "high"
	PriorityMedium = "medium"
	PriorityLow    = "low"
)

// Categories.
const (
	CategoryBilling   = "billing"
	CategoryTechnical = "technical"
	CategoryAccount   = "account"
	CategoryGeneral   = "general"
)

// Triage statuses: where the AI agent is with a ticket.
const (
	TriagePending = "pending"
	TriageRunning = "running"
	TriageDone    = "done"
	TriageFailed  = "failed"
)

var (
	Priorities = []string{PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow}
	Categories = []string{CategoryBilling, CategoryTechnical, CategoryAccount, CategoryGeneral}
)

func ValidPriority(p string) bool { return slices.Contains(Priorities, p) }
func ValidCategory(c string) bool { return slices.Contains(Categories, c) }

// transitions lists the statuses staff may move a ticket to from each status.
// Closed is final.
var transitions = map[string][]string{
	StatusOpen:            {StatusInProgress, StatusWaitingCustomer, StatusResolved, StatusClosed},
	StatusInProgress:      {StatusOpen, StatusWaitingCustomer, StatusResolved, StatusClosed},
	StatusWaitingCustomer: {StatusOpen, StatusInProgress, StatusResolved, StatusClosed},
	StatusResolved:        {StatusOpen, StatusClosed},
	StatusClosed:          {},
}

// CanTransition reports whether a ticket may go from one status to another.
// Staying in the same status is always allowed.
func CanTransition(from, to string) bool {
	return from == to || slices.Contains(transitions[from], to)
}

type Ticket struct {
	ID              uint `gorm:"primaryKey"`
	CustomerID      uint
	Subject         string
	Status          string
	Priority        string
	Category        string
	AssigneeID      *uint
	TriageStatus    string
	TriageError     string
	FirstResponseAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type Message struct {
	ID        uint `gorm:"primaryKey"`
	TicketID  uint
	AuthorID  uint
	Body      string
	Internal  bool // internal notes are visible to staff only
	CreatedAt time.Time
}
