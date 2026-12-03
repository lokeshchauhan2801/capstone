package triage_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/ai"
	"github.com/lokeshchauhan2801/capstone/internal/ai/aitest"
	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/triage"
)

var goodDraft = triage.Draft{Category: model.CategoryBilling, Priority: model.PriorityHigh, Reply: "We will refund you.", Summary: "double charge", Steps: 2}

func newTicket(t *testing.T, store *fake.Store, triageStatus string) uint {
	t.Helper()
	ctx := context.Background()
	tk, err := store.Tickets().Create(ctx, model.Ticket{CustomerID: 1, Subject: "Charged twice", Status: model.StatusOpen,
		Priority: model.PriorityMedium, Category: model.CategoryGeneral, TriageStatus: triageStatus})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.Tickets().AddMessage(ctx, model.Message{TicketID: tk.ID, AuthorID: 1, Body: "I was charged twice"})
	_, _ = store.Tickets().AddMessage(ctx, model.Message{TicketID: tk.ID, AuthorID: 9, Body: "VIP", Internal: true})
	return tk.ID
}

// waitFor polls until cond is true or fails the test after 2 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func ticketTriage(store *fake.Store, id uint) model.Ticket {
	tk, _ := store.Tickets().Get(context.Background(), id)
	return tk
}

func newPool(store *fake.Store, r triage.Runner) *triage.Pool {
	return triage.NewPool(store, r, triage.PoolConfig{Workers: 2, QueueSize: 10, Timeout: time.Second, Model: "test-model"}, nil)
}

func TestPoolSavesDraft(t *testing.T) {
	store := fake.NewStore()
	id := newTicket(t, store, model.TriagePending)
	var seen []model.Message
	pool := newPool(store, triage.RunnerFunc(func(_ context.Context, tk model.Ticket, msgs []model.Message) (triage.Draft, error) {
		seen = msgs
		if ticketTriage(store, tk.ID).TriageStatus != model.TriageRunning {
			t.Error("ticket not marked running during triage")
		}
		return goodDraft, nil
	}))
	pool.Start()
	defer pool.Stop(context.Background())

	if !pool.Enqueue(id) {
		t.Fatal("Enqueue returned false")
	}
	waitFor(t, "triage done", func() bool { return ticketTriage(store, id).TriageStatus == model.TriageDone })

	d, err := store.Drafts().Latest(context.Background(), id)
	if err != nil || d.Status != model.DraftPending || d.Category != model.CategoryBilling || d.Reply != goodDraft.Reply ||
		d.Model != "test-model" || d.Steps != 2 {
		t.Errorf("draft = %+v, %v", d, err)
	}
	if len(seen) != 1 || seen[0].Internal {
		t.Errorf("runner got messages %+v, want only the public one", seen)
	}
	if tk := ticketTriage(store, id); tk.Status != model.StatusOpen || tk.Priority != model.PriorityMedium {
		t.Errorf("triage changed the ticket itself: %+v (only a person may apply a draft)", tk)
	}
}

func TestPoolMarksFailure(t *testing.T) {
	store := fake.NewStore()
	id := newTicket(t, store, model.TriagePending)
	pool := newPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		return triage.Draft{}, errors.New(strings.Repeat("x", 600))
	}))
	pool.Start()
	defer pool.Stop(context.Background())

	pool.Enqueue(id)
	waitFor(t, "triage failed", func() bool { return ticketTriage(store, id).TriageStatus == model.TriageFailed })
	if got := ticketTriage(store, id).TriageError; len(got) != 500 {
		t.Errorf("triage_error length = %d, want 500 (truncated)", len(got))
	}
	if _, err := store.Drafts().Latest(context.Background(), id); err == nil {
		t.Error("a failed triage saved a draft")
	}
}

func TestPoolResumeAndRestart(t *testing.T) {
	store := fake.NewStore()
	pending := newTicket(t, store, model.TriagePending)
	interrupted := newTicket(t, store, model.TriageRunning) // server died mid-triage
	done := newTicket(t, store, model.TriageDone)
	failed := newTicket(t, store, model.TriageFailed)

	var calls atomic.Int32
	pool := newPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		calls.Add(1)
		return goodDraft, nil
	}))
	n, err := pool.Resume(context.Background()) // before Start: queued, not lost
	if err != nil || n != 2 {
		t.Fatalf("Resume() = %d, %v; want 2", n, err)
	}
	pool.Start()
	defer pool.Stop(context.Background())
	waitFor(t, "both triaged", func() bool {
		return ticketTriage(store, pending).TriageStatus == model.TriageDone && ticketTriage(store, interrupted).TriageStatus == model.TriageDone
	})
	if calls.Load() != 2 || ticketTriage(store, done).TriageStatus != model.TriageDone || ticketTriage(store, failed).TriageStatus != model.TriageFailed {
		t.Errorf("calls = %d; done and failed tickets must not be re-run by Resume", calls.Load())
	}

	// A stale queue entry for a finished ticket is skipped.
	pool.Enqueue(done)
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 2 {
		t.Errorf("finished ticket was triaged again")
	}
}

