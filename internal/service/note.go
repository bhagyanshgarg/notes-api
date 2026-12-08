// Package service holds the business rules for notes.
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

const DefaultPriority = "medium"

var (
	ErrNotFound     = errors.New("note not found")
	ErrInvalidInput = errors.New("invalid input")
)

const RoleAdmin = "admin"

// ErrForbidden means the note exists but belongs to someone else.
var ErrForbidden = errors.New("forbidden")

// Actor is the caller, taken from the verified access token.
type Actor struct {
	UserID uint
	Role   string
}

func (a Actor) IsAdmin() bool { return a.Role == RoleAdmin }

// NoteRepository is what the service needs from storage.
type NoteRepository interface {
	Create(ctx context.Context, n model.Note) (model.Note, error)
	List(ctx context.Context, userID uint, search string) ([]model.Note, error) // that user's notes, newest first
	Get(ctx context.Context, id uint) (model.Note, error)
	Update(ctx context.Context, id uint, n model.Note) (model.Note, error)
	Delete(ctx context.Context, id uint) error
}

type NoteService struct {
	repo NoteRepository
}

func NewNoteService(repo NoteRepository) *NoteService {
	return &NoteService{repo: repo}
}

// Create stores a note owned by the actor; a missing priority defaults to "medium".
func (s *NoteService) Create(ctx context.Context, actor Actor, title, body, priority string, pinned bool) (model.Note, error) {
	n, err := build(title, body, priority, pinned)
	if err != nil {
		return model.Note{}, err
	}
	if n.Priority == "" {
		n.Priority = DefaultPriority
	}
	n.UserID = actor.UserID
	return s.repo.Create(ctx, n)
}

// List returns only the actor's own notes.
func (s *NoteService) List(ctx context.Context, actor Actor, search string) ([]model.Note, error) {
	return s.repo.List(ctx, actor.UserID, strings.TrimSpace(search))
}

func (s *NoteService) Get(ctx context.Context, actor Actor, id uint) (model.Note, error) {
	n, err := s.repo.Get(ctx, id)
	if err != nil {
		return model.Note{}, err
	}
	if n.UserID != actor.UserID {
		return model.Note{}, ErrForbidden
	}
	return n, nil
}

func (s *NoteService) Update(ctx context.Context, actor Actor, id uint, title, body, priority string, pinned bool) (model.Note, error) {
	in, err := build(title, body, priority, pinned)
	if err != nil {
		return model.Note{}, err
	}
	if _, err := s.Get(ctx, actor, id); err != nil { // existence and ownership
		return model.Note{}, err
	}
	return s.repo.Update(ctx, id, in)
}

// Delete removes the note if the actor owns it; admins may delete any note.
func (s *NoteService) Delete(ctx context.Context, actor Actor, id uint) error {
	n, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if n.UserID != actor.UserID && !actor.IsAdmin() {
		return ErrForbidden
	}
	return s.repo.Delete(ctx, id)
}

// InvalidError says which field broke a rule. It matches ErrInvalidInput with errors.Is.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return fmt.Sprintf("%s %s", e.Field, e.Message) }
func (e *InvalidError) Unwrap() error { return ErrInvalidInput }

// build applies the note rules: the title is trimmed and must have at least 2 characters.
func build(title, body, priority string, pinned bool) (model.Note, error) {
	title = strings.TrimSpace(title)
	if len([]rune(title)) < 2 {
		return model.Note{}, &InvalidError{Field: "title", Message: "must have at least 2 characters"}
	}
	return model.Note{Title: title, Body: body, Pinned: pinned, Priority: priority}, nil
}
