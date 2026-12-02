package handler_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/handler"
)

func TestAuthEndpoints(t *testing.T) {
	s := newTestRouter(t)
	access := s.user("ana@example.com", "customer")
	_, refresh := s.login("ana@example.com")
	creds := `{"email":"ana@example.com","password":"password123"}`

	s.run(t, []tc{
		{"register 201", "POST", "/api/v1/auth/register", "", `{"email":"bob@example.com","password":"password123"}`, 201, ""},
		{"register 400", "POST", "/api/v1/auth/register", "", `{"email":"nope","password":"short"}`, 400, "validation_failed"},
		{"register 400 not json", "POST", "/api/v1/auth/register", "", `{`, 400, "invalid_json"},
		{"register 409", "POST", "/api/v1/auth/register", "", creds, 409, "email_taken"},
		{"login 200", "POST", "/api/v1/auth/login", "", creds, 200, ""},
		{"login 400", "POST", "/api/v1/auth/login", "", `{"email":"ana@example.com"}`, 400, "validation_failed"},
		{"login 401", "POST", "/api/v1/auth/login", "", `{"email":"ana@example.com","password":"wrong-pass"}`, 401, "invalid_credentials"},
		{"me 200", "GET", "/api/v1/auth/me", access, "", 200, ""},
		{"me 401", "GET", "/api/v1/auth/me", "", "", 401, "unauthorized"},
		{"refresh 400", "POST", "/api/v1/auth/refresh", "", `{}`, 400, "validation_failed"},
		{"refresh 200", "POST", "/api/v1/auth/refresh", "", `{"refresh_token":"` + refresh + `"}`, 200, ""},
		{"refresh 401 reused", "POST", "/api/v1/auth/refresh", "", `{"refresh_token":"` + refresh + `"}`, 401, "invalid_refresh_token"},
		{"logout 400", "POST", "/api/v1/auth/logout", "", `{}`, 400, "validation_failed"},
		{"logout 204", "POST", "/api/v1/auth/logout", "", `{"refresh_token":"x"}`, 204, ""},
	})

	t.Run("register always creates a customer, even if a role is sent", func(t *testing.T) {
		w := s.do("POST", "/api/v1/auth/register", "", `{"email":"eve@example.com","password":"password123","role":"admin"}`)
		var u struct {
			Role string `json:"role"`
		}
		decode(t, w, &u)
		if w.Code != 201 || u.Role != "customer" {
			t.Errorf("status %d role %q, want 201 customer", w.Code, u.Role)
		}
		if strings.Contains(w.Body.String(), "$2a$") {
			t.Error("response leaks the password hash")
		}
	})
}

func TestAdminRoleEndpoint(t *testing.T) {
	s := newTestRouter(t)
	customer := s.user("cus@example.com", "customer") // ID 1
	staff := s.user("staff@example.com", "staff")     // ID 2
	admin := s.user("root@example.com", "admin")      // ID 3

	s.run(t, []tc{
		{"list 200 admin", "GET", "/api/v1/admin/users", admin, "", 200, ""},
		{"list 403 staff", "GET", "/api/v1/admin/users", staff, "", 403, "forbidden"},
		{"list 403 customer", "GET", "/api/v1/admin/users", customer, "", 403, "forbidden"},
		{"list 401", "GET", "/api/v1/admin/users", "", "", 401, "unauthorized"},

		{"customer cannot make themselves staff", "PATCH", "/api/v1/admin/users/1/role", customer, `{"role":"staff"}`, 403, "forbidden"},
		{"staff cannot make a user staff", "PATCH", "/api/v1/admin/users/1/role", staff, `{"role":"staff"}`, 403, "forbidden"},
		{"admin makes a user staff", "PATCH", "/api/v1/admin/users/1/role", admin, `{"role":"staff"}`, 200, ""},
		{"invalid role 400", "PATCH", "/api/v1/admin/users/1/role", admin, `{"role":"root"}`, 400, "validation_failed"},
		{"own role 409", "PATCH", "/api/v1/admin/users/3/role", admin, `{"role":"customer"}`, 409, "own_role"},
		{"missing user 404", "PATCH", "/api/v1/admin/users/99/role", admin, `{"role":"staff"}`, 404, "not_found"},
		{"bad id 400", "PATCH", "/api/v1/admin/users/x/role", admin, `{"role":"staff"}`, 400, "invalid_id"},
	})

	t.Run("new role is in the next token", func(t *testing.T) {
		access, _ := s.login("cus@example.com")
		w := s.do("GET", "/api/v1/auth/me", access, "")
		if !strings.Contains(w.Body.String(), `"role":"staff"`) {
			t.Errorf("me = %s", w.Body)
		}
	})
}

func TestHealthAndMiddleware(t *testing.T) {
	newRouter := func(ready func(context.Context) error) *gin.Engine {
		r, err := handler.NewRouter(handler.RouterConfig{
			CORSAllowedOrigins: []string{allowedOrigin}, GlobalRateLimit: 100, LoginRateLimit: 5, Ready: ready,
		}, handler.Services{})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	up := newRouter(func(context.Context) error { return nil })
	down := newRouter(func(context.Context) error { return errors.New("connection refused") })
	for _, tt := range []struct {
		name   string
		router *gin.Engine
		path   string
		want   int
	}{
		{"healthz up", up, "/healthz", 200},
		{"readyz up", up, "/readyz", 200},
		{"healthz while db down", down, "/healthz", 200},
		{"readyz 503 while db down", down, "/readyz", 503},
		{"unknown route", up, "/nope", 404},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tt.router.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
			if w.Header().Get("X-Request-ID") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("missing request ID or security headers: %v", w.Header())
			}
		})
	}

	t.Run("sixth login in a minute is 429", func(t *testing.T) {
		s := newTestRouter(t, withLoginLimit(5))
		body := `{"email":"x@example.com","password":"password123"}`
		for i := 1; i <= 5; i++ {
			if w := s.do("POST", "/api/v1/auth/login", "", body); w.Code != 401 {
				t.Fatalf("attempt %d: %d", i, w.Code)
			}
		}
		if w := s.do("POST", "/api/v1/auth/login", "", body); w.Code != 429 {
			t.Errorf("attempt 6: %d, want 429", w.Code)
		}
	})

	t.Run("bad trusted proxy", func(t *testing.T) {
		if _, err := handler.NewRouter(handler.RouterConfig{TrustedProxies: []string{"x"}}, handler.Services{}); err == nil {
			t.Error("want an error")
		}
	})
}
