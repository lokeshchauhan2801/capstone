package repository

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RefreshTokenRepository stores refresh token hashes in PostgreSQL.
type RefreshTokenRepository struct {
	db *gorm.DB
}

func NewRefreshTokenRepository(db *gorm.DB) *RefreshTokenRepository {
	return &RefreshTokenRepository{db: db}
}

func (r *RefreshTokenRepository) Create(ctx context.Context, t model.RefreshToken) error {
	return r.db.WithContext(ctx).Create(&t).Error
}

// Consume deletes the token with this hash and returns it, in one statement
// (DELETE ... RETURNING). If two requests use the same token at once, only
// one of them gets it back, so a refresh token works exactly once.
func (r *RefreshTokenRepository) Consume(ctx context.Context, hash string) (model.RefreshToken, error) {
	var t model.RefreshToken
	res := r.db.WithContext(ctx).Clauses(clause.Returning{}).
		Where("token_hash = ?", hash).Delete(&t)
	if res.Error != nil {
		return model.RefreshToken{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.RefreshToken{}, service.ErrNotFound
	}
	return t, nil
}

func (r *RefreshTokenRepository) DeleteByHash(ctx context.Context, hash string) error {
	return r.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&model.RefreshToken{}).Error
}
