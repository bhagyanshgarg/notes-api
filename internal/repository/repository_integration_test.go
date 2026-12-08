package repository

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/bhagyanshgarg/notes-api/internal/config"
	"github.com/bhagyanshgarg/notes-api/internal/database"
	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

// testDB connects to the test PostgreSQL (TEST_DATABASE_URL, see .env.example),
// migrates, and empties the tables. Fakes cannot catch SQL or migration
// mistakes, so these tests use the real database; -short skips them.
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	dsn := config.TestDatabaseURL()
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	// go test runs packages in parallel and the handler tests also empty the
	// tables, so this package works in its own schema of the same database.
	admin, err := database.Connect(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Exec("CREATE SCHEMA IF NOT EXISTS repository_test").Error; err != nil {
		t.Fatal(err)
	}
	db, err := database.Connect(dsn + " search_path=repository_test")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("TRUNCATE notes, users, refresh_tokens RESTART IDENTITY").Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestNoteRepositoryAgainstPostgres(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewGormUserRepository(db)
	notes := NewGormNoteRepository(db)

	ana, err := users.Create(ctx, model.User{Email: "ana@example.com", PasswordHash: "h", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := users.Create(ctx, model.User{Email: "bob@example.com", PasswordHash: "h", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}

	mk := func(uid uint, title string) model.Note {
		n, err := notes.Create(ctx, model.Note{Title: title, Body: "b", UserID: uid})
		if err != nil {
			t.Fatalf("create %q: %v", title, err)
		}
		return n
	}
	first := mk(ana.ID, "Go project")
	mk(ana.ID, "Shopping 100%")
	mk(ana.ID, "go_lang tips")
	mk(bob.ID, "Go project")

	if first.ID == 0 || first.CreatedAt.IsZero() {
		t.Fatalf("create did not fill id/created_at: %+v", first)
	}

	titles := func(sort service.NoteSort, search string, uid uint) []string {
		got, err := notes.List(ctx, uid, search, sort)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, n := range got {
			out = append(out, n.Title)
		}
		return out
	}
	eq := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %q, want %q", name, got, want)
			}
		}
	}

	eq("newest first", titles("", "", ana.ID), []string{"go_lang tips", "Shopping 100%", "Go project"})
	eq("oldest first", titles(service.SortOldest, "", ana.ID), []string{"Go project", "Shopping 100%", "go_lang tips"})
	// Plain same-case titles, so the result does not depend on the database collation.
	cy, err := users.Create(ctx, model.User{Email: "cy@example.com", PasswordHash: "h", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	mk(cy.ID, "Banana")
	mk(cy.ID, "Apple")
	mk(cy.ID, "Cherry")
	eq("title asc", titles(service.SortTitleAsc, "", cy.ID), []string{"Apple", "Banana", "Cherry"})
	eq("title desc", titles(service.SortTitleDesc, "", cy.ID), []string{"Cherry", "Banana", "Apple"})
	eq("only own notes", titles("", "", bob.ID), []string{"Go project"})
	eq("search is case-insensitive", titles("", "GO P", ana.ID), []string{"Go project"})
	eq("percent is literal", titles("", "%", ana.ID), []string{"Shopping 100%"})
	eq("underscore is literal", titles("", "_", ana.ID), []string{"go_lang tips"})
	eq("injection string matches nothing", titles("", "' OR '1'='1", ana.ID), []string{})
	eq("drop table text matches nothing", titles("", "'; DROP TABLE notes;--", ana.ID), []string{})
	if got := titles("", "", ana.ID); len(got) != 3 { // table still there, rows intact
		t.Fatalf("notes changed after injection attempts: %q", got)
	}

	// Get / Update / Delete
	got, err := notes.Get(ctx, first.ID)
	if err != nil || got.Title != "Go project" || got.UserID != ana.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := notes.Get(ctx, 9999); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("Get unknown: err = %v, want ErrNotFound", err)
	}
	up, err := notes.Update(ctx, first.ID, model.Note{Title: "Renamed", Body: "new", Pinned: true})
	if err != nil || up.Title != "Renamed" || !up.Pinned || up.UserID != ana.ID {
		t.Fatalf("Update = %+v, %v", up, err)
	}
	if _, err := notes.Update(ctx, 9999, model.Note{Title: "x"}); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("Update unknown: err = %v, want ErrNotFound", err)
	}
	if err := notes.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := notes.Delete(ctx, first.ID); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("second Delete: err = %v, want ErrNotFound", err)
	}
}

func TestUserRepositoryAgainstPostgres(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewGormUserRepository(db)

	u, err := users.Create(ctx, model.User{Email: "ana@example.com", PasswordHash: "h", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	// The unique index, not a check-then-insert, rejects the duplicate.
	if _, err := users.Create(ctx, model.User{Email: "ana@example.com", PasswordHash: "h", Role: "user"}); !errors.Is(err, service.ErrEmailTaken) {
		t.Fatalf("duplicate email: err = %v, want ErrEmailTaken", err)
	}
	byEmail, err := users.FindByEmail(ctx, "ana@example.com")
	if err != nil || byEmail.ID != u.ID {
		t.Fatalf("FindByEmail = %+v, %v", byEmail, err)
	}
	byID, err := users.FindByID(ctx, u.ID)
	if err != nil || byID.Email != "ana@example.com" {
		t.Fatalf("FindByID = %+v, %v", byID, err)
	}
	if _, err := users.FindByEmail(ctx, "nobody@example.com"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("FindByEmail unknown: err = %v", err)
	}
	if _, err := users.FindByID(ctx, 9999); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("FindByID unknown: err = %v", err)
	}
	if _, err := users.Create(ctx, model.User{Email: "bob@example.com", PasswordHash: "h", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	all, err := users.List(ctx)
	if err != nil || len(all) != 2 || all[0].Email != "ana@example.com" {
		t.Fatalf("List = %+v, %v", all, err)
	}
}

func TestRefreshTokenRepositoryAgainstPostgres(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewGormUserRepository(db)
	tokens := NewGormRefreshTokenRepository(db)

	u, err := users.Create(ctx, model.User{Email: "ana@example.com", PasswordHash: "h", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(ctx, model.RefreshToken{UserID: u.ID, TokenHash: "hash-1"}); err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(ctx, model.RefreshToken{UserID: u.ID, TokenHash: "hash-2"}); err != nil {
		t.Fatal(err)
	}

	got, err := tokens.Consume(ctx, "hash-1")
	if err != nil || got.UserID != u.ID || got.TokenHash != "hash-1" {
		t.Fatalf("Consume = %+v, %v", got, err)
	}
	// Single use: the second consume must fail.
	if _, err := tokens.Consume(ctx, "hash-1"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("second Consume: err = %v, want ErrNotFound", err)
	}
	if err := tokens.Delete(ctx, "hash-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Consume(ctx, "hash-2"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("Consume after Delete: err = %v, want ErrNotFound", err)
	}
	if err := tokens.Delete(ctx, "never-existed"); err != nil {
		t.Fatalf("Delete of unknown token should be a no-op, got %v", err)
	}
}
