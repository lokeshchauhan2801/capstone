package repository

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// KBRepository stores knowledge-base articles in PostgreSQL.
type KBRepository struct {
	db *gorm.DB
}

func NewKBRepository(db *gorm.DB) *KBRepository {
	return &KBRepository{db: db}
}

// articleColumns leaves out the generated search column.
var articleColumns = []string{"id", "title", "body", "created_at", "updated_at"}

func (r *KBRepository) List(ctx context.Context) ([]model.KBArticle, error) {
	var out []model.KBArticle
	err := r.db.WithContext(ctx).Select(articleColumns).Order("title, id").Find(&out).Error
	return out, err
}

// Search runs a full-text query (websearch syntax: words, "phrases", -not)
// against the GIN-indexed search column, best matches first. The query is a
// bound parameter, never part of the SQL text.
func (r *KBRepository) Search(ctx context.Context, query string, limit int) ([]model.KBArticle, error) {
	var out []model.KBArticle
	err := r.db.WithContext(ctx).Select(articleColumns).
		Where("search @@ websearch_to_tsquery('english', ?)", query).
		Order(clause.OrderBy{Expression: clause.Expr{
			SQL:  "ts_rank(search, websearch_to_tsquery('english', ?)) DESC, id",
			Vars: []any{query},
		}}).
		Limit(limit).Find(&out).Error
	return out, err
}

func (r *KBRepository) Get(ctx context.Context, id uint) (model.KBArticle, error) {
	var a model.KBArticle
	err := r.db.WithContext(ctx).Select(articleColumns).First(&a, id).Error
	return a, notFound(err)
}

func (r *KBRepository) Create(ctx context.Context, a model.KBArticle) (model.KBArticle, error) {
	err := r.db.WithContext(ctx).Select("title", "body").Create(&a).Error
	if err != nil {
		return model.KBArticle{}, err
	}
	return r.Get(ctx, a.ID)
}

func (r *KBRepository) Update(ctx context.Context, a model.KBArticle) (model.KBArticle, error) {
	res := r.db.WithContext(ctx).Model(&model.KBArticle{}).Where("id = ?", a.ID).
		Updates(map[string]any{"title": a.Title, "body": a.Body})
	if res.Error != nil {
		return model.KBArticle{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.KBArticle{}, service.ErrNotFound
	}
	return r.Get(ctx, a.ID)
}

func (r *KBRepository) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.KBArticle{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return service.ErrNotFound
	}
	return nil
}
