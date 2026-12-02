package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"golang.org/x/crypto/bcrypt"
)

const testSecret = "test-secret-that-is-at-least-32-chars"

type authEnv struct {
	svc    *service.AuthService
	users  *fake.UserRepo
	tokens *fake.TokenRepo
	now    time.Time
}

// newAuth returns an auth service with fast bcrypt and a controllable clock,
// plus one registered user: ana@example.com / password123 (ID 1).
func newAuth(t *testing.T) *authEnv {
	t.Helper()
	env := &authEnv{users: fake.NewUserRepo(), tokens: fake.NewTokenRepo(), now: time.Now()}
	env.svc = service.NewAuthService(env.users, env.tokens, testSecret,
		service.WithBcryptCost(bcrypt.MinCost),
		service.WithClock(func() time.Time { return env.now }),
	)
	if _, err := env.svc.Register(context.Background(), "ana@example.com", "password123"); err != nil {
		t.Fatalf("setup register: %v", err)
	}
	return env
}

func TestDefaultBcryptCost(t *testing.T) {
	svc := service.NewAuthService(fake.NewUserRepo(), fake.NewTokenRepo(), testSecret)
	if svc.BcryptCost() != 12 {
		t.Errorf("BcryptCost() = %d, want 12", svc.BcryptCost())
	}
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name    string
		email   string
		wantErr error
	}{
		{"new email", "bob@example.com", nil},
		{"duplicate email", "ana@example.com", service.ErrEmailTaken},
		{"duplicate email, different case and spaces", "  ANA@Example.com ", service.ErrEmailTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newAuth(t)
			u, err := env.svc.Register(context.Background(), tt.email, "secret-pass")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Register() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if u.Role != model.RoleCustomer || u.Email != "bob@example.com" {
				t.Errorf("got role %q email %q", u.Role, u.Email)
			}
			if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("secret-pass")) != nil {
				t.Error("stored hash does not match the password")
			}
			if u.PasswordHash == "secret-pass" {
				t.Error("password stored in plain text")
			}
		})
	}
}

func TestLogin(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
		wantErr  error
	}{
		{"success", "ana@example.com", "password123", nil},
		{"email is normalised", " ANA@example.com", "password123", nil},
		{"wrong password", "ana@example.com", "wrong-password", service.ErrInvalidCredentials},
		{"unknown email", "nobody@example.com", "password123", service.ErrInvalidCredentials},
		{"empty password", "ana@example.com", "", service.ErrInvalidCredentials},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newAuth(t)
			pair, err := env.svc.Login(context.Background(), tt.email, tt.password)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Login() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if env.tokens.Len() != 0 {
					t.Error("failed login stored a refresh token")
				}
				return
			}
			actor, err := env.svc.ParseAccessToken(pair.AccessToken)
			if err != nil {
				t.Fatalf("ParseAccessToken: %v", err)
			}
			if actor.UserID != 1 || actor.Role != model.RoleCustomer {
				t.Errorf("actor = %+v, want user 1", actor)
			}
			if pair.RefreshToken == "" || env.tokens.Len() != 1 {
				t.Error("refresh token not issued and stored")
			}
		})
	}
}

