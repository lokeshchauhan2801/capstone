package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/middleware"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

type KBArticleRequest struct {
	Title string `json:"title" binding:"required,min=3,max=200"`
	Body  string `json:"body" binding:"required,max=20000"`
}

type KBArticleResponse struct {
	ID        uint      `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toKBResponse(a model.KBArticle) KBArticleResponse {
	return KBArticleResponse{ID: a.ID, Title: a.Title, Body: a.Body, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

type KBHandler struct {
	kb *service.KBService
}

func NewKBHandler(kb *service.KBService) *KBHandler {
	return &KBHandler{kb: kb}
}

// list returns all articles, or full-text matches for ?q=.
func (h *KBHandler) list(c *gin.Context) {
	articles, err := h.kb.List(c.Request.Context(), middleware.Actor(c), c.Query("q"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := make([]KBArticleResponse, 0, len(articles))
	for _, a := range articles {
		out = append(out, toKBResponse(a))
	}
	c.JSON(http.StatusOK, out)
}

func (h *KBHandler) get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	a, err := h.kb.Get(c.Request.Context(), middleware.Actor(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toKBResponse(a))
}

func (h *KBHandler) create(c *gin.Context) {
	var req KBArticleRequest
	if !bind(c, &req) {
		return
	}
	a, err := h.kb.Create(c.Request.Context(), middleware.Actor(c), req.Title, req.Body)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toKBResponse(a))
}

func (h *KBHandler) update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req KBArticleRequest
	if !bind(c, &req) {
		return
	}
	a, err := h.kb.Update(c.Request.Context(), middleware.Actor(c), id, req.Title, req.Body)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toKBResponse(a))
}

func (h *KBHandler) delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.kb.Delete(c.Request.Context(), middleware.Actor(c), id); err != nil {
		_ = c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}
