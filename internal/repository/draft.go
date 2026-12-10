package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
)

// DraftRepository stores AI drafts in PostgreSQL.
type DraftRepository struct {
	db *gorm.DB
}

func (r *DraftRepository) Create(ctx context.Context, d model.AIDraft) (model.AIDraft, error) {
	err := r.db.WithContext(ctx).Create(&d).Error
	return d, err
}

func (r *DraftRepository) Latest(ctx context.Context, ticketID uint) (model.AIDraft, error) {
	var d model.AIDraft
	err := r.db.WithContext(ctx).Where("ticket_id = ?", ticketID).Order("id DESC").First(&d).Error
	return d, notFound(err)
}

func (r *DraftRepository) Update(ctx context.Context, d model.AIDraft) (model.AIDraft, error) {
	res := r.db.WithContext(ctx).Model(&model.AIDraft{}).Where("id = ?", d.ID).Updates(map[string]any{
		"reply":         d.Reply,
		"status":        d.Status,
		"edited":        d.Edited,
		"reject_reason": d.RejectReason,
		"reviewed_by":   d.ReviewedBy,
		"reviewed_at":   d.ReviewedAt,
	})
	if res.Error != nil {
		return model.AIDraft{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.AIDraft{}, service.ErrNotFound
	}
	var out model.AIDraft
	err := r.db.WithContext(ctx).First(&out, d.ID).Error
	return out, err
}

func (r *DraftRepository) SupersedePending(ctx context.Context, ticketID uint) error {
	return r.db.WithContext(ctx).Model(&model.AIDraft{}).
		Where("ticket_id = ? AND status = ?", ticketID, model.DraftPending).
		Update("status", model.DraftSuperseded).Error
}

// NeedingTriage returns tickets left pending or running (e.g. by a restart).
func (r *TicketRepository) NeedingTriage(ctx context.Context) ([]uint, error) {
	var ids []uint
	err := r.db.WithContext(ctx).Model(&model.Ticket{}).
		Where("triage_status IN ?", []string{model.TriagePending, model.TriageRunning}).
		Order("id").Pluck("id", &ids).Error
	return ids, err
}

type countRow struct {
	Status string
	N      int64
}

// stats runs the admin dashboard queries.
func stats(ctx context.Context, db *gorm.DB) (service.Stats, error) {
	db = db.WithContext(ctx)
	out := service.Stats{TicketsByStatus: map[string]int64{}, DraftsByStatus: map[string]int64{}}

	var rows []countRow
	if err := db.Model(&model.Ticket{}).Select("status, count(*) AS n").Group("status").Scan(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out.TicketsByStatus[r.Status] = r.N
	}
	rows = nil
	if err := db.Model(&model.AIDraft{}).Select("status, count(*) AS n").Group("status").Scan(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out.DraftsByStatus[r.Status] = r.N
	}
	if reviewed := out.DraftsByStatus[model.DraftApproved] + out.DraftsByStatus[model.DraftRejected]; reviewed > 0 {
		rate := float64(out.DraftsByStatus[model.DraftApproved]) / float64(reviewed)
		out.DraftApprovalRate = &rate
	}

	var avg sql.NullFloat64
	if err := db.Model(&model.Ticket{}).Where("first_response_at IS NOT NULL").
		Select("AVG(EXTRACT(EPOCH FROM first_response_at - created_at))::float8").Row().Scan(&avg); err != nil {
		return out, err
	}
	if avg.Valid {
		d := time.Duration(avg.Float64 * float64(time.Second))
		out.AvgFirstResponse = &d
	}
	err := db.Model(&model.Ticket{}).Where("triage_status = ?", model.TriageFailed).Count(&out.TriageFailed).Error
	return out, err
}

func (r *TicketRepository) SetTriageStatus(ctx context.Context, id uint, status, errMsg string) error {
	res := r.db.WithContext(ctx).Model(&model.Ticket{}).Where("id = ?", id).
		Updates(map[string]any{"triage_status": status, "triage_error": errMsg})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return service.ErrNotFound
	}
	return nil
}
