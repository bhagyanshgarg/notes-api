package service

import (
	"context"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/bhagyanshgarg/notes-api/internal/model"
)

const (
	BcryptCost = 12
	TokenTTL   = 15 * time.Minute

	minPasswordLength = 8
	maxPasswordBytes  = 72 // bcrypt ignores (and newer versions reject) anything longer
)

var (
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

// UserRepository is what the auth service needs from user storage.
type UserRepository interface {
	// Create stores the user; it returns ErrEmailTaken if the email exists.
	Create(ctx context.Context, u model.User) (model.User, error)
	// FindByEmail returns ErrNotFound when no user has that email.
	FindByEmail(ctx context.Context, email string) (model.User, error)
}

type AuthService struct {
	repo   UserRepository
	secret []byte
	cost   int
	now    func() time.Time
}

func NewAuthService(repo UserRepository, jwtSecret string) *AuthService {
	return &AuthService{repo: repo, secret: []byte(jwtSecret), cost: BcryptCost, now: time.Now}
}

// Register creates a user with a bcrypt-hashed password and the default role.
func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	email = normalizeEmail(email)
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return model.User{}, &InvalidError{Field: "email", Message: "must be a valid email address"}
	}
	if len(password) < minPasswordLength {
		return model.User{}, &InvalidError{Field: "password", Message: "must be at least 8 characters"}
	}
	if len(password) > maxPasswordBytes {
		return model.User{}, &InvalidError{Field: "password", Message: "must be at most 72 bytes"}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return model.User{}, err
	}
	return s.repo.Create(ctx, model.User{Email: email, PasswordHash: string(hash), Role: "user"})
}

// Login checks the password and returns a signed JWT (HS256) with the claims
// sub (user ID), role, iat and exp. Unknown email and wrong password return the
// same error, so callers cannot tell which accounts exist.
func (s *AuthService) Login(ctx context.Context, email, password string) (string, error) {
	u, err := s.repo.FindByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		// Spend the same time as a real check so timing does not reveal the email.
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return "", ErrInvalidCredentials
	}
	return s.sign(u)
}

func (s *AuthService) sign(u model.User) (string, error) {
	now := s.now()
	claims := jwt.MapClaims{
		"sub":  strconv.FormatUint(uint64(u.ID), 10),
		"role": u.Role,
		"iat":  now.Unix(),
		"exp":  now.Add(TokenTTL).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// dummyHash is a valid bcrypt hash of a random password, used only to equalise timing.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), BcryptCost)