func TestPoolNoDuplicatesAndFullQueue(t *testing.T) {
	store := fake.NewStore()
	block := make(chan struct{})
	pool := triage.NewPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		<-block
		return goodDraft, nil
	}), triage.PoolConfig{QueueSize: 1, Timeout: time.Second}, nil) // 1 worker (default), queue of 1

	a, b := newTicket(t, store, model.TriagePending), newTicket(t, store, model.TriagePending)
	if !pool.Enqueue(a) || !pool.Enqueue(a) {
		t.Fatal("enqueue a")
	}
	if pool.Enqueue(b) {
		t.Error("full queue accepted another ticket")
	}
	if ticketTriage(store, b).TriageStatus != model.TriagePending {
		t.Error("ticket that did not fit must stay pending for Resume")
	}
	pool.Start()
	pool.Start() // idempotent
	close(block)
	waitFor(t, "a done", func() bool { return ticketTriage(store, a).TriageStatus == model.TriageDone })
	if _, err := pool.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "b done after Resume", func() bool { return ticketTriage(store, b).TriageStatus == model.TriageDone })
	_ = pool.Stop(context.Background())
}

func TestPoolStopWaitsForRunningTriage(t *testing.T) {
	store := fake.NewStore()
	id := newTicket(t, store, model.TriagePending)
	started := make(chan struct{})
	pool := newPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		close(started)
		time.Sleep(100 * time.Millisecond)
		return goodDraft, nil
	}))
	pool.Start()
	pool.Enqueue(id)
	<-started
	if err := pool.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ticketTriage(store, id).TriageStatus != model.TriageDone {
		t.Error("Stop returned before the running triage finished")
	}
	if pool.Enqueue(newTicket(t, store, model.TriagePending)) {
		t.Error("stopped pool accepted work")
	}
	_ = pool.Stop(context.Background()) // safe to call twice
}

func TestPoolStopDeadline(t *testing.T) {
	store := fake.NewStore()
	id := newTicket(t, store, model.TriagePending)
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{})
	pool := newPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		close(started)
		<-release
		return goodDraft, nil
	}))
	pool.Start()
	pool.Enqueue(id)
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := pool.Stop(ctx); err == nil {
		t.Error("want an error when triage outlives the deadline")
	}
}

func TestPoolSupersedesOldDraftsAndResumesPeriodically(t *testing.T) {
	store := fake.NewStore()
	id := newTicket(t, store, model.TriagePending)
	pool := triage.NewPool(store, triage.RunnerFunc(func(context.Context, model.Ticket, []model.Message) (triage.Draft, error) {
		return goodDraft, nil
	}), triage.PoolConfig{Workers: 1, QueueSize: 5, Timeout: time.Second, ResumeEvery: 10 * time.Millisecond}, nil)
	pool.Start()
	defer pool.Stop(context.Background())

	// Never enqueued: the periodic Resume finds it.
	waitFor(t, "first draft", func() bool { return ticketTriage(store, id).TriageStatus == model.TriageDone })
	first, _ := store.Drafts().Latest(context.Background(), id)

	_ = store.Tickets().SetTriageStatus(context.Background(), id, model.TriagePending, "") // re-run
	waitFor(t, "second draft", func() bool {
		d, _ := store.Drafts().Latest(context.Background(), id)
		return d.ID != first.ID
	})
	// The first draft is now superseded, so it can no longer be approved.
	if pend := countDrafts(store, model.DraftPending); pend != 1 {
		t.Errorf("%d pending drafts, want 1", pend)
	}
}

// countDrafts counts drafts with status across the store.
func countDrafts(store *fake.Store, status string) int {
	st, _ := store.Stats(context.Background())
	return int(st.DraftsByStatus[status])
}

// TestPoolWithRealAgent runs the real triage agent against a scripted LLM.
func TestPoolWithRealAgent(t *testing.T) {
	store := fake.NewStore()
	kb := fake.NewKBRepo()
	_, _ = kb.Create(context.Background(), model.KBArticle{Title: "Refunds", Body: "Refunds take five days."})
	id := newTicket(t, store, model.TriagePending)
	llm := aitest.New(
		aitest.Call("1", "search_kb", map[string]string{"query": "refunds"}),
		aitest.Call("2", "submit_draft", map[string]string{"category": "billing", "priority": "high", "reply": "Refunds take five days.", "summary": "refund"}),
	)
	pool := newPool(store, triage.New(llm, kb, 6))
	pool.Start()
	defer pool.Stop(context.Background())
	pool.Enqueue(id)
	waitFor(t, "draft", func() bool { return ticketTriage(store, id).TriageStatus == model.TriageDone })
	if d, _ := store.Drafts().Latest(context.Background(), id); d.Reply != "Refunds take five days." || d.Steps != 2 {
		t.Errorf("draft = %+v", d)
	}

	// A runaway model marks the ticket failed with the reason.
	id2 := newTicket(t, store, model.TriagePending)
	runaway := aitest.New(aitest.Call("1", "search_kb", map[string]string{"query": "x"}))
	runaway.Repeat = true
	pool2 := newPool(store, triage.New(runaway, kb, 3))
	pool2.Start()
	defer pool2.Stop(context.Background())
	pool2.Enqueue(id2)
	waitFor(t, "failed", func() bool { return ticketTriage(store, id2).TriageStatus == model.TriageFailed })
	if got := ticketTriage(store, id2).TriageError; got != ai.ErrTooManySteps.Error() {
		t.Errorf("triage_error = %q", got)
	}
}
