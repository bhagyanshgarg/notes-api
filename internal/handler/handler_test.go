package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/bhagyanshgarg/notes-api/internal/config"
	"github.com/bhagyanshgarg/notes-api/internal/database"
	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/repository"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

// newRouter wires the layers like cmd/api/main.go and starts from an empty
// table. These tests need PostgreSQL: set TEST_DATABASE_URL, or they are skipped.
func newTestRouter(t *testing.T) *gin.Engine { return newEnv(t).r }

type testEnv struct {
	r  *gin.Engine
	db *gorm.DB
}

func newEnv(t *testing.T) testEnv {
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
	if err := db.Exec("TRUNCATE notes, users, refresh_tokens RESTART IDENTITY").Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	users := repository.NewGormUserRepository(db)
	return testEnv{db: db, r: NewRouter(
		NewNoteHandler(service.NewNoteService(repository.NewGormNoteRepository(db))),
		NewAuthHandler(service.NewAuthService(users, repository.NewGormRefreshTokenRepository(db), testSecret)),
		NewAdminHandler(service.NewUserService(users)), Options{})}
}

const testSecret = "0123456789abcdef0123456789abcdef"

func serve(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	return serveAs(r, "", method, path, body)
}

// serveAs sends the request with "Authorization: Bearer <token>" (none if token is empty).
func serveAs(r http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// signup registers the user and returns an access token.
func signup(t *testing.T, r http.Handler, email string) string {
	t.Helper()
	if rec := serve(r, "POST", "/api/v1/auth/register", `{"email":"`+email+`","password":"password1"}`); rec.Code != 201 {
		t.Fatalf("register %s: %d %s", email, rec.Code, rec.Body.String())
	}
	return loginPair(t, r, email).Token
}

type tokenPair struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
}

func loginPair(t *testing.T, r http.Handler, email string) tokenPair {
	t.Helper()
	rec := serve(r, "POST", "/api/v1/auth/login", `{"email":"`+email+`","password":"password1"}`)
	var p tokenPair
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Token == "" || p.RefreshToken == "" {
		t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body.String())
	}
	return p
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
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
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
		if rec := serveAs(r, tok, s.method, s.path, s.body); rec.Code != s.code {
			t.Errorf("%s %s = %d, want %d (%s)", s.method, s.path, rec.Code, s.code, rec.Body.String())
		}
	}
}

func TestDeleteHasNoBody(t *testing.T) {
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
	serveAs(r, tok, "POST", "/api/v1/notes", `{"title":"temp"}`)
	if rec := serveAs(r, tok, "DELETE", "/api/v1/notes/1", ""); rec.Code != 204 || rec.Body.Len() != 0 {
		t.Errorf("got %d with body %q", rec.Code, rec.Body.String())
	}
}

