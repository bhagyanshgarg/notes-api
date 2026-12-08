// Package repository holds the PostgreSQL storage implementation.
package repository

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

type GormNoteRepository struct {
	db *gorm.DB
}

func NewGormNoteRepository(db *gorm.DB) *GormNoteRepository {
	return &GormNoteRepository{db: db}
}

func (r *GormNoteRepository) Create(ctx context.Context, n model.Note) (model.Note, error) {
	n.ID = 0
	if err := r.db.WithContext(ctx).Create(&n).Error; err != nil {
		return model.Note{}, err
	}
	return n, nil
}

// List returns one user's notes newest first. The search text is passed as a query
// parameter, never joined into the SQL, so it cannot inject SQL; LIKE
// wildcards typed by the user are escaped so they match literally.
func (r *GormNoteRepository) List(ctx context.Context, userID uint, search string, sort service.NoteSort) ([]model.Note, error) {
	q := r.db.WithContext(ctx).Where("user_id = ?", userID).Order(orderBy(sort))
	if search != "" {
		q = q.Where("title ILIKE ?", "%"+escapeLike(search)+"%")
	}
	notes := []model.Note{}
	if err := q.Find(&notes).Error; err != nil {
		return nil, err
	}
	return notes, nil
}

func (r *GormNoteRepository) Get(ctx context.Context, id uint) (model.Note, error) {
	var n model.Note
	err := r.db.WithContext(ctx).First(&n, id).Error
	return n, mapError(err)
}

func (r *GormNoteRepository) Update(ctx context.Context, id uint, in model.Note) (model.Note, error) {
	var n model.Note
	if err := r.db.WithContext(ctx).First(&n, id).Error; err != nil {
		return model.Note{}, mapError(err)
	}
	n.Title, n.Body, n.Pinned = in.Title, in.Body, in.Pinned
	if in.Priority != "" { // an update that omits priority keeps the current one
		n.Priority = in.Priority
	}
	if err := r.db.WithContext(ctx).Save(&n).Error; err != nil {
		return model.Note{}, err
	}
	return n, nil
}

func (r *GormNoteRepository) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.Note{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return service.ErrNotFound
	}
	return nil
}

// orderBy maps an allow-listed sort to a fixed ORDER BY clause. Anything else
// falls back to newest first, so nothing the client sent is ever put into SQL.
func orderBy(sort service.NoteSort) string {
	switch sort {
	case service.SortOldest:
		return "created_at ASC, id ASC"
	case service.SortTitleAsc:
		return "title ASC, id ASC"
	case service.SortTitleDesc:
		return "title DESC, id DESC"
	case service.SortUpdated:
		return "updated_at DESC, id DESC"
	case service.SortStalest:
		return "updated_at ASC, id ASC"
	default:
		return "created_at DESC, id DESC"
	}
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// mapError translates gorm's not-found error into the service's sentinel error.
func mapError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return service.ErrNotFound
	}
	return err
}
