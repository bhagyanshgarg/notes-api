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

func (m *memUsers) FindByID(_ context.Context, id uint) (model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.ID == id {
			return u, nil
		}
	}
	return model.User{}, ErrNotFound
}

func (m *memUsers) List(context.Context) ([]model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []model.User{}
	for _, u := range m.users {
		out = append(out, u)
	}
	return out, nil
}

func (m *memUsers) setRole(email, role string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[email]
	u.Role = role
	m.users[email] = u
}

// memRefresh is an in-memory RefreshTokenRepository keyed by hash.
type memRefresh struct {
	mu     sync.Mutex
	tokens map[string]model.RefreshToken
}

func newMemRefresh() *memRefresh { return &memRefresh{tokens: map[string]model.RefreshToken{}} }

func (m *memRefresh) Create(_ context.Context, t model.RefreshToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[t.TokenHash] = t
	return nil
}

func (m *memRefresh) Consume(_ context.Context, hash string) (model.RefreshToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[hash]
	if !ok {
		return model.RefreshToken{}, ErrNotFound
	}
	delete(m.tokens, hash)
	return t, nil
}

func (m *memRefresh) Delete(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, hash)
	return nil
}

func newAuth(repo UserRepository) *AuthService {
	s := NewAuthService(repo, newMemRefresh(), testSecret)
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
	svc := NewAuthService(newMemUsers(), newMemRefresh(), testSecret)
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
			pair, err := svc.Login(context.Background(), tc.email, tc.password)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if pair.AccessToken != "" || pair.RefreshToken != "" {
					t.Error("failed login returned a token")
				}
				return
			}
			token := pair.AccessToken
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

func registered(t *testing.T) (*AuthService, *memUsers, *memRefresh) {
	t.Helper()
	users, refresh := newMemUsers(), newMemRefresh()
	svc := NewAuthService(users, refresh, testSecret)
	svc.cost = bcrypt.MinCost
	if _, err := svc.Register(context.Background(), "ana@example.com", "password1"); err != nil {
		t.Fatal(err)
	}
	return svc, users, refresh
}

func TestParseToken(t *testing.T) {
	svc, _, _ := registered(t)
	ctx := context.Background()
	pair, _ := svc.Login(ctx, "ana@example.com", "password1")

	expired := newAuth(newMemUsers())
	expired.now = func() time.Time { return time.Now().Add(-time.Hour) }
	expired.users.Create(ctx, model.User{Email: "ana@example.com", PasswordHash: "x", Role: "user"})
	expiredPair, _ := expired.issue(ctx, model.User{ID: 1, Role: "user"})

	other := NewAuthService(newMemUsers(), newMemRefresh(), "another-secret-another-secret-0000")
	otherPair, _ := other.issue(ctx, model.User{ID: 1, Role: "user"})

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "1", "role": "admin", "exp": time.Now().Add(time.Hour).Unix()}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{"sub": "1", "role": "admin", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(testSecret))
	noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "role": "admin"}).SignedString([]byte(testSecret))
	badSub, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "abc", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(testSecret))

	tests := []struct {
		name    string
		token   string
		want    Claims
		wantErr error
	}{
		{"valid", pair.AccessToken, Claims{UserID: 1, Role: "user"}, nil},
		{"expired", expiredPair.AccessToken, Claims{}, ErrTokenExpired},
		{"signed with another secret", otherPair.AccessToken, Claims{}, ErrInvalidToken},
		{"alg none", none, Claims{}, ErrInvalidToken},
		{"other HMAC algorithm", hs512, Claims{}, ErrInvalidToken},
		{"no exp claim", noExp, Claims{}, ErrInvalidToken},
		{"non-numeric subject", badSub, Claims{}, ErrInvalidToken},
		{"garbage", "not.a.jwt", Claims{}, ErrInvalidToken},
		{"empty", "", Claims{}, ErrInvalidToken},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.ParseToken(tc.token)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Errorf("got %+v, %v; want %+v, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestRefreshRotatesAndOldTokenStopsWorking(t *testing.T) {
	svc, _, refresh := registered(t)
	ctx := context.Background()
	first, _ := svc.Login(ctx, "ana@example.com", "password1")

	second, err := svc.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if second.RefreshToken == first.RefreshToken || second.AccessToken == "" {
		t.Error("refresh must issue a new pair")
	}
	if _, err := svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("reusing the old refresh token: err = %v", err)
	}
	if _, err := svc.Refresh(ctx, second.RefreshToken); err != nil {
		t.Errorf("the new refresh token should work once: %v", err)
	}
	if len(refresh.tokens) != 1 { // only the newest pair's token remains
		t.Errorf("%d refresh tokens stored, want 1", len(refresh.tokens))
	}
}

func TestRefreshTokensAreStoredHashed(t *testing.T) {
	svc, _, refresh := registered(t)
	pair, _ := svc.Login(context.Background(), "ana@example.com", "password1")
	if _, plain := refresh.tokens[pair.RefreshToken]; plain {
		t.Fatal("the raw refresh token is stored")
	}
	if _, ok := refresh.tokens[hashToken(pair.RefreshToken)]; !ok {
		t.Error("the SHA-256 hash is not stored")
	}
}

func TestLogoutInvalidatesRefreshToken(t *testing.T) {
	svc, _, _ := registered(t)
	ctx := context.Background()
	pair, _ := svc.Login(ctx, "ana@example.com", "password1")

	if err := svc.Logout(ctx, pair.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("after logout: err = %v", err)
	}
	if err := svc.Logout(ctx, "never-issued"); err != nil {
		t.Errorf("logging out an unknown token should not fail: %v", err)
	}
}

func TestRefreshRejectsExpiredAndUnknownTokens(t *testing.T) {
	svc, _, _ := registered(t)
	ctx := context.Background()
	pair, _ := svc.Login(ctx, "ana@example.com", "password1")

	if _, err := svc.Refresh(ctx, "never-issued"); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("unknown: %v", err)
	}
	svc.now = func() time.Time { return time.Now().Add(RefreshTokenTTL + time.Minute) }
	if _, err := svc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("expired: %v", err)
	}
}

func TestRefreshPicksUpRoleChange(t *testing.T) {
	svc, users, _ := registered(t)
	ctx := context.Background()
	pair, _ := svc.Login(ctx, "ana@example.com", "password1")

	users.setRole("ana@example.com", RoleAdmin)
	next, err := svc.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims, _ := svc.ParseToken(next.AccessToken); claims.Role != RoleAdmin {
		t.Errorf("role = %q, want admin", claims.Role)
	}
}

func TestMe(t *testing.T) {
	svc, _, _ := registered(t)
	if u, err := svc.Me(context.Background(), 1); err != nil || u.Email != "ana@example.com" {
		t.Errorf("got %+v, %v", u, err)
	}
	if _, err := svc.Me(context.Background(), 99); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("deleted user: %v", err)
	}
}