func TestUpdateChangesFields(t *testing.T) {
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
	serveAs(r, tok, "POST", "/api/v1/notes", `{"title":"Go project","body":"Finish"}`)
	var n model.Note
	rec := serveAs(r, tok, "PUT", "/api/v1/notes/1", `{"title":"Go project","body":"Done!","pinned":true}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &n); err != nil || n.Body != "Done!" || !n.Pinned {
		t.Errorf("note = %+v, err = %v", n, err)
	}
}

func TestListNewestFirstAndSearch(t *testing.T) {
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
	for _, title := range []string{"Go project", "Shopping list", "Learn GO"} {
		serveAs(r, tok, "POST", "/api/v1/notes", `{"title":"`+title+`"}`)
	}
	if got := titles(t, serveAs(r, tok, "GET", "/api/v1/notes", "")); strings.Join(got, ",") != "Learn GO,Shopping list,Go project" {
		t.Errorf("order = %v", got)
	}
	if got := titles(t, serveAs(r, tok, "GET", "/api/v1/notes?search=go", "")); strings.Join(got, ",") != "Learn GO,Go project" {
		t.Errorf("search=go -> %v", got)
	}
}

func TestSearchIsSafe(t *testing.T) {
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
	serveAs(r, tok, "POST", "/api/v1/notes", `{"title":"Go project"}`)
	attacks := []string{
		"'; DROP TABLE notes;--", // sent URL-encoded
		"%",                      // a LIKE wildcard must match literally
		"_o project",             // so must this one
	}
	for _, a := range attacks {
		rec := serveAs(r, tok, "GET", "/api/v1/notes?search="+url.QueryEscape(a), "")
		if rec.Code != 200 || len(titles(t, rec)) != 0 {
			t.Errorf("search %q = %d %s, want empty list", a, rec.Code, rec.Body.String())
		}
	}
	// Same attack with a raw, unencoded ";" as a hand-typed curl would send it.
	if rec := serveAs(r, tok, "GET", "/api/v1/notes?search='%3B%20DROP%20TABLE%20notes;--", ""); len(titles(t, rec)) != 0 {
		t.Errorf("raw ; search returned %s", rec.Body.String())
	}
	if got := titles(t, serveAs(r, tok, "GET", "/api/v1/notes", "")); len(got) != 1 {
		t.Errorf("table damaged: %v", got)
	}
}

func TestRegisterAndLoginOverHTTP(t *testing.T) {
	r := newTestRouter(t)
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

func TestOwnershipOverHTTP(t *testing.T) {
	r := newTestRouter(t)
	a := signup(t, r, "ana@example.com")
	b := signup(t, r, "bob@example.com")

	rec := serveAs(r, a, "POST", "/api/v1/notes", `{"title":"Ana's secret"}`)
	var note model.Note
	json.Unmarshal(rec.Body.Bytes(), &note)
	path := "/api/v1/notes/" + strconv.Itoa(int(note.ID))
	if rec.Code != 201 || note.UserID != 1 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	if got := titles(t, serveAs(r, b, "GET", "/api/v1/notes", "")); len(got) != 0 {
		t.Errorf("bob sees %v", got)
	}
	if got := titles(t, serveAs(r, a, "GET", "/api/v1/notes", "")); len(got) != 1 {
		t.Errorf("ana sees %v", got)
	}
	if got := titles(t, serveAs(r, b, "GET", "/api/v1/notes?search=secret", "")); len(got) != 0 {
		t.Errorf("bob's search sees %v", got)
	}
	for _, tc := range []struct{ method, body string }{{"GET", ""}, {"PUT", `{"title":"Hacked"}`}, {"DELETE", ""}} {
		rec := serveAs(r, b, tc.method, path, tc.body)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"FORBIDDEN"`) {
			t.Errorf("bob %s = %d %s, want 403 FORBIDDEN", tc.method, rec.Code, rec.Body.String())
		}
	}
	if rec := serveAs(r, a, "GET", path, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Ana's secret") {
		t.Errorf("ana's note was damaged: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminRole(t *testing.T) {
	env := newEnv(t)
	r := env.r
	user := signup(t, r, "ana@example.com")
	signup(t, r, "root@example.com")
	if err := env.db.Exec("UPDATE users SET role = 'admin' WHERE email = 'root@example.com'").Error; err != nil {
		t.Fatal(err)
	}
	adminTok := loginPair(t, r, "root@example.com").Token // log in again so the token carries the role

	rec := serveAs(r, user, "POST", "/api/v1/notes", `{"title":"Ana's note"}`)
	var note model.Note
	json.Unmarshal(rec.Body.Bytes(), &note)
	path := "/api/v1/notes/" + strconv.Itoa(int(note.ID))

	if rec := serveAs(r, user, "GET", "/api/v1/admin/users", ""); rec.Code != 403 {
		t.Errorf("normal user on /admin/users = %d", rec.Code)
	}
	rec = serveAs(r, adminTok, "GET", "/api/v1/admin/users", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "root@example.com") || strings.Contains(rec.Body.String(), "$2a$") {
		t.Errorf("admin on /admin/users = %d %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(r, adminTok, "PUT", path, `{"title":"Edited by admin"}`); rec.Code != 403 {
		t.Errorf("admin edit = %d, admins may only delete", rec.Code)
	}
	if rec := serveAs(r, adminTok, "DELETE", path, ""); rec.Code != 204 {
		t.Errorf("admin delete = %d", rec.Code)
	}
	if rec := serveAs(r, user, "GET", path, ""); rec.Code != 404 {
		t.Errorf("note still exists: %d", rec.Code)
	}
}

func TestRefreshAndLogoutOverHTTP(t *testing.T) {
	env := newEnv(t)
	r := env.r
	signup(t, r, "ana@example.com")
	first := loginPair(t, r, "ana@example.com")

	// stored hashed, not raw
	var n int64
	env.db.Raw("SELECT count(*) FROM refresh_tokens WHERE token_hash = ?", first.RefreshToken).Scan(&n)
	if n != 0 {
		t.Error("raw refresh token found in the database")
	}

	rec := serve(r, "POST", "/api/v1/auth/refresh", `{"refresh_token":"`+first.RefreshToken+`"}`)
	var second tokenPair
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &second) != nil || second.RefreshToken == first.RefreshToken {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(r, second.Token, "GET", "/api/v1/auth/me", ""); rec.Code != 200 {
		t.Errorf("new access token rejected: %d", rec.Code)
	}
	if rec := serve(r, "POST", "/api/v1/auth/refresh", `{"refresh_token":"`+first.RefreshToken+`"}`); rec.Code != 401 {
		t.Errorf("old refresh token after rotation = %d, want 401", rec.Code)
	}

	if rec := serve(r, "POST", "/api/v1/auth/logout", `{"refresh_token":"`+second.RefreshToken+`"}`); rec.Code != 204 {
		t.Errorf("logout = %d", rec.Code)
	}
	if rec := serve(r, "POST", "/api/v1/auth/refresh", `{"refresh_token":"`+second.RefreshToken+`"}`); rec.Code != 401 {
		t.Errorf("refresh after logout = %d, want 401", rec.Code)
	}
	if rec := serve(r, "POST", "/api/v1/auth/refresh", `{}`); rec.Code != 400 {
		t.Errorf("refresh without a token = %d, want 400", rec.Code)
	}
}

func TestInjectionSearchOnlyReturnsOwnMatchingNotes(t *testing.T) {
	r := newTestRouter(t)
	a := signup(t, r, "ana@example.com")
	b := signup(t, r, "bob@example.com")
	serveAs(r, a, "POST", "/api/v1/notes", `{"title":"Ana ' OR '1'='1 note"}`)
	serveAs(r, a, "POST", "/api/v1/notes", `{"title":"Ana private"}`)
	serveAs(r, b, "POST", "/api/v1/notes", `{"title":"Bob ' OR '1'='1 note"}`)
	serveAs(r, b, "POST", "/api/v1/notes", `{"title":"Bob private"}`)

	attacks := map[string][]string{
		"' OR '1'='1":                    {"Ana ' OR '1'='1 note"}, // matches the title text literally, only in Ana's notes
		"x' OR '1'='1":                   {},                       // injection: matches nothing, must not widen the query
		"') OR 1=1 --":                   {},
		"'; DROP TABLE notes; --":        {},
		"' UNION SELECT * FROM users --": {},
	}
	for q, want := range attacks {
		rec := serveAs(r, a, "GET", "/api/v1/notes?search="+url.QueryEscape(q), "")
		if rec.Code != 200 {
			t.Errorf("search %q = %d %s", q, rec.Code, rec.Body.String())
			continue
		}
		if got := titles(t, rec); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("search %q returned %v, want %v", q, got, want)
		}
	}
	if got := titles(t, serveAs(r, b, "GET", "/api/v1/notes", "")); len(got) != 2 {
		t.Errorf("table damaged for bob: %v", got)
	}
}

func TestSortAllowList(t *testing.T) {
	r := newTestRouter(t)
	tok := signup(t, r, "ana@example.com")
	for _, title := range []string{"Banana", "Apple", "Cherry"} {
		serveAs(r, tok, "POST", "/api/v1/notes", `{"title":"`+title+`"}`)
	}
	order := map[string]string{
		"":            "Cherry,Apple,Banana", // default: newest first
		"-created_at": "Cherry,Apple,Banana",
		"created_at":  "Banana,Apple,Cherry",
		"title":       "Apple,Banana,Cherry",
		"-title":      "Cherry,Banana,Apple",
	}
	for sort, want := range order {
		rec := serveAs(r, tok, "GET", "/api/v1/notes?sort="+url.QueryEscape(sort), "")
		if got := strings.Join(titles(t, rec), ","); rec.Code != 200 || got != want {
			t.Errorf("sort=%q -> %d %s, want %s", sort, rec.Code, got, want)
		}
	}

	for _, bad := range []string{"password", "title; DROP TABLE notes", "title DESC", "id", "(select 1)", "TITLE", "user_id", "title,id"} {
		rec := serveAs(r, tok, "GET", "/api/v1/notes?sort="+url.QueryEscape(bad), "")
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"sort"`) {
			t.Errorf("sort=%q -> %d %s, want 400 naming the sort field", bad, rec.Code, rec.Body.String())
		}
	}
	if got := titles(t, serveAs(r, tok, "GET", "/api/v1/notes", "")); len(got) != 3 {
		t.Errorf("table damaged: %v", got)
	}
}
