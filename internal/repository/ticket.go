package repository

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
)

// queueOrder is a fixed ORDER BY (never built from input): urgent first,
// then the oldest tickets, so nobody waits forever.
const queueOrder = `CASE priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, created_at ASC, id ASC`

// TicketRepository stores tickets and messages in PostgreSQL.
type TicketRepository struct {
	db *gorm.DB
}

func (r *TicketRepository) Create(ctx context.Context, t model.Ticket) (model.Ticket, error) {
	err := r.db.WithContext(ctx).Create(&t).Error
	return t, err
}

func (r *TicketRepository) Get(ctx context.Context, id uint) (model.Ticket, error) {
	var t model.Ticket
	err := r.db.WithContext(ctx).First(&t, id).Error
	return t, notFound(err)
}

func (r *TicketRepository) List(ctx context.Context, f service.TicketFilter) ([]model.Ticket, int64, error) {
	var total int64
	if err := r.filtered(ctx, f).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "created_at DESC, id DESC"
	if f.Queue {
		order = queueOrder
	}
	var tickets []model.Ticket
	err := r.filtered(ctx, f).Order(order).Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&tickets).Error
	return tickets, total, err
}

// filtered returns a fresh query with the filter's conditions, so Count and
// Find never share (and mutate) one statement.
func (r *TicketRepository) filtered(ctx context.Context, f service.TicketFilter) *gorm.DB {
	q := r.db.WithContext(ctx).Model(&model.Ticket{})
	if f.CustomerID != 0 {
		q = q.Where("customer_id = ?", f.CustomerID)
	}
	if f.AssigneeID != 0 {
		q = q.Where("assignee_id = ?", f.AssigneeID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Priority != "" {
		q = q.Where("priority = ?", f.Priority)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	return q
}

// Update saves the fields a ticket can change after it is created.
func (r *TicketRepository) Update(ctx context.Context, t model.Ticket) (model.Ticket, error) {
	res := r.db.WithContext(ctx).Model(&model.Ticket{}).Where("id = ?", t.ID).Updates(map[string]any{
		"status":            t.Status,
		"priority":          t.Priority,
		"category":          t.Category,
		"assignee_id":       t.AssigneeID,
		"triage_status":     t.TriageStatus,
		"triage_error":      t.TriageError,
		"first_response_at": t.FirstResponseAt,
	})
	if res.Error != nil {
		return model.Ticket{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.Ticket{}, service.ErrNotFound
	}
	return r.Get(ctx, t.ID)
}

func (r *TicketRepository) AddMessage(ctx context.Context, m model.Message) (model.Message, error) {
	err := r.db.WithContext(ctx).Create(&m).Error
	return m, err
}

func (r *TicketRepository) Messages(ctx context.Context, ticketID uint, includeInternal bool) ([]model.Message, error) {
	q := r.db.WithContext(ctx).Where("ticket_id = ?", ticketID)
	if !includeInternal {
		q = q.Where("internal = FALSE")
	}
	var msgs []model.Message
	err := q.Order("created_at ASC, id ASC").Find(&msgs).Error
	return msgs, err
}
