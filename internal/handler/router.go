package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/middleware"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"go.uber.org/zap"
)

// Services are the services the router needs.
type Services struct {
	Auth    *service.AuthService
	Users   *service.UserService
	Tickets *service.TicketService
	KB      *service.KBService
	Drafts  *service.DraftService
}

// RouterConfig holds the HTTP settings.
type RouterConfig struct {
	CORSAllowedOrigins []string
	TrustedProxies     []string
	GlobalRateLimit    int // requests per minute per IP on every route
	LoginRateLimit     int // requests per minute per IP on POST /auth/login

	// Logger receives request and error logs; nil means no logging.
	Logger *zap.Logger
	// Ready reports whether the database is reachable; /readyz returns 503
	// when it fails. nil means always ready.
	Ready func(ctx context.Context) error
}

// NewRouter builds the whole HTTP API. main and the tests both use it, so
// tests exercise the real middleware and routes.
func NewRouter(cfg RouterConfig, s Services) (*gin.Engine, error) {
	r := gin.New()
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, err
	}
	log := cfg.Logger
	if log == nil {
		log = zap.NewNop()
	}
	// RequestID must come before RequestLogger so every log line has the ID.
	r.Use(
		middleware.RequestID(),
		middleware.RequestLogger(log),
		middleware.Recovery(log),
		middleware.SecurityHeaders(),
		middleware.CORS(cfg.CORSAllowedOrigins),
		middleware.ErrorHandler(log),
		middleware.RateLimit(cfg.GlobalRateLimit, time.Minute),
	)

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/readyz", func(c *gin.Context) {
		if cfg.Ready != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := cfg.Ready(ctx); err != nil {
				log.Warn("not ready", zap.String("request_id", middleware.GetRequestID(c)), zap.Error(err))
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})

	v1 := r.Group("/api/v1")
	loggedIn := v1.Group("", middleware.AuthRequired(s.Auth))
	admin := loggedIn.Group("/admin", middleware.RequireRole(model.RoleAdmin))
	// KB writes live at /api/v1/kb but are admin-only.
	kbAdmin := loggedIn.Group("", middleware.RequireRole(model.RoleAdmin))

	auth := NewAuthHandler(s.Auth, s.Users)
	v1.POST("/auth/register", auth.register)
	v1.POST("/auth/login", middleware.RateLimit(cfg.LoginRateLimit, time.Minute), auth.login)
	v1.POST("/auth/refresh", auth.refresh)
	v1.POST("/auth/logout", auth.logout)
	loggedIn.GET("/auth/me", auth.me)

	staff := loggedIn.Group("", middleware.RequireRole(model.RoleStaff, model.RoleAdmin))
	customer := loggedIn.Group("", middleware.RequireRole(model.RoleCustomer))

	tickets := NewTicketHandler(s.Tickets)
	customer.POST("/tickets", tickets.create)
	loggedIn.GET("/tickets", tickets.list)
	loggedIn.GET("/tickets/:id", tickets.get)
	loggedIn.POST("/tickets/:id/messages", tickets.reply)
	staff.PATCH("/tickets/:id", tickets.update)

	drafts := NewDraftHandler(s.Drafts)
	staff.GET("/tickets/:id/ai-draft", drafts.latest)
	staff.POST("/tickets/:id/ai-draft/approve", drafts.approve)
	staff.POST("/tickets/:id/ai-draft/reject", drafts.reject)
	staff.POST("/tickets/:id/triage", drafts.rerun)
	admin.GET("/stats", drafts.stats)

	kb := NewKBHandler(s.KB)
	staff.GET("/kb", kb.list)
	staff.GET("/kb/:id", kb.get)
	kbAdmin.POST("/kb", kb.create)
	kbAdmin.PUT("/kb/:id", kb.update)
	kbAdmin.DELETE("/kb/:id", kb.delete)

	adm := NewAdminHandler(s.Users)
	admin.GET("/users", adm.listUsers)
	admin.PATCH("/users/:id/role", adm.changeRole)

	return r, nil
}
