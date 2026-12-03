// Command seed applies the migrations and loads demo data: the admin from
// ADMIN_EMAIL / ADMIN_PASSWORD, a staff member, two customers, knowledge-base
// articles and four tickets for the triage agent. Safe to run again.
//
//	go run ./cmd/seed
//	docker compose run --rm --entrypoint /app/seed api
package main

import (
	"context"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/config"
	"github.com/lokeshchauhan2801/capstone/internal/database"
	"github.com/lokeshchauhan2801/capstone/internal/logger"
	"github.com/lokeshchauhan2801/capstone/internal/repository"
	"github.com/lokeshchauhan2801/capstone/internal/seed"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"github.com/lokeshchauhan2801/capstone/migrations"
	"go.uber.org/zap"
)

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

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		log.Fatal("connect to database", zap.Error(err))
	}
	if _, err := database.Migrate(ctx, db, migrations.FS); err != nil {
		log.Fatal("migrate", zap.Error(err))
	}

	users := repository.NewUserRepository(db)
	sum, err := seed.Run(ctx, seed.Deps{
		Auth:    service.NewAuthService(users, repository.NewRefreshTokenRepository(db), cfg.JWTSecret),
		Users:   users,
		Tickets: service.NewTicketService(repository.NewStore(db), users, nil),
		KB:      repository.NewKBRepository(db),
	}, cfg.AdminEmail, cfg.AdminPassword)
	if err != nil {
		log.Fatal("seed failed", zap.Error(err))
	}
	log.Info("seed done",
		zap.Strings("users", sum.Users),
		zap.Int("new_articles", sum.Articles),
		zap.Int("new_tickets", sum.Tickets),
		zap.String("demo_password", seed.DemoPassword))
}
