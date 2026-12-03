package model

import "time"

// Draft statuses. A new draft for a ticket supersedes older pending ones.
const (
	DraftPending    = "pending"
	DraftApproved   = "approved"
	DraftRejected   = "rejected"
	DraftSuperseded = "superseded"
)

// AIDraft is the triage agent's proposal for a ticket. Nothing in it reaches
// the customer until a staff member approves it.
type AIDraft struct {
	ID           uint `gorm:"primaryKey"`
	TicketID     uint
	Category     string
	Priority     string
	Reply        string
	Summary      string
	Model        string
	Steps        int
	Status       string
	Edited       bool // staff changed the reply before approving
	RejectReason string
	ReviewedBy   *uint
	ReviewedAt   *time.Time
	CreatedAt    time.Time
}

func (AIDraft) TableName() string { return "ai_drafts" }
