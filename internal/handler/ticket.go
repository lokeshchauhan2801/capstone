package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/middleware"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/pkg/response"
)

type CreateTicketRequest struct {
	Subject string `json:"subject" binding:"required,min=3,max=200"`
	Body    string `json:"body" binding:"required,max=10000"`
}

type ReplyRequest struct {
	Body     string `json:"body" binding:"required,max=10000"`
	Internal bool   `json:"internal"`
}

// UpdateTicketRequest is a staff PATCH; omitted fields are not changed.
// assignee_id 0 unassigns the ticket.
type UpdateTicketRequest struct {
	Status     *string `json:"status" binding:"omitempty,oneof=open in_progress waiting_customer resolved closed"`
	Priority   *string `json:"priority" binding:"omitempty,oneof=low medium high urgent"`
	Category   *string `json:"category" binding:"omitempty,oneof=billing technical account general"`
	AssigneeID *uint   `json:"assignee_id"`
}

// ListTicketsQuery are the filters for GET /tickets.
type ListTicketsQuery struct {
	Status   string `form:"status" binding:"omitempty,oneof=open in_progress waiting_customer resolved closed"`
	Priority string `form:"priority" binding:"omitempty,oneof=low medium high urgent"`
	Category string `form:"category" binding:"omitempty,oneof=billing technical account general"`
	Assignee string `form:"assignee" binding:"omitempty,oneof=me"`
	Page     int    `form:"page" binding:"omitempty,min=1"`
	Limit    int    `form:"limit" binding:"omitempty,min=1,max=100"`
}

type TicketResponse struct {
	ID              uint       `json:"id"`
	Subject         string     `json:"subject"`
	Status          string     `json:"status"`
	Priority        string     `json:"priority"`
	Category        string     `json:"category"`
	CustomerID      uint       `json:"customer_id"`
	AssigneeID      *uint      `json:"assignee_id"`
	TriageStatus    string     `json:"triage_status,omitempty"` // staff only
	TriageError     string     `json:"triage_error,omitempty"`  // staff only
	FirstResponseAt *time.Time `json:"first_response_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type MessageResponse struct {
	ID        uint      `json:"id"`
	AuthorID  uint      `json:"author_id"`
	Body      string    `json:"body"`
	Internal  bool      `json:"internal"`
	CreatedAt time.Time `json:"created_at"`
}

type TicketDetailResponse struct {
	TicketResponse
	Messages []MessageResponse `json:"messages"`
}

type TicketListResponse struct {
	Items []TicketResponse `json:"items"`
	Page  int              `json:"page"`
	Limit int              `json:"limit"`
	Total int64            `json:"total"`
}

func toTicketResponse(t model.Ticket, staff bool) TicketResponse {
	r := TicketResponse{
		ID: t.ID, Subject: t.Subject, Status: t.Status, Priority: t.Priority, Category: t.Category,
		CustomerID: t.CustomerID, AssigneeID: t.AssigneeID, FirstResponseAt: t.FirstResponseAt,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	if staff {
		r.TriageStatus, r.TriageError = t.TriageStatus, t.TriageError
	}
	return r
}

func toMessageResponse(m model.Message) MessageResponse {
	return MessageResponse{ID: m.ID, AuthorID: m.AuthorID, Body: m.Body, Internal: m.Internal, CreatedAt: m.CreatedAt}
}

func toDetailResponse(d service.TicketDetail, staff bool) TicketDetailResponse {
	out := TicketDetailResponse{TicketResponse: toTicketResponse(d.Ticket, staff), Messages: []MessageResponse{}}
	for _, m := range d.Messages {
		out.Messages = append(out.Messages, toMessageResponse(m))
	}
	return out
}

type TicketHandler struct {
	tickets *service.TicketService
}

func NewTicketHandler(tickets *service.TicketService) *TicketHandler {
	return &TicketHandler{tickets: tickets}
}

func (h *TicketHandler) create(c *gin.Context) {
	var req CreateTicketRequest
	if !bind(c, &req) {
		return
	}
	actor := middleware.Actor(c)
	d, err := h.tickets.Create(c.Request.Context(), actor, req.Subject, req.Body)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toDetailResponse(d, actor.IsStaff()))
}

func (h *TicketHandler) list(c *gin.Context) {
	var q ListTicketsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		_ = c.Error(response.FromBindError(err))
		return
	}
	actor := middleware.Actor(c)
	f := service.TicketFilter{Status: q.Status, Priority: q.Priority, Category: q.Category, Page: q.Page, Limit: q.Limit}
	tickets, total, err := h.tickets.List(c.Request.Context(), actor, f, q.Assignee == "me")
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := TicketListResponse{Items: []TicketResponse{}, Page: max(q.Page, 1), Limit: q.Limit, Total: total}
	if out.Limit == 0 {
		out.Limit = service.DefaultPageLimit
	}
	for _, t := range tickets {
		out.Items = append(out.Items, toTicketResponse(t, actor.IsStaff()))
	}
	c.JSON(http.StatusOK, out)
}

func (h *TicketHandler) get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	actor := middleware.Actor(c)
	d, err := h.tickets.Get(c.Request.Context(), actor, id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toDetailResponse(d, actor.IsStaff()))
}

func (h *TicketHandler) reply(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req ReplyRequest
	if !bind(c, &req) {
		return
	}
	m, err := h.tickets.Reply(c.Request.Context(), middleware.Actor(c), id, req.Body, req.Internal)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toMessageResponse(m))
}

func (h *TicketHandler) update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req UpdateTicketRequest
	if !bind(c, &req) {
		return
	}
	t, err := h.tickets.Update(c.Request.Context(), middleware.Actor(c), id, service.TicketUpdate{
		Status: req.Status, Priority: req.Priority, Category: req.Category, AssigneeID: req.AssigneeID,
	})
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toTicketResponse(t, true))
}
