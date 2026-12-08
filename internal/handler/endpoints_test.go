package handler

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

// TestEveryEndpointSuccessAndFailure is the HTTP contract in one table: every
// notes, auth and admin endpoint has at least one success and one failure case,
// through the real router and middleware.
func TestEveryEndpointSuccessAndFailure(t *testing.T) {
	env := newEnv(t)
	r := env.r
	ana := signup(t, r, "ana@example.com")
	bob := signup(t, r, "bob@example.com")
	signup(t, r, "root@example.com")
	if err := env.db.Model(&model.User{}).Where("email = ?", "root@example.com").Update("role", "admin").Error; err != nil {
		t.Fatal(err)
	}
	admin := loginPair(t, r, "root@example.com") // log in again so the token carries the admin role

	rec := serveAs(r, ana, "POST", "/api/v1/notes", `{"title":"Ana note","body":"x"}`)
	var note model.Note
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &note) != nil || note.ID == 0 {
		t.Fatalf("setup create: %d %s", rec.Code, rec.Body.String())
	}
	one := fmt.Sprintf("/api/v1/notes/%d", note.ID)
	good := `{"title":"Ana note","body":"y"}`

	tests := []struct {
		name         string
		token        string
		method, path string
		body         string
		want         int
		code         string // expected error code in the body, if any
	}{
		// POST /notes
		{"create ok", ana, "POST", "/api/v1/notes", good, 201, ""},
		{"create invalid body", ana, "POST", "/api/v1/notes", `{"title":""}`, 400, "VALIDATION_FAILED"},
		{"create malformed json", ana, "POST", "/api/v1/notes", `{`, 400, ""},
		{"create no token", "", "POST", "/api/v1/notes", good, 401, "UNAUTHORIZED"},
		// GET /notes
		{"list ok", ana, "GET", "/api/v1/notes", "", 200, ""},
		{"list search ok", ana, "GET", "/api/v1/notes?search=ana", "", 200, ""},
		{"list bad sort", ana, "GET", "/api/v1/notes?sort=password", "", 400, "VALIDATION_FAILED"},
		{"list no token", "", "GET", "/api/v1/notes", "", 401, "UNAUTHORIZED"},
		{"list garbage token", "not.a.jwt", "GET", "/api/v1/notes", "", 401, "UNAUTHORIZED"},
		// GET /notes/:id
		{"get ok", ana, "GET", one, "", 200, ""},
		{"get unknown", ana, "GET", "/api/v1/notes/9999", "", 404, "NOT_FOUND"},
		{"get bad id", ana, "GET", "/api/v1/notes/abc", "", 400, ""},
		{"get someone else's", bob, "GET", one, "", 403, "FORBIDDEN"},
		{"get no token", "", "GET", one, "", 401, "UNAUTHORIZED"},
		// PUT /notes/:id
		{"update ok", ana, "PUT", one, `{"title":"Renamed","body":"z","pinned":true}`, 200, ""},
		{"update invalid", ana, "PUT", one, `{"title":"x"}`, 400, "VALIDATION_FAILED"},
		{"update unknown", ana, "PUT", "/api/v1/notes/9999", good, 404, "NOT_FOUND"},
		{"update someone else's", bob, "PUT", one, good, 403, "FORBIDDEN"},
		{"update no token", "", "PUT", one, good, 401, "UNAUTHORIZED"},
		// auth
		{"register ok", "", "POST", "/api/v1/auth/register", `{"email":"new@example.com","password":"password1"}`, 201, ""},
		{"register duplicate", "", "POST", "/api/v1/auth/register", `{"email":"new@example.com","password":"password1"}`, 409, "CONFLICT"},
		{"register invalid", "", "POST", "/api/v1/auth/register", `{"email":"nope","password":"1"}`, 400, "VALIDATION_FAILED"},
		{"login ok", "", "POST", "/api/v1/auth/login", `{"email":"ana@example.com","password":"password1"}`, 200, ""},
		{"login wrong password", "", "POST", "/api/v1/auth/login", `{"email":"ana@example.com","password":"nope-nope"}`, 401, "UNAUTHORIZED"},
		{"login invalid body", "", "POST", "/api/v1/auth/login", `{}`, 400, "VALIDATION_FAILED"},
		{"me ok", ana, "GET", "/api/v1/auth/me", "", 200, ""},
		{"me no token", "", "GET", "/api/v1/auth/me", "", 401, "UNAUTHORIZED"},
		{"refresh unknown token", "", "POST", "/api/v1/auth/refresh", `{"refresh_token":"nope"}`, 401, ""},
		{"refresh invalid body", "", "POST", "/api/v1/auth/refresh", `{}`, 400, "VALIDATION_FAILED"},
		{"logout invalid body", "", "POST", "/api/v1/auth/logout", `{}`, 400, "VALIDATION_FAILED"},
		// admin
		{"admin list ok", admin.Token, "GET", "/api/v1/admin/users", "", 200, ""},
		{"admin list as user", ana, "GET", "/api/v1/admin/users", "", 403, "FORBIDDEN"},
		{"admin list no token", "", "GET", "/api/v1/admin/users", "", 401, "UNAUTHORIZED"},
		// DELETE /notes/:id (last, it removes the note)
		{"delete someone else's", bob, "DELETE", one, "", 403, "FORBIDDEN"},
		{"delete no token", "", "DELETE", one, "", 401, "UNAUTHORIZED"},
		{"delete ok", ana, "DELETE", one, "", 204, ""},
		{"delete again is 404", ana, "DELETE", one, "", 404, "NOT_FOUND"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveAs(r, tc.token, tc.method, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d, want %d; body %s", tc.method, tc.path, rec.Code, tc.want, rec.Body.String())
			}
			if tc.code != "" {
				var e struct {
					Code string `json:"code"`
				}
				if json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Code != tc.code {
					t.Errorf("error code = %q, want %q; body %s", e.Code, tc.code, rec.Body.String())
				}
			}
		})
	}

	// Refresh and logout success paths (they need a real token pair).
	p := loginPair(t, r, "ana@example.com")
	rec = serve(r, "POST", "/api/v1/auth/refresh", `{"refresh_token":"`+p.RefreshToken+`"}`)
	var next tokenPair
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &next) != nil || next.RefreshToken == "" {
		t.Fatalf("refresh ok: %d %s", rec.Code, rec.Body.String())
	}
	if rec := serve(r, "POST", "/api/v1/auth/logout", `{"refresh_token":"`+next.RefreshToken+`"}`); rec.Code != 204 {
		t.Fatalf("logout ok: %d %s", rec.Code, rec.Body.String())
	}
}
