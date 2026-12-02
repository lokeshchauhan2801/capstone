// Command triage runs the AI triage agent on one ticket and prints the
// draft. It does not save anything; use it to try a model or prompt:
//
//	go run ./cmd/triage -ticket 1
package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/ai"
	"github.com/lokeshchauhan2801/capstone/internal/config"
	"github.com/lokeshchauhan2801/capstone/internal/database"
	"github.com/lokeshchauhan2801/capstone/internal/logger"
	"github.com/lokeshchauhan2801/capstone/internal/repository"
	"github.com/lokeshchauhan2801/capstone/internal/triage"
	"go.uber.org/zap"
)

func main() {
	ticketID := flag.Uint("ticket", 0, "ID of the ticket to triage")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		zap.Must(zap.NewProduction()).Fatal("invalid config", zap.Error(err))
	}
	log, err := logger.New(cfg.AppEnv, cfg.LogLevel)
	if err != nil {
		zap.Must(zap.NewProduction()).Fatal("create logger", zap.Error(err))
	}
	defer func() { _ = log.Sync() }()
	if *ticketID == 0 {
		log.Fatal("usage: triage -ticket <id>")
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.TriageTimeout)
	defer cancel()

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		log.Fatal("connect to database", zap.Error(err))
	}
	store := repository.NewStore(db)
	ticket, err := store.Tickets().Get(ctx, uint(*ticketID))
	if err != nil {
		log.Fatal("load ticket", zap.Uint("ticket_id", *ticketID), zap.Error(err))
	}
	messages, err := store.Tickets().Messages(ctx, ticket.ID, false)
	if err != nil {
		log.Fatal("load messages", zap.Error(err))
	}

	client := ai.NewClient(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.TriageTimeout)
	triager := triage.New(client, repository.NewKBRepository(db), cfg.TriageMaxSteps)

	start := time.Now()
	draft, err := triager.Triage(ctx, ticket, messages)
	if err != nil {
		log.Fatal("triage failed", zap.Uint("ticket_id", ticket.ID), zap.String("model", cfg.LLMModel), zap.Error(err))
	}
	log.Info("triage done", zap.Uint("ticket_id", ticket.ID), zap.String("model", cfg.LLMModel),
		zap.Int("steps", draft.Steps), zap.Duration("took", time.Since(start)))

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(draft)
}
