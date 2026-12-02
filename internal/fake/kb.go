package fake

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

// KBRepo is an in-memory service.KBRepository. Search is a simple stand-in
// for PostgreSQL full-text search: an article matches when it contains
// every query word (case-insensitive); title matches rank first.
type KBRepo struct {
	mu       sync.Mutex
	articles map[uint]model.KBArticle
	nextID   uint
}

func NewKBRepo() *KBRepo {
	return &KBRepo{articles: map[uint]model.KBArticle{}, nextID: 1}
}

func (r *KBRepo) List(_ context.Context) ([]model.KBArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]model.KBArticle, 0, len(r.articles))
	for _, a := range r.articles {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (r *KBRepo) Search(_ context.Context, query string, limit int) ([]model.KBArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	words := strings.Fields(strings.ToLower(query))
	type hit struct {
		a     model.KBArticle
		score int
	}
	var hits []hit
	for _, a := range r.articles {
		title, body := strings.ToLower(a.Title), strings.ToLower(a.Body)
		score := 0
		for _, w := range words {
			switch {
			case strings.Contains(title, w):
				score += 2
			case strings.Contains(body, w):
				score++
			default:
				score = -1
			}
			if score < 0 {
				break
			}
		}
		if score > 0 {
			hits = append(hits, hit{a, score})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].a.ID < hits[j].a.ID
	})
	out := []model.KBArticle{}
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].a)
	}
	return out, nil
}

func (r *KBRepo) Get(_ context.Context, id uint) (model.KBArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.articles[id]
	if !ok {
		return model.KBArticle{}, service.ErrNotFound
	}
	return a, nil
}

func (r *KBRepo) Create(_ context.Context, a model.KBArticle) (model.KBArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a.ID = r.nextID
	r.nextID++
	a.CreatedAt, a.UpdatedAt = time.Now(), time.Now()
	r.articles[a.ID] = a
	return a, nil
}

func (r *KBRepo) Update(_ context.Context, a model.KBArticle) (model.KBArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old, ok := r.articles[a.ID]
	if !ok {
		return model.KBArticle{}, service.ErrNotFound
	}
	a.CreatedAt, a.UpdatedAt = old.CreatedAt, time.Now()
	r.articles[a.ID] = a
	return a, nil
}

func (r *KBRepo) Delete(_ context.Context, id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.articles[id]; !ok {
		return service.ErrNotFound
	}
	delete(r.articles, id)
	return nil
}
