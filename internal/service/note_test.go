package service

import (
	"context"
	"errors"
	"testing"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

type fakeRepo struct{ created int }

func (f *fakeRepo) Create(_ context.Context, n model.Note) (model.Note, error) {
	f.created++
	return n, nil
}
func (f *fakeRepo) List(context.Context, string) ([]model.Note, error) { return nil, nil }
func (f *fakeRepo) Get(context.Context, uint) (model.Note, error)      { return model.Note{}, ErrNotFound }
func (f *fakeRepo) Update(_ context.Context, _ uint, n model.Note) (model.Note, error) {
	return n, nil
}
func (f *fakeRepo) Delete(context.Context, uint) error { return ErrNotFound }

func TestCreateRules(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		wantErr bool
	}{
		{"valid", "Go project", false},
		{"two characters", "Go", false},
		{"one character", "x", true},
		{"only spaces", "    ", true},
		{"empty", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, err := NewNoteService(repo).Create(context.Background(), tc.title, "", "", false)
			if tc.wantErr != errors.Is(err, ErrInvalidInput) {
				t.Errorf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr && repo.created != 0 {
				t.Error("invalid note reached the repository")
			}
		})
	}
}

func TestUpdateValidates(t *testing.T) {
	if _, err := NewNoteService(&fakeRepo{}).Update(context.Background(), 1, "x", "", "", false); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("err = %v", err)
	}
}

func TestNotFoundPassesThrough(t *testing.T) {
	if _, err := NewNoteService(&fakeRepo{}).Get(context.Background(), 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}
