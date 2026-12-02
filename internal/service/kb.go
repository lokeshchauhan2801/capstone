package service

import (
	"context"
	"strings"

	"github.com/lokeshchauhan2801/capstone/internal/model"
)

const kbSearchLimit = 20

// KBRepository stores knowledge-base articles. Get, Update and Delete
// return ErrNotFound for a missing article.
type KBRepository interface {
	List(ctx context.Context) ([]model.KBArticle, error)
	Search(ctx context.Context, query string, limit int) ([]model.KBArticle, error)
	Get(ctx context.Context, id uint) (model.KBArticle, error)
	Create(ctx context.Context, a model.KBArticle) (model.KBArticle, error)
	Update(ctx context.Context, a model.KBArticle) (model.KBArticle, error)
	Delete(ctx context.Context, id uint) error
}

// KBService: staff read the knowledge base; only admins write it.
type KBService struct {
	repo KBRepository
}

func NewKBService(repo KBRepository) *KBService {
	return &KBService{repo: repo}
}

// List returns all articles, or the best full-text matches for query.
func (s *KBService) List(ctx context.Context, actor Actor, query string) ([]model.KBArticle, error) {
	if !actor.IsStaff() {
		return nil, ErrForbidden
	}
	if q := strings.TrimSpace(query); q != "" {
		return s.repo.Search(ctx, q, kbSearchLimit)
	}
	return s.repo.List(ctx)
}

func (s *KBService) Get(ctx context.Context, actor Actor, id uint) (model.KBArticle, error) {
	if !actor.IsStaff() {
		return model.KBArticle{}, ErrForbidden
	}
	return s.repo.Get(ctx, id)
}

func (s *KBService) Create(ctx context.Context, actor Actor, title, body string) (model.KBArticle, error) {
	a, err := s.validArticle(actor, title, body)
	if err != nil {
		return model.KBArticle{}, err
	}
	return s.repo.Create(ctx, a)
}

func (s *KBService) Update(ctx context.Context, actor Actor, id uint, title, body string) (model.KBArticle, error) {
	a, err := s.validArticle(actor, title, body)
	if err != nil {
		return model.KBArticle{}, err
	}
	a.ID = id
	return s.repo.Update(ctx, a)
}

func (s *KBService) Delete(ctx context.Context, actor Actor, id uint) error {
	if !actor.IsAdmin() {
		return ErrForbidden
	}
	return s.repo.Delete(ctx, id)
}

func (s *KBService) validArticle(actor Actor, title, body string) (model.KBArticle, error) {
	if !actor.IsAdmin() {
		return model.KBArticle{}, ErrForbidden
	}
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || body == "" {
		return model.KBArticle{}, ErrBlankText
	}
	return model.KBArticle{Title: title, Body: body}, nil
}