func TestParseAccessToken(t *testing.T) {
	env := newAuth(t)
	pair, err := env.svc.Login(context.Background(), "ana@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	sign := func(method jwt.SigningMethod, key any, claims service.Claims) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	claims := func(sub string, exp time.Time) service.Claims {
		c := service.Claims{Role: model.RoleCustomer, RegisteredClaims: jwt.RegisteredClaims{Subject: sub}}
		if !exp.IsZero() {
			c.ExpiresAt = jwt.NewNumericDate(exp)
		}
		return c
	}
	future := env.now.Add(time.Hour)

	tests := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{"valid", pair.AccessToken, false},
		{"malformed", "not-a-jwt", true},
		{"wrong secret", sign(jwt.SigningMethodHS256, []byte("another-secret-another-secret-xx"), claims("1", future)), true},
		{"alg none", sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims("1", future)), true},
		{"HS512 not allowed", sign(jwt.SigningMethodHS512, []byte(testSecret), claims("1", future)), true},
		{"expired", sign(jwt.SigningMethodHS256, []byte(testSecret), claims("1", env.now.Add(-time.Second))), true},
		{"no expiry", sign(jwt.SigningMethodHS256, []byte(testSecret), claims("1", time.Time{})), true},
		{"bad subject", sign(jwt.SigningMethodHS256, []byte(testSecret), claims("abc", future)), true},
		{"zero subject", sign(jwt.SigningMethodHS256, []byte(testSecret), claims("0", future)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.svc.ParseAccessToken(tt.token)
			if tt.wantErr && !errors.Is(err, service.ErrUnauthorized) {
				t.Errorf("error = %v, want ErrUnauthorized", err)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}

	t.Run("expires after 15 minutes", func(t *testing.T) {
		env.now = env.now.Add(service.AccessTokenTTL + time.Second)
		if _, err := env.svc.ParseAccessToken(pair.AccessToken); !errors.Is(err, service.ErrUnauthorized) {
			t.Errorf("error = %v, want ErrUnauthorized", err)
		}
	})
}

func TestRefreshAndLogout(t *testing.T) {
	ctx := context.Background()

	t.Run("rotation: old token works once", func(t *testing.T) {
		env := newAuth(t)
		first, _ := env.svc.Login(ctx, "ana@example.com", "password123")
		second, err := env.svc.Refresh(ctx, first.RefreshToken)
		if err != nil {
			t.Fatalf("first refresh: %v", err)
		}
		if second.RefreshToken == first.RefreshToken {
			t.Error("refresh token was not rotated")
		}
		if _, err := env.svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, service.ErrInvalidRefreshToken) {
			t.Errorf("reusing old token: error = %v, want ErrInvalidRefreshToken", err)
		}
		if _, err := env.svc.Refresh(ctx, second.RefreshToken); err != nil {
			t.Errorf("new token should work: %v", err)
		}
	})

	t.Run("logout revokes the token", func(t *testing.T) {
		env := newAuth(t)
		pair, _ := env.svc.Login(ctx, "ana@example.com", "password123")
		if err := env.svc.Logout(ctx, pair.RefreshToken); err != nil {
			t.Fatal(err)
		}
		if _, err := env.svc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, service.ErrInvalidRefreshToken) {
			t.Errorf("error = %v, want ErrInvalidRefreshToken", err)
		}
		if err := env.svc.Logout(ctx, pair.RefreshToken); err != nil {
			t.Errorf("second logout should be harmless: %v", err)
		}
	})

	t.Run("expired refresh token", func(t *testing.T) {
		env := newAuth(t)
		pair, _ := env.svc.Login(ctx, "ana@example.com", "password123")
		env.now = env.now.Add(service.RefreshTokenTTL + time.Minute)
		if _, err := env.svc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, service.ErrInvalidRefreshToken) {
			t.Errorf("error = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("unknown token", func(t *testing.T) {
		env := newAuth(t)
		if _, err := env.svc.Refresh(ctx, "made-up"); !errors.Is(err, service.ErrInvalidRefreshToken) {
			t.Errorf("error = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("user deleted after login", func(t *testing.T) {
		env := newAuth(t)
		pair, _ := env.svc.Login(ctx, "ana@example.com", "password123")
		env.users.Delete(1)
		if _, err := env.svc.Refresh(ctx, pair.RefreshToken); !errors.Is(err, service.ErrInvalidRefreshToken) {
			t.Errorf("error = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("refreshed token carries the current role", func(t *testing.T) {
		env := newAuth(t)
		pair, _ := env.svc.Login(ctx, "ana@example.com", "password123")
		env.users.SetRole(1, model.RoleAdmin)
		next, err := env.svc.Refresh(ctx, pair.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		actor, _ := env.svc.ParseAccessToken(next.AccessToken)
		if !actor.IsAdmin() {
			t.Errorf("role = %q, want admin", actor.Role)
		}
	})
}

func TestEnsureAdmin(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the admin", func(t *testing.T) {
		env := newAuth(t)
		u, err := env.svc.EnsureAdmin(ctx, "Root@Example.com", "admin-password")
		if err != nil || u.Role != model.RoleAdmin || u.Email != "root@example.com" {
			t.Fatalf("EnsureAdmin() = %+v, %v", u, err)
		}
		if _, err := env.svc.Login(ctx, "root@example.com", "admin-password"); err != nil {
			t.Errorf("admin cannot log in: %v", err)
		}
	})

	t.Run("promotes an existing account and is idempotent", func(t *testing.T) {
		env := newAuth(t) // ana@example.com is a customer
		for i := 0; i < 2; i++ {
			u, err := env.svc.EnsureAdmin(ctx, "ana@example.com", "ignored-password")
			if err != nil || u.ID != 1 || u.Role != model.RoleAdmin {
				t.Fatalf("run %d: EnsureAdmin() = %+v, %v", i, u, err)
			}
		}
	})
}
