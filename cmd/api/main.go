package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/config"
	"github.com/lokeshchauhan2801/capstone/internal/database"
	"github.com/lokeshchauhan2801/capstone/internal/handler"
	"github.com/lokeshchauhan2801/capstone/internal/logger"
	"github.com/lokeshchauhan2801/capstone/internal/repository"
	"github.com/lokeshchauhan2801/capstone/internal/server"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/migrations"
	"go.uber.org/zap"
)

const shutdownTimeout = 10 * time.Second

func main() {
	cfg, err := config.Load()
	if err != nil {
		zap.Must(zap.NewProduction()).Fatal("invalid config", zap.Error(err))
	}
	log, err := logger.New(cfg.AppEnv, cfg.LogLevel)
	if err != nil {
		zap.Must(zap.NewProduction()).Fatal("create logger", zap.Error(err))
	}
	defer func() { _ = log.Sync() }()

	if err := run(cfg, log); err != nil {
		log.Fatal("server stopped", zap.Error(err))
	}
}

func run(cfg config.Config, log *zap.Logger) error {
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	log.Info("connected to PostgreSQL")

	applied, err := database.Migrate(ctx, db, migrations.FS)
	if err != nil {
		return err
	}
	log.Info("migrations up to date", zap.Strings("applied", applied))

	users := repository.NewUserRepository(db)
	tokens := repository.NewRefreshTokenRepository(db)
	authSvc := service.NewAuthService(users, tokens, cfg.JWTSecret)
	userSvc := service.NewUserService(users)

	if cfg.AdminEmail != "" {
		if _, err := authSvc.EnsureAdmin(ctx, cfg.AdminEmail, cfg.AdminPassword); err != nil {
			return err
		}
		log.Info("seed admin ready", zap.String("email", cfg.AdminEmail))
	}

	r, err := handler.NewRouter(handler.RouterConfig{
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies:     cfg.TrustedProxies,
		GlobalRateLimit:    100,
		LoginRateLimit:     5,
		Logger:             log,
		Ready:              sqlDB.PingContext,
	}, handler.Services{
		Auth:    authSvc,
		Users:   userSvc,
		Tickets: service.NewTicketService(repository.NewStore(db), users, nil),
		KB:      service.NewKBService(repository.NewKBRepository(db)),
	})
	if err != nil {
		return err
	}

	srv := server.New(":"+cfg.Port, r)
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	return server.Run(ctx, srv, ln, log, shutdownTimeout)
}
