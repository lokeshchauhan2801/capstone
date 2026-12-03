package triage

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
	"go.uber.org/zap"
)

const maxErrorLen = 500

// Runner triages one ticket. *Triager implements it.
type Runner interface {
	Triage(ctx context.Context, ticket model.Ticket, messages []model.Message) (Draft, error)
}

// PoolConfig sizes the worker pool.
type PoolConfig struct {
	Workers     int
	QueueSize   int
	Timeout     time.Duration // per ticket
	Model       string        // recorded on each draft
	ResumeEvery time.Duration // how often to re-scan for pending tickets; 0 = never
}

// Pool runs triage in the background so creating a ticket returns at once.
//
// The database is the source of truth: a ticket's triage_status stays
// "pending" until a worker finishes it. Enqueue is only a fast path; if the
// queue is full or the server restarts, Resume finds every pending (or
// interrupted "running") ticket again, so no ticket is lost.
type Pool struct {
	store  service.Store
	runner Runner
	cfg    PoolConfig
	log    *zap.Logger

	queue chan uint
	stop  chan struct{}
	wg    sync.WaitGroup

	mu      sync.Mutex
	queued  map[uint]bool // queued or being processed, to avoid duplicates
	started bool
	stopped bool
}

func NewPool(store service.Store, runner Runner, cfg PoolConfig, log *zap.Logger) *Pool {
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.QueueSize < 1 {
		cfg.QueueSize = 100
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Pool{
		store: store, runner: runner, cfg: cfg, log: log,
		queue:  make(chan uint, cfg.QueueSize),
		stop:   make(chan struct{}),
		queued: map[uint]bool{},
	}
}

// Start launches the workers and, if configured, the periodic Resume.
func (p *Pool) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started || p.stopped {
		return
	}
	p.started = true
	for range p.cfg.Workers {
		p.wg.Add(1)
		go p.worker()
	}
	if p.cfg.ResumeEvery > 0 {
		p.wg.Add(1)
		go p.resumeLoop()
	}
}

// Enqueue asks for a ticket to be triaged without blocking. It returns false
// if the pool is stopped or the queue is full; the ticket then stays pending
// and the next Resume picks it up.
func (p *Pool) Enqueue(ticketID uint) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	if p.queued[ticketID] {
		return true
	}
	select {
	case p.queue <- ticketID:
		p.queued[ticketID] = true
		return true
	default:
		p.log.Warn("triage queue full; ticket stays pending", zap.Uint("ticket_id", ticketID))
		return false
	}
}

// Resume queues every ticket whose triage is pending or was interrupted.
// It returns how many it queued.
func (p *Pool) Resume(ctx context.Context) (int, error) {
	ids, err := p.store.Tickets().NeedingTriage(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if p.Enqueue(id) {
			n++
		}
	}
	if n > 0 {
		p.log.Info("triage resumed", zap.Int("tickets", n))
	}
	return n, nil
}

// Stop stops taking work and waits for running triages to finish, or for
// ctx to end. Queued tickets stay pending in the database for next time.
func (p *Pool) Stop(ctx context.Context) error {
	p.mu.Lock()
	if !p.stopped {
		p.stopped = true
		close(p.stop)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
		p.log.Info("triage pool stopped")
		return nil
	case <-ctx.Done():
		return errors.New("triage pool: workers still running at shutdown deadline")
	}
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for {
		// Check stop first so a stopping pool takes no new work.
		select {
		case <-p.stop:
			return
		default:
		}
		select {
		case <-p.stop:
			return
		case id := <-p.queue:
			p.process(id)
			p.mu.Lock()
			delete(p.queued, id)
			p.mu.Unlock()
		}
	}
}

func (p *Pool) resumeLoop() {
	defer p.wg.Done()
	ticker := time.NewTicker(p.cfg.ResumeEvery)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
			if _, err := p.Resume(context.Background()); err != nil {
				p.log.Error("triage resume failed", zap.Error(err))
			}
		}
	}
}

// process triages one ticket and saves a pending draft, or marks the
// ticket's triage failed with the reason.
func (p *Pool) process(id uint) {
	ctx, cancel := context.WithTimeout(context.Background(), p.cfg.Timeout)
	defer cancel()
	log := p.log.With(zap.Uint("ticket_id", id))
	tickets := p.store.Tickets()

	t, err := tickets.Get(ctx, id)
	if err != nil {
		log.Error("triage: load ticket", zap.Error(err))
		return
	}
	if t.TriageStatus != model.TriagePending && t.TriageStatus != model.TriageRunning {
		return // already done; a stale queue entry
	}
	if err := tickets.SetTriageStatus(ctx, id, model.TriageRunning, ""); err != nil {
		log.Error("triage: mark running", zap.Error(err))
		return
	}
	start := time.Now()
	messages, err := tickets.Messages(ctx, id, false)
	var draft Draft
	if err == nil {
		draft, err = p.runner.Triage(ctx, t, messages)
	}
	if err != nil {
		p.fail(id, err, log)
		return
	}

	err = p.store.Transaction(ctx, func(tx service.Store) error {
		if err := tx.Drafts().SupersedePending(ctx, id); err != nil {
			return err
		}
		if _, err := tx.Drafts().Create(ctx, model.AIDraft{
			TicketID: id, Category: draft.Category, Priority: draft.Priority,
			Reply: draft.Reply, Summary: draft.Summary, Model: p.cfg.Model,
			Steps: draft.Steps, Status: model.DraftPending,
		}); err != nil {
			return err
		}
		return tx.Tickets().SetTriageStatus(ctx, id, model.TriageDone, "")
	})
	if err != nil {
		p.fail(id, err, log)
		return
	}
	log.Info("triage done", zap.Int("steps", draft.Steps), zap.Duration("took", time.Since(start)),
		zap.String("category", draft.Category), zap.String("priority", draft.Priority))
}

func (p *Pool) fail(id uint, cause error, log *zap.Logger) {
	msg := cause.Error()
	if len(msg) > maxErrorLen {
		msg = msg[:maxErrorLen]
	}
	// A fresh context: the triage context may be what timed out.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.store.Tickets().SetTriageStatus(ctx, id, model.TriageFailed, msg); err != nil {
		log.Error("triage: mark failed", zap.Error(err))
	}
	log.Warn("triage failed", zap.Error(cause))
}

// RunnerFunc adapts a function to Runner (handy in tests).
type RunnerFunc func(ctx context.Context, ticket model.Ticket, messages []model.Message) (Draft, error)

func (f RunnerFunc) Triage(ctx context.Context, t model.Ticket, m []model.Message) (Draft, error) {
	return f(ctx, t, m)
}
