package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

type GormUserRepository struct {
	db *gorm.DB
}

func NewGormUserRepository(db *gorm.DB) *GormUserRepository {
	return &GormUserRepository{db: db}
}

// Create relies on the unique index, not a check-then-insert, so two
// simultaneous registrations of one email cannot both succeed.
func (r *GormUserRepository) Create(ctx context.Context, u model.User) (model.User, error) {
	u.ID = 0
	if err := r.db.WithContext(ctx).Create(&u).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return model.User{}, service.ErrEmailTaken
		}
		return model.User{}, err
	}
	return u, nil
}

func (r *GormUserRepository) FindByEmail(ctx context.Context, email string) (model.User, error) {
	var u model.User
	err := r.db.WithContext(ctx).Where("email = ?", email).First(&u).Error
	return u, mapError(err)
}

func (r *GormUserRepository) FindByID(ctx context.Context, id uint) (model.User, error) {
	var u model.User
	err := r.db.WithContext(ctx).First(&u, id).Error
	return u, mapError(err)
}

func (r *GormUserRepository) List(ctx context.Context) ([]model.User, error) {
	users := []model.User{}
	if err := r.db.WithContext(ctx).Order("id").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}
