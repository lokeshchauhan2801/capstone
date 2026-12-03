package main

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lokeshchauhan2801/capstone/internal/ai"
	"github.com/lokeshchauhan2801/capstone/internal/config"
	"github.com/lokeshchauhan2801/capstone/internal/database"
	"github.com/lokeshchauhan2801/capstone/internal/handler"
	"github.com/lokeshchauhan2801/capstone/internal/logger"
	"github.com/lokeshchauhan2801/capstone/internal/repository"
	"github.com/lokeshchauhan2801/capstone/internal/server"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/internal/triage"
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
	// Ctrl+C (SIGINT) or SIGTERM from the platform cancels ctx.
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
	kbRepo := repository.NewKBRepository(db)
	store := repository.NewStore(db)

	authSvc := service.NewAuthService(users, tokens, cfg.JWTSecret)
	if cfg.AdminEmail != "" {
		if _, err := authSvc.EnsureAdmin(ctx, cfg.AdminEmail, cfg.AdminPassword); err != nil {
			return err
		}
		log.Info("seed admin ready", zap.String("email", cfg.AdminEmail))
	}

	// Background triage: workers start now and pick up any tickets left
	// pending or interrupted by the last shutdown.
	llm := ai.NewClient(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.TriageTimeout)
	pool := triage.NewPool(store, triage.New(llm, kbRepo, cfg.TriageMaxSteps), triage.PoolConfig{
		Workers:     cfg.TriageWorkers,
		QueueSize:   100,
		Timeout:     cfg.TriageTimeout,
		Model:       cfg.LLMModel,
		ResumeEvery: time.Minute,
	}, log.Named("triage"))
	pool.Start()
	if _, err := pool.Resume(ctx); err != nil {
		log.Error("triage resume failed", zap.Error(err))
	}
	log.Info("triage pool started", zap.Int("workers", cfg.TriageWorkers), zap.String("model", cfg.LLMModel), zap.String("llm", cfg.LLMBaseURL))

	r, err := handler.NewRouter(handler.RouterConfig{
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies:     cfg.TrustedProxies,
		GlobalRateLimit:    100,
		LoginRateLimit:     5,
		Logger:             log,
		Ready:              sqlDB.PingContext,
	}, handler.Services{
		Auth:    authSvc,
		Users:   service.NewUserService(users),
		Tickets: service.NewTicketService(store, users, pool),
		KB:      service.NewKBService(kbRepo),
		Drafts:  service.NewDraftService(store, pool),
	})
	if err != nil {
		return err
	}

	srv := server.New(":"+cfg.Port, r)
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	// Shutdown order: the server first (no new tickets, running requests
	// finish), then the pool (running triages finish; queued ones stay
	// pending in the database for the next start).
	serverErr := server.Run(ctx, srv, ln, log, shutdownTimeout)

	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := pool.Stop(stopCtx); err != nil {
		log.Error("triage pool did not stop in time", zap.Error(err))
	}
	return serverErr
}
