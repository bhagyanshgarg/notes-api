package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

type GormRefreshTokenRepository struct {
	db *gorm.DB
}

func NewGormRefreshTokenRepository(db *gorm.DB) *GormRefreshTokenRepository {
	return &GormRefreshTokenRepository{db: db}
}

func (r *GormRefreshTokenRepository) Create(ctx context.Context, t model.RefreshToken) error {
	t.ID = 0
	return r.db.WithContext(ctx).Create(&t).Error
}

// Consume deletes and returns the token in one statement (DELETE ... RETURNING),
// so two simultaneous refreshes with the same token cannot both succeed.
func (r *GormRefreshTokenRepository) Consume(ctx context.Context, hash string) (model.RefreshToken, error) {
	var deleted []model.RefreshToken
	res := r.db.WithContext(ctx).Clauses(clause.Returning{}).Where("token_hash = ?", hash).Delete(&deleted)
	if res.Error != nil {
		return model.RefreshToken{}, res.Error
	}
	if len(deleted) == 0 {
		return model.RefreshToken{}, service.ErrNotFound
	}
	return deleted[0], nil
}

func (r *GormRefreshTokenRepository) Delete(ctx context.Context, hash string) error {
	return r.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&model.RefreshToken{}).Error
}
