package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

const testSecret = "0123456789abcdef0123456789abcdef"

// memUsers is an in-memory UserRepository with a unique email, like the real index.
type memUsers struct {
	mu    sync.Mutex
	users map[string]model.User
	next  uint
}

func newMemUsers() *memUsers { return &memUsers{users: map[string]model.User{}, next: 1} }

func (m *memUsers) Create(_ context.Context, u model.User) (model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.users[u.Email]; dup {
		return model.User{}, ErrEmailTaken
	}
	u.ID = m.next
	m.next++
	m.users[u.Email] = u
	return u, nil
}

func (m *memUsers) FindByEmail(_ context.Context, email string) (model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[email]; ok {
		return u, nil
	}
	return model.User{}, ErrNotFound
}

func newAuth(repo UserRepository) *AuthService {
	s := NewAuthService(repo, testSecret)
	s.cost = bcrypt.MinCost // fast hashing for tests; production uses BcryptCost (12)
	return s
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
		seed     bool // register the same email first
		wantErr  error
		field    string
	}{
		{name: "success", email: "ana@example.com", password: "password1"},
		{name: "email is normalised", email: "  Ana@Example.COM ", password: "password1"},
		{name: "duplicate email", email: "ana@example.com", password: "password1", seed: true, wantErr: ErrEmailTaken},
		{name: "duplicate ignoring case", email: "ANA@example.com", password: "password1", seed: true, wantErr: ErrEmailTaken},
		{name: "bad email", email: "not-an-email", password: "password1", wantErr: ErrInvalidInput, field: "email"},
		{name: "empty email", email: "", password: "password1", wantErr: ErrInvalidInput, field: "email"},
		{name: "short password", email: "ana@example.com", password: "short", wantErr: ErrInvalidInput, field: "password"},
		{name: "password too long for bcrypt", email: "ana@example.com", password: strings.Repeat("a", 73), wantErr: ErrInvalidInput, field: "password"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemUsers()
			svc := newAuth(repo)
			if tc.seed {
				if _, err := svc.Register(context.Background(), "ana@example.com", "password1"); err != nil {
					t.Fatal(err)
				}
			}
			u, err := svc.Register(context.Background(), tc.email, tc.password)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.field != "" {
				var inv *InvalidError
				if !errors.As(err, &inv) || inv.Field != tc.field {
					t.Errorf("err = %v, want a problem with %q", err, tc.field)
				}
			}
			if tc.wantErr != nil {
				return
			}
			if u.Email != "ana@example.com" || u.Role != "user" {
				t.Errorf("user = %+v", u)
			}
			if u.PasswordHash == tc.password || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(tc.password)) != nil {
				t.Error("password must be stored as a bcrypt hash")
			}
		})
	}
}

func TestProductionCostIs12(t *testing.T) {
	svc := NewAuthService(newMemUsers(), testSecret)
	u, err := svc.Register(context.Background(), "ana@example.com", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u.PasswordHash, "$2a$12$") {
		t.Errorf("hash = %.7s..., want prefix $2a$12$", u.PasswordHash)
	}
}

func TestLogin(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
		wantErr  error
	}{
		{"success", "ana@example.com", "password1", nil},
		{"success with different email case", "ANA@example.com", "password1", nil},
		{"wrong password", "ana@example.com", "wrong-password", ErrInvalidCredentials},
		{"unknown email", "nobody@example.com", "password1", ErrInvalidCredentials},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newAuth(newMemUsers())
			registered, err := svc.Register(context.Background(), "ana@example.com", "password1")
			if err != nil {
				t.Fatal(err)
			}
			token, err := svc.Login(context.Background(), tc.email, tc.password)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if token != "" {
					t.Error("failed login returned a token")
				}
				return
			}
			parsed, err := jwt.Parse(token, func(*jwt.Token) (any, error) { return []byte(testSecret), nil },
				jwt.WithValidMethods([]string{"HS256"}))
			if err != nil || !parsed.Valid {
				t.Fatalf("token invalid: %v", err)
			}
			claims := parsed.Claims.(jwt.MapClaims)
			if claims["sub"] != "1" || claims["role"] != "user" || registered.ID != 1 {
				t.Errorf("claims = %v", claims)
			}
			iat, _ := claims["iat"].(float64)
			exp, _ := claims["exp"].(float64)
			if time.Duration(exp-iat)*time.Second != 15*time.Minute {
				t.Errorf("token lifetime = %v, want 15m", time.Duration(exp-iat)*time.Second)
			}
		})
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	svc := newAuth(newMemUsers())
	svc.now = func() time.Time { return time.Now().Add(-time.Hour) }
	svc.Register(context.Background(), "ana@example.com", "password1")
	token, _ := svc.Login(context.Background(), "ana@example.com", "password1")
	if _, err := jwt.Parse(token, func(*jwt.Token) (any, error) { return []byte(testSecret), nil }); !errors.Is(err, jwt.ErrTokenExpired) {
		t.Errorf("err = %v, want expired", err)
	}
}
