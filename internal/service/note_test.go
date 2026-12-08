package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

// memNotes is an in-memory NoteRepository.
type memNotes struct {
	mu    sync.Mutex
	notes map[uint]model.Note
	next  uint
}

func newMemNotes() *memNotes { return &memNotes{notes: map[uint]model.Note{}, next: 1} }

func (m *memNotes) Create(_ context.Context, n model.Note) (model.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n.ID = m.next
	m.next++
	m.notes[n.ID] = n
	return n, nil
}

func (m *memNotes) List(_ context.Context, userID uint, _ string, _ NoteSort) ([]model.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []model.Note{}
	for _, n := range m.notes {
		if n.UserID == userID {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (m *memNotes) Get(_ context.Context, id uint) (model.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n, ok := m.notes[id]; ok {
		return n, nil
	}
	return model.Note{}, ErrNotFound
}

func (m *memNotes) Update(_ context.Context, id uint, in model.Note) (model.Note, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notes[id]
	if !ok {
		return model.Note{}, ErrNotFound
	}
	n.Title, n.Body, n.Pinned = in.Title, in.Body, in.Pinned // the owner never changes
	m.notes[id] = n
	return n, nil
}

func (m *memNotes) Delete(_ context.Context, id uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.notes[id]; !ok {
		return ErrNotFound
	}
	delete(m.notes, id)
	return nil
}

var (
	alice = Actor{UserID: 1, Role: "user"}
	bob   = Actor{UserID: 2, Role: "user"}
	admin = Actor{UserID: 3, Role: RoleAdmin}
)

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
			repo := newMemNotes()
			_, err := NewNoteService(repo).Create(context.Background(), alice, tc.title, "", "", false)
			if tc.wantErr != errors.Is(err, ErrInvalidInput) {
				t.Errorf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr && len(repo.notes) != 0 {
				t.Error("invalid note reached the repository")
			}
		})
	}
}

func TestCreateSetsOwnerAndDefaultPriority(t *testing.T) {
	n, err := NewNoteService(newMemNotes()).Create(context.Background(), bob, "Go", "", "", false)
	if err != nil || n.UserID != bob.UserID || n.Priority != "medium" {
		t.Errorf("note = %+v, err = %v", n, err)
	}
}

func TestOwnership(t *testing.T) {
	tests := []struct {
		name    string
		actor   Actor
		op      string
		wantErr error
	}{
		{"owner reads", alice, "get", nil},
		{"owner updates", alice, "update", nil},
		{"owner deletes", alice, "delete", nil},
		{"other user reads", bob, "get", ErrForbidden},
		{"other user updates", bob, "update", ErrForbidden},
		{"other user deletes", bob, "delete", ErrForbidden},
		{"admin deletes anyone's note", admin, "delete", nil},
		{"admin cannot read another user's note", admin, "get", ErrForbidden},
		{"admin cannot edit another user's note", admin, "update", ErrForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewNoteService(newMemNotes())
			ctx := context.Background()
			note, _ := svc.Create(ctx, alice, "Alice's note", "", "", false)

			var err error
			switch tc.op {
			case "get":
				_, err = svc.Get(ctx, tc.actor, note.ID)
			case "update":
				_, err = svc.Update(ctx, tc.actor, note.ID, "Changed", "", "", false)
			case "delete":
				err = svc.Delete(ctx, tc.actor, note.ID)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil { // the note must be untouched
				if got, _ := svc.Get(ctx, alice, note.ID); got.Title != "Alice's note" {
					t.Errorf("note was changed: %+v", got)
				}
			}
		})
	}
}

func TestListShowsOnlyOwnNotes(t *testing.T) {
	svc := NewNoteService(newMemNotes())
	ctx := context.Background()
	svc.Create(ctx, alice, "Alice one", "", "", false)
	svc.Create(ctx, alice, "Alice two", "", "", false)
	svc.Create(ctx, bob, "Bob one", "", "", false)

	for actor, want := range map[Actor]int{alice: 2, bob: 1, admin: 0} {
		if got, _ := svc.List(ctx, actor, "", ""); len(got) != want {
			t.Errorf("actor %+v sees %d notes, want %d", actor, len(got), want)
		}
	}
}

func TestMissingNote(t *testing.T) {
	svc := NewNoteService(newMemNotes())
	ctx := context.Background()
	if _, err := svc.Get(ctx, alice, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := svc.Update(ctx, alice, 9, "Title", "", "", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := svc.Delete(ctx, admin, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
}

func TestUpdateValidatesBeforeTouchingStorage(t *testing.T) {
	svc := NewNoteService(newMemNotes())
	if _, err := svc.Update(context.Background(), alice, 1, "x", "", "", false); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("err = %v", err)
	}
}
