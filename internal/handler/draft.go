package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/middleware"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

// ApproveRequest may carry an edited reply; without one, the draft's reply
// is sent as written. The body itself is optional.
type ApproveRequest struct {
	Reply *string `json:"reply" binding:"omitempty,max=4000"`
}

type RejectRequest struct {
	Reason string `json:"reason" binding:"max=500"`
}

type DraftResponse struct {
	ID           uint       `json:"id"`
	TicketID     uint       `json:"ticket_id"`
	Category     string     `json:"category"`
	Priority     string     `json:"priority"`
	Reply        string     `json:"reply"`
	Summary      string     `json:"summary"`
	Model        string     `json:"model"`
	Steps        int        `json:"steps"`
	Status       string     `json:"status"`
	Edited       bool       `json:"edited"`
	RejectReason string     `json:"reject_reason,omitempty"`
	ReviewedBy   *uint      `json:"reviewed_by"`
	ReviewedAt   *time.Time `json:"reviewed_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

func toDraftResponse(d model.AIDraft) DraftResponse {
	return DraftResponse{
		ID: d.ID, TicketID: d.TicketID, Category: d.Category, Priority: d.Priority, Reply: d.Reply,
		Summary: d.Summary, Model: d.Model, Steps: d.Steps, Status: d.Status, Edited: d.Edited,
		RejectReason: d.RejectReason, ReviewedBy: d.ReviewedBy, ReviewedAt: d.ReviewedAt, CreatedAt: d.CreatedAt,
	}
}

type ApproveResponse struct {
	Draft   DraftResponse   `json:"draft"`
	Message MessageResponse `json:"message"`
	Ticket  TicketResponse  `json:"ticket"`
}

type StatsResponse struct {
	TicketsByStatus         map[string]int64 `json:"tickets_by_status"`
	AvgFirstResponseSeconds *float64         `json:"avg_first_response_seconds"`
	DraftsByStatus          map[string]int64 `json:"drafts_by_status"`
	DraftApprovalRate       *float64         `json:"draft_approval_rate"`
	TriageFailed            int64            `json:"triage_failed"`
}

type DraftHandler struct {
	drafts *service.DraftService
}

func NewDraftHandler(drafts *service.DraftService) *DraftHandler {
	return &DraftHandler{drafts: drafts}
}

func (h *DraftHandler) latest(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	d, err := h.drafts.Latest(c.Request.Context(), middleware.Actor(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toDraftResponse(d))
}

func (h *DraftHandler) approve(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req ApproveRequest
	if c.Request.ContentLength != 0 && !bind(c, &req) {
		return
	}
	res, err := h.drafts.Approve(c.Request.Context(), middleware.Actor(c), id, req.Reply)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, ApproveResponse{
		Draft:   toDraftResponse(res.Draft),
		Message: toMessageResponse(res.Message),
		Ticket:  toTicketResponse(res.Ticket, true),
	})
}

func (h *DraftHandler) reject(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req RejectRequest
	if c.Request.ContentLength != 0 && !bind(c, &req) {
		return
	}
	d, err := h.drafts.Reject(c.Request.Context(), middleware.Actor(c), id, req.Reason)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toDraftResponse(d))
}

// rerun queues triage again and answers 202: the work happens later.
func (h *DraftHandler) rerun(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	t, err := h.drafts.Rerun(c.Request.Context(), middleware.Actor(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusAccepted, toTicketResponse(t, true))
}

func (h *DraftHandler) stats(c *gin.Context) {
	st, err := h.drafts.Stats(c.Request.Context(), middleware.Actor(c))
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := StatsResponse{
		TicketsByStatus: st.TicketsByStatus, DraftsByStatus: st.DraftsByStatus,
		DraftApprovalRate: st.DraftApprovalRate, TriageFailed: st.TriageFailed,
	}
	if st.AvgFirstResponse != nil {
		secs := st.AvgFirstResponse.Seconds()
		out.AvgFirstResponseSeconds = &secs
	}
	c.JSON(http.StatusOK, out)
}
