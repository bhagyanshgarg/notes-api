package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/bhagyanshgarg/notes-api/internal/config"
	"github.com/bhagyanshgarg/notes-api/internal/database"
	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/repository"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

// newRouter wires the layers like cmd/api/main.go and starts from an empty
// table. These tests need PostgreSQL: set TEST_DATABASE_URL, or they are skipped.
func newRouter(t *testing.T) *gin.Engine {
	t.Helper()
	dsn := config.TestDatabaseURL()
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := database.Connect(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("TRUNCATE notes, users RESTART IDENTITY").Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	return NewRouter(
		NewNoteHandler(service.NewNoteService(repository.NewGormNoteRepository(db))),
		NewAuthHandler(service.NewAuthService(repository.NewGormUserRepository(db), "0123456789abcdef0123456789abcdef")))
}

func serve(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func titles(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var notes []model.Note
	if err := json.Unmarshal(rec.Body.Bytes(), &notes); err != nil {
		t.Fatalf("bad list body %q: %v", rec.Body.String(), err)
	}
	out := []string{}
	for _, n := range notes {
		out = append(out, n.Title)
	}
	return out
}

func TestStatusCodes(t *testing.T) {
	r := newRouter(t)
	steps := []struct {
		method, path, body string
		code               int
	}{
		{"POST", "/api/v1/notes", `{"title":"Go project","body":"Finish"}`, 201},
		{"POST", "/api/v1/notes", `{"title":"x"}`, 400},
		{"POST", "/api/v1/notes", `{"title":"   "}`, 400},
		{"POST", "/api/v1/notes", `{"body":"no title"}`, 400},
		{"POST", "/api/v1/notes", `oops`, 400},
		{"GET", "/api/v1/notes", "", 200},
		{"GET", "/api/v1/notes/1", "", 200},
		{"GET", "/api/v1/notes/99", "", 404},
		{"GET", "/api/v1/notes/abc", "", 400},
		{"PUT", "/api/v1/notes/1", `{"title":"Go project","body":"Done!","pinned":true}`, 200},
		{"PUT", "/api/v1/notes/1", `{"title":""}`, 400},
		{"PUT", "/api/v1/notes/99", `{"title":"Go project"}`, 404},
		{"DELETE", "/api/v1/notes/1", "", 204},
		{"DELETE", "/api/v1/notes/1", "", 404},
	}
	for _, s := range steps {
		if rec := serve(r, s.method, s.path, s.body); rec.Code != s.code {
			t.Errorf("%s %s = %d, want %d (%s)", s.method, s.path, rec.Code, s.code, rec.Body.String())
		}
	}
}

func TestDeleteHasNoBody(t *testing.T) {
	r := newRouter(t)
	serve(r, "POST", "/api/v1/notes", `{"title":"temp"}`)
	if rec := serve(r, "DELETE", "/api/v1/notes/1", ""); rec.Code != 204 || rec.Body.Len() != 0 {
		t.Errorf("got %d with body %q", rec.Code, rec.Body.String())
	}
}

func TestUpdateChangesFields(t *testing.T) {
	r := newRouter(t)
	serve(r, "POST", "/api/v1/notes", `{"title":"Go project","body":"Finish"}`)
	var n model.Note
	rec := serve(r, "PUT", "/api/v1/notes/1", `{"title":"Go project","body":"Done!","pinned":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil || n.Body != "Done!" || !n.Pinned {
		t.Errorf("note = %+v, err = %v", n, err)
	}
}

func TestListNewestFirstAndSearch(t *testing.T) {
	r := newRouter(t)
	for _, title := range []string{"Go project", "Shopping list", "Learn GO"} {
		serve(r, "POST", "/api/v1/notes", `{"title":"`+title+`"}`)
	}
	if got := titles(t, serve(r, "GET", "/api/v1/notes", "")); strings.Join(got, ",") != "Learn GO,Shopping list,Go project" {
		t.Errorf("order = %v", got)
	}
	if got := titles(t, serve(r, "GET", "/api/v1/notes?search=go", "")); strings.Join(got, ",") != "Learn GO,Go project" {
		t.Errorf("search=go -> %v", got)
	}
}

func TestSearchIsSafe(t *testing.T) {
	r := newRouter(t)
	serve(r, "POST", "/api/v1/notes", `{"title":"Go project"}`)
	attacks := []string{
		"'; DROP TABLE notes;--", // sent URL-encoded
		"%",                      // a LIKE wildcard must match literally
		"_o project",             // so must this one
	}
	for _, a := range attacks {
		rec := serve(r, "GET", "/api/v1/notes?search="+url.QueryEscape(a), "")
		if rec.Code != 200 || len(titles(t, rec)) != 0 {
			t.Errorf("search %q = %d %s, want empty list", a, rec.Code, rec.Body.String())
		}
	}
	// Same attack with a raw, unencoded ";" as a hand-typed curl would send it.
	if rec := serve(r, "GET", "/api/v1/notes?search='%3B%20DROP%20TABLE%20notes;--", ""); len(titles(t, rec)) != 0 {
		t.Errorf("raw ; search returned %s", rec.Body.String())
	}
	if got := titles(t, serve(r, "GET", "/api/v1/notes", "")); len(got) != 1 {
		t.Errorf("table damaged: %v", got)
	}
}

func TestRegisterAndLoginOverHTTP(t *testing.T) {
	r := newRouter(t)
	steps := []struct {
		path, body string
		code       int
	}{
		{"/api/v1/auth/register", `{"email":"ana@example.com","password":"password1"}`, 201},
		{"/api/v1/auth/register", `{"email":"Ana@Example.com","password":"password1"}`, 409},
		{"/api/v1/auth/register", `{"email":"bad","password":"password1"}`, 400},
		{"/api/v1/auth/register", `{"email":"bob@example.com","password":"short"}`, 400},
		{"/api/v1/auth/login", `{"email":"ana@example.com","password":"password1"}`, 200},
		{"/api/v1/auth/login", `{"email":"ana@example.com","password":"wrong-password"}`, 401},
		{"/api/v1/auth/login", `{"email":"nobody@example.com","password":"password1"}`, 401},
	}
	for _, s := range steps {
		if rec := serve(r, "POST", s.path, s.body); rec.Code != s.code {
			t.Errorf("POST %s %s = %d, want %d (%s)", s.path, s.body, rec.Code, s.code, rec.Body.String())
		}
	}

	rec := serve(r, "POST", "/api/v1/auth/register", `{"email":"carl@example.com","password":"password1"}`)
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "$2a$") {
		t.Errorf("response leaks the password or hash: %s", rec.Body.String())
	}
	var er struct{ Code string }
	rec = serve(r, "POST", "/api/v1/auth/login", `{"email":"ana@example.com","password":"nope-nope"}`)
	if json.Unmarshal(rec.Body.Bytes(), &er); er.Code != "UNAUTHORIZED" {
		t.Errorf("login failure body = %s", rec.Body.String())
	}
}
