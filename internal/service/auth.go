package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"golang.org/x/crypto/bcrypt"
)

const (
	bcryptCost      = 12
	AccessTokenTTL  = 15 * time.Minute
	RefreshTokenTTL = 7 * 24 * time.Hour
)

// UserRepository is the storage the auth and user services need. Create
// returns ErrEmailTaken for a duplicate email; the getters and UpdateRole
// return ErrNotFound for a missing user.
type UserRepository interface {
	Create(ctx context.Context, u model.User) (model.User, error)
	GetByEmail(ctx context.Context, email string) (model.User, error)
	GetByID(ctx context.Context, id uint) (model.User, error)
	List(ctx context.Context) ([]model.User, error)
	UpdateRole(ctx context.Context, id uint, role string) (model.User, error)
}

// RefreshTokenRepository stores refresh token hashes. Consume deletes and
// returns a token in one step, or returns ErrNotFound.
type RefreshTokenRepository interface {
	Create(ctx context.Context, t model.RefreshToken) error
	Consume(ctx context.Context, hash string) (model.RefreshToken, error)
	DeleteByHash(ctx context.Context, hash string) error
}

// Claims are the JWT claims: sub (user ID), role, iat and exp.
type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

// TokenPair is what login and refresh return.
type TokenPair struct {
	AccessToken  string
	RefreshToken string
}

type AuthService struct {
	users  UserRepository
	tokens RefreshTokenRepository
	secret []byte
	cost   int
	now    func() time.Time
}

// AuthOption changes a default of the AuthService, mainly for tests.
type AuthOption func(*AuthService)

// WithBcryptCost sets the bcrypt cost (default 12). Tests use bcrypt.MinCost
// so they run fast.
func WithBcryptCost(cost int) AuthOption {
	return func(s *AuthService) { s.cost = cost }
}

// WithClock replaces time.Now, so tests can control token expiry.
func WithClock(now func() time.Time) AuthOption {
	return func(s *AuthService) { s.now = now }
}

func NewAuthService(users UserRepository, tokens RefreshTokenRepository, secret string, opts ...AuthOption) *AuthService {
	s := &AuthService{users: users, tokens: tokens, secret: []byte(secret), cost: bcryptCost, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// BcryptCost returns the bcrypt cost used for new password hashes.
func (s *AuthService) BcryptCost() int { return s.cost }

// Register creates a customer account with a bcrypt hash of the password.
// It always creates a customer: only an admin can give a user another role.
func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	return s.createUser(ctx, email, password, model.RoleCustomer)
}

// EnsureAdmin creates the seed admin, or makes an existing account with
// that email an admin. Used at startup and by the seed command.
func (s *AuthService) EnsureAdmin(ctx context.Context, email, password string) (model.User, error) {
	u, err := s.users.GetByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		return s.createUser(ctx, email, password, model.RoleAdmin)
	}
	if err != nil {
		return model.User{}, err
	}
	if u.Role == model.RoleAdmin {
		return u, nil
	}
	return s.users.UpdateRole(ctx, u.ID, model.RoleAdmin)
}

func (s *AuthService) createUser(ctx context.Context, email, password, role string) (model.User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return model.User{}, err
	}
	return s.users.Create(ctx, model.User{
		Email:        normalizeEmail(email),
		PasswordHash: string(hash),
		Role:         role,
	})
}

// Login checks the credentials and returns a new access and refresh token.
func (s *AuthService) Login(ctx context.Context, email, password string) (TokenPair, error) {
	u, err := s.users.GetByEmail(ctx, normalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, ErrInvalidCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return TokenPair{}, ErrInvalidCredentials
	}
	return s.issue(ctx, u)
}

// Refresh rotates a refresh token: the old one is deleted and can never be
// used again, and a new pair is returned.
func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	t, err := s.tokens.Consume(ctx, hashToken(refreshToken))
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return TokenPair{}, err
	}
	if s.now().After(t.ExpiresAt) {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	u, err := s.users.GetByID(ctx, t.UserID)
	if errors.Is(err, ErrNotFound) {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return TokenPair{}, err
	}
	return s.issue(ctx, u)
}

// Logout deletes the refresh token. Logging out with an unknown token is not
// an error, so the call is safe to repeat.
func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	return s.tokens.DeleteByHash(ctx, hashToken(refreshToken))
}

// ParseAccessToken verifies the signature, the algorithm (HS256 only) and the
// expiry, and returns the caller. Any failure is ErrUnauthorized.
func (s *AuthService) ParseAccessToken(token string) (Actor, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) {
		return s.secret, nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil {
		return Actor{}, ErrUnauthorized
	}
	id, err := strconv.ParseUint(claims.Subject, 10, 0)
	if err != nil || id == 0 {
		return Actor{}, ErrUnauthorized
	}
	return Actor{UserID: uint(id), Role: claims.Role}, nil
}

// issue creates a signed access token and a random refresh token, and stores
// the refresh token's hash.
func (s *AuthService) issue(ctx context.Context, u model.User) (TokenPair, error) {
	now := s.now()
	claims := Claims{
		Role: u.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(u.ID), 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return TokenPair{}, err
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return TokenPair{}, err
	}
	refresh := base64.RawURLEncoding.EncodeToString(buf)
	err = s.tokens.Create(ctx, model.RefreshToken{
		UserID:    u.ID,
		TokenHash: hashToken(refresh),
		ExpiresAt: now.Add(RefreshTokenTTL),
	})
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, RefreshToken: refresh}, nil
}

// hashToken returns the hex SHA-256 of a refresh token. Refresh tokens are
// long random values, so a fast hash is enough (unlike passwords).
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
