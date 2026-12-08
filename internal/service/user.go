package service

import (
	"context"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

// UserService holds the admin-only user operations.
type UserService struct {
	repo UserRepository
}

func NewUserService(repo UserRepository) *UserService {
	return &UserService{repo: repo}
}

func (s *UserService) List(ctx context.Context) ([]model.User, error) {
	return s.repo.List(ctx)
}
