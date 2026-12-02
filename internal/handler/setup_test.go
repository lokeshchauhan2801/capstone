package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/handler"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"golang.org/x/crypto/bcrypt"
)

const (
	testSecret    = "test-secret-that-is-at-least-32-chars"
	allowedOrigin = "http://localhost:3000"
	password      = "password123"
)

type testServer struct {
	t      *testing.T
	router *gin.Engine
	users  *fake.UserRepo
	store  *fake.Store
	auth   *service.AuthService
}

type option func(*handler.RouterConfig)

func withLoginLimit(n int) option { return func(c *handler.RouterConfig) { c.LoginRateLimit = n } }

// newTestRouter builds the real router (all middleware and routes) on top of
// in-memory repositories.
func newTestRouter(t *testing.T, opts ...option) *testServer {
	t.Helper()
	gin.SetMode(gin.TestMode)
	users := fake.NewUserRepo()
	auth := service.NewAuthService(users, fake.NewTokenRepo(), testSecret, service.WithBcryptCost(bcrypt.MinCost))
	cfg := handler.RouterConfig{
		CORSAllowedOrigins: []string{allowedOrigin},
		GlobalRateLimit:    10000,
		LoginRateLimit:     10000,
	}
	for _, o := range opts {
		o(&cfg)
	}
	store := fake.NewStore()
	r, err := handler.NewRouter(cfg, handler.Services{
		Auth:    auth,
		Users:   service.NewUserService(users),
		Tickets: service.NewTicketService(store, users, nil),
		KB:      service.NewKBService(fake.NewKBRepo()),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &testServer{t: t, router: r, users: users, store: store, auth: auth}
}

// do sends a request and returns the recorder. token may be empty.
func (s *testServer) do(method, path, token, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	return w
}

// user registers email as a customer, sets role (if not customer) and
// returns a fresh access token carrying that role.
func (s *testServer) user(email, role string) string {
	s.t.Helper()
	w := s.do("POST", "/api/v1/auth/register", "", `{"email":"`+email+`","password":"`+password+`"}`)
	if w.Code != http.StatusCreated {
		s.t.Fatalf("register %s: %d %s", email, w.Code, w.Body)
	}
	var u struct {
		ID uint `json:"id"`
	}
	decode(s.t, w, &u)
	if role != "customer" {
		s.users.SetRole(u.ID, role)
	}
	access, _ := s.login(email)
	return access
}

func (s *testServer) login(email string) (access, refresh string) {
	s.t.Helper()
	w := s.do("POST", "/api/v1/auth/login", "", `{"email":"`+email+`","password":"`+password+`"}`)
	if w.Code != http.StatusOK {
		s.t.Fatalf("login %s: %d %s", email, w.Code, w.Body)
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	decode(s.t, w, &tok)
	return tok.AccessToken, tok.RefreshToken
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

type errorBody struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details"`
}

type tc struct {
	name     string
	method   string
	path     string
	token    string
	body     string
	wantCode int
	wantErr  string // expected error "code" field, if an error
}

// run checks status codes, and that every error uses the standard shape.
func (s *testServer) run(t *testing.T, cases []tc) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := s.do(c.method, c.path, c.token, c.body)
			if w.Code != c.wantCode {
				t.Fatalf("status = %d, want %d; body %s", w.Code, c.wantCode, w.Body)
			}
			if c.wantErr == "" {
				return
			}
			var e errorBody
			decode(t, w, &e)
			if e.Code != c.wantErr || e.Message == "" || e.Details == nil {
				t.Errorf("error body = %+v, want code %q with message and details", e, c.wantErr)
			}
		})
	}
}
