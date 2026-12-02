package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/pkg/response"
	"go.uber.org/zap"
)

func newEngine(mw ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(ErrorHandler(zap.NewNop()))
	r.Use(mw...)
	return r
}

func serve(r *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestErrorHandlerMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"app error", response.BadRequest("bad", "bad input"), 400},
		{"wrapped app error", errors.Join(errors.New("ctx"), service.ErrForbidden), 403},
		{"not found", service.ErrNotFound, 404},
		{"unknown error hides details", errors.New("pq: connection refused"), 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newEngine()
			r.GET("/", func(c *gin.Context) { _ = c.Error(tt.err) })
			w := serve(r, httptest.NewRequest("GET", "/", nil))
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
			if tt.want == 500 && w.Body.String() != `{"code":"internal_error","message":"internal server error","details":{}}` {
				t.Errorf("500 body = %s", w.Body)
			}
		})
	}

	t.Run("does not write twice", func(t *testing.T) {
		r := newEngine()
		r.GET("/", func(c *gin.Context) {
			c.String(200, "ok")
			_ = c.Error(errors.New("late error"))
		})
		if w := serve(r, httptest.NewRequest("GET", "/", nil)); w.Code != 200 || w.Body.String() != "ok" {
			t.Errorf("got %d %q", w.Code, w.Body)
		}
	})
}

func TestAuthRequiredAndRequireRole(t *testing.T) {
	users := fake.NewUserRepo()
	auth := service.NewAuthService(users, fake.NewTokenRepo(), "test-secret-that-is-at-least-32-chars", service.WithBcryptCost(4))
	ctx := t.Context()
	if _, err := auth.Register(ctx, "ana@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	pair, err := auth.Login(ctx, "ana@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}

	r := newEngine(AuthRequired(auth))
	r.GET("/me", func(c *gin.Context) {
		a := Actor(c)
		c.JSON(200, gin.H{"id": a.UserID, "role": a.Role})
	})
	r.GET("/admin", RequireRole(model.RoleAdmin), func(c *gin.Context) { c.Status(204) })
	r.GET("/staff", RequireRole(model.RoleStaff, model.RoleAdmin), func(c *gin.Context) { c.Status(204) })

	tests := []struct {
		name, path, header string
		want               int
	}{
		{"valid token", "/me", "Bearer " + pair.AccessToken, 200},
		{"missing header", "/me", "", 401},
		{"no Bearer prefix", "/me", pair.AccessToken, 401},
		{"lowercase bearer", "/me", "bearer " + pair.AccessToken, 401},
		{"empty token", "/me", "Bearer ", 401},
		{"malformed token", "/me", "Bearer abc.def.ghi", 401},
		{"customer is not admin", "/admin", "Bearer " + pair.AccessToken, 403},
		{"customer is not staff", "/staff", "Bearer " + pair.AccessToken, 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.path, nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			w := serve(r, req)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", w.Code, tt.want, w.Body)
			}
			if tt.want == 200 && w.Body.String() != `{"id":1,"role":"customer"}` {
				t.Errorf("body = %s", w.Body)
			}
		})
	}

	t.Run("admin passes RequireRole", func(t *testing.T) {
		users.SetRole(1, model.RoleAdmin)
		adminPair, _ := auth.Login(ctx, "ana@example.com", "password123")
		for _, path := range []string{"/admin", "/staff"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("Authorization", "Bearer "+adminPair.AccessToken)
			if w := serve(r, req); w.Code != 204 {
				t.Errorf("%s: status = %d, want 204", path, w.Code)
			}
		}
	})
}

func TestRateLimit(t *testing.T) {
	r := newEngine(RateLimit(3, time.Minute))
	r.GET("/", func(c *gin.Context) { c.Status(200) })
	hit := func(ip string) int {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = ip + ":1234"
		return serve(r, req).Code
	}
	for i := 1; i <= 3; i++ {
		if code := hit("10.0.0.1"); code != 200 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if code := hit("10.0.0.1"); code != 429 {
		t.Errorf("4th request: %d, want 429", code)
	}
	if code := hit("10.0.0.2"); code != 200 {
		t.Errorf("another IP: %d, want 200 (limits are per IP)", code)
	}
}

func TestRateLimitForgetsIdleClients(t *testing.T) {
	r := newEngine(RateLimit(1, 20*time.Millisecond))
	r.GET("/", func(c *gin.Context) { c.Status(200) })
	hit := func() int {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "10.0.0.1:1"
		return serve(r, req).Code
	}
	if hit() != 200 || hit() != 429 {
		t.Fatal("limit of 1 not applied")
	}
	time.Sleep(50 * time.Millisecond)
	if code := hit(); code != 200 {
		t.Errorf("after the period: %d, want 200", code)
	}
}

func TestSecurityHeadersAndCORS(t *testing.T) {
	r := newEngine(SecurityHeaders(), CORS([]string{"http://localhost:3000"}))
	r.GET("/", func(c *gin.Context) { c.Status(200) })

	w := serve(r, httptest.NewRequest("GET", "/", nil))
	for h, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Content-Security-Policy":   "default-src 'none'; frame-ancestors 'none'",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		"Cache-Control":             "no-store",
	} {
		if got := w.Header().Get(h); got != want {
			t.Errorf("%s = %q, want %q", h, got, want)
		}
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	w = serve(r, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("allowed origin headers = %v", w.Header())
	}
}

func TestRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Recovery(zap.NewNop()))
	r.GET("/", func(c *gin.Context) { panic("boom") })
	w := serve(r, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || w.Body.String() != `{"code":"internal_error","message":"internal server error","details":{}}` {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}
