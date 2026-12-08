package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/bhagyanshgarg/notes-api/internal/model"
	"github.com/bhagyanshgarg/notes-api/internal/service"
)

// stubUsers and stubRefresh let these tests run without a database.
type stubUsers struct{}

func (stubUsers) Create(_ context.Context, u model.User) (model.User, error) { return u, nil }
func (stubUsers) FindByEmail(context.Context, string) (model.User, error) {
	return model.User{}, service.ErrNotFound
}
func (stubUsers) FindByID(_ context.Context, id uint) (model.User, error) {
	if id != 1 {
		return model.User{}, service.ErrNotFound
	}
	return model.User{ID: 1, Email: "ana@example.com", Role: "user"}, nil
}
func (stubUsers) List(context.Context) ([]model.User, error) {
	return []model.User{{ID: 1, Email: "ana@example.com", Role: "user"}}, nil
}

type stubRefresh struct{}

func (stubRefresh) Create(context.Context, model.RefreshToken) error { return nil }
func (stubRefresh) Consume(context.Context, string) (model.RefreshToken, error) {
	return model.RefreshToken{}, service.ErrNotFound
}
func (stubRefresh) Delete(context.Context, string) error { return nil }

// signToken builds a token the way the service does, but lets tests break one thing.
func signToken(method jwt.SigningMethod, key any, sub, role string, exp time.Time) string {
	claims := jwt.MapClaims{"sub": sub, "role": role, "iat": time.Now().Unix()}
	if !exp.IsZero() {
		claims["exp"] = exp.Unix()
	}
	tok, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		panic(err)
	}
	return tok
}

func userToken() string {
	return signToken(jwt.SigningMethodHS256, []byte(testSecret), "1", "user", time.Now().Add(time.Hour))
}

func adminToken() string {
	return signToken(jwt.SigningMethodHS256, []byte(testSecret), "1", "admin", time.Now().Add(time.Hour))
}

func TestAuthRequiredRejectsBadTokens(t *testing.T) {
	r := stubRouter(nil)
	hour := time.Now().Add(time.Hour)
	valid := userToken()

	tests := []struct {
		name   string
		header string
		code   int
	}{
		{"valid token", "Bearer " + valid, 200},
		{"no header", "", 401},
		{"scheme only", "Bearer", 401},
		{"empty token", "Bearer ", 401},
		{"two spaces", "Bearer  " + valid, 401},
		{"quoted token", `Bearer "` + valid + `"`, 401},
		{"wrong scheme", "Basic " + valid, 401},
		{"no scheme", valid, 401},
		{"lower-case scheme", "bearer " + valid, 401},
		{"garbage token", "Bearer not-a-jwt", 401},
		{"expired", "Bearer " + signToken(jwt.SigningMethodHS256, []byte(testSecret), "1", "user", time.Now().Add(-time.Minute)), 401},
		{"signed with another secret", "Bearer " + signToken(jwt.SigningMethodHS256, []byte("another-secret-another-secret-0000"), "1", "user", hour), 401},
		{"alg none", "Bearer " + signToken(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "1", "admin", hour), 401},
		{"other HMAC algorithm", "Bearer " + signToken(jwt.SigningMethodHS512, []byte(testSecret), "1", "user", hour), 401},
		{"no expiry", "Bearer " + signToken(jwt.SigningMethodHS256, []byte(testSecret), "1", "user", time.Time{}), 401},
		{"user no longer exists", "Bearer " + signToken(jwt.SigningMethodHS256, []byte(testSecret), "42", "user", hour), 401},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/auth/me", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Fatalf("code = %d, want %d (%s)", rec.Code, tc.code, rec.Body.String())
			}
			if tc.code == 401 {
				if er := decode(t, rec); er.Code != "UNAUTHORIZED" {
					t.Errorf("code = %q", er.Code)
				}
			}
		})
	}
}

func TestExpiredTokenSaysSo(t *testing.T) {
	expired := signToken(jwt.SigningMethodHS256, []byte(testSecret), "1", "user", time.Now().Add(-time.Minute))
	rec := serveAs(stubRouter(nil), expired, "GET", "/api/v1/auth/me", "")
	if !strings.Contains(rec.Body.String(), "Token expired") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestEveryProtectedRouteNeedsAToken(t *testing.T) {
	r := stubRouter(nil)
	routes := [][2]string{
		{"GET", "/api/v1/auth/me"},
		{"POST", "/api/v1/notes"}, {"GET", "/api/v1/notes"}, {"GET", "/api/v1/notes/1"},
		{"PUT", "/api/v1/notes/1"}, {"DELETE", "/api/v1/notes/1"},
		{"GET", "/api/v1/admin/users"},
	}
	for _, rt := range routes {
		if rec := serve(r, rt[0], rt[1], `{"title":"Valid title"}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token = %d, want 401", rt[0], rt[1], rec.Code)
		}
	}
	for _, path := range []string{"/api/v1/auth/register", "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout"} {
		if rec := serve(r, "POST", path, `{}`); rec.Code == http.StatusUnauthorized {
			t.Errorf("POST %s should be public, got 401", path)
		}
	}
}

func TestMeReturnsTheUser(t *testing.T) {
	rec := serveAs(stubRouter(nil), userToken(), "GET", "/api/v1/auth/me", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ana@example.com") || strings.Contains(rec.Body.String(), "password") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestRequireRole(t *testing.T) {
	r := stubRouter(nil)
	if rec := serveAs(r, userToken(), "GET", "/api/v1/admin/users", ""); rec.Code != 403 || decode(t, rec).Code != "FORBIDDEN" {
		t.Errorf("normal user = %d %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(r, adminToken(), "GET", "/api/v1/admin/users", ""); rec.Code != 200 {
		t.Errorf("admin = %d %s", rec.Code, rec.Body.String())
	}
}
