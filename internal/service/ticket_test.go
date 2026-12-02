package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lokeshchauhan2801/capstone/internal/fake"
	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

// recordingQueue is an Enqueuer that records the ticket IDs it is given.
type recordingQueue struct{ ids []uint }

func (q *recordingQueue) Enqueue(id uint) bool { q.ids = append(q.ids, id); return true }

type ticketEnv struct {
	svc   *service.TicketService
	store *fake.Store
	queue *recordingQueue
	users *fake.UserRepo
	ana   service.Actor // customer
	bob   service.Actor // customer
	sam   service.Actor // staff
	root  service.Actor // admin
}

func newTickets(t *testing.T) *ticketEnv {
	t.Helper()
	ctx := context.Background()
	users := fake.NewUserRepo()
	mk := func(email, role string) service.Actor {
		u, err := users.Create(ctx, model.User{Email: email, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return service.Actor{UserID: u.ID, Role: role}
	}
	env := &ticketEnv{store: fake.NewStore(), queue: &recordingQueue{}, users: users}
	env.ana = mk("ana@example.com", model.RoleCustomer)
	env.bob = mk("bob@example.com", model.RoleCustomer)
	env.sam = mk("sam@example.com", model.RoleStaff)
	env.root = mk("root@example.com", model.RoleAdmin)
	env.svc = service.NewTicketService(env.store, users, env.queue)
	return env
}

// raise creates a ticket for actor and returns its ID.
func (e *ticketEnv) raise(t *testing.T, actor service.Actor, subject string) uint {
	t.Helper()
	d, err := e.svc.Create(context.Background(), actor, subject, "Please help with "+subject)
	if err != nil {
		t.Fatal(err)
	}
	return d.Ticket.ID
}

func TestCreateTicket(t *testing.T) {
	ctx := context.Background()
	env := newTickets(t)

	d, err := env.svc.Create(ctx, env.ana, "  Cannot log in ", " I get an error ")
	if err != nil {
		t.Fatal(err)
	}
	tk := d.Ticket
	if tk.Subject != "Cannot log in" || tk.CustomerID != env.ana.UserID || tk.Status != model.StatusOpen ||
		tk.Priority != model.PriorityMedium || tk.Category != model.CategoryGeneral || tk.TriageStatus != model.TriagePending {
		t.Errorf("ticket = %+v", tk)
	}
	if len(d.Messages) != 1 || d.Messages[0].Body != "I get an error" || d.Messages[0].AuthorID != env.ana.UserID {
		t.Errorf("first message = %+v", d.Messages)
	}
	if len(env.queue.ids) != 1 || env.queue.ids[0] != tk.ID {
		t.Errorf("triage queued %v, want [%d]", env.queue.ids, tk.ID)
	}

	for _, tt := range []struct {
		name          string
		actor         service.Actor
		subject, body string
		wantErr       error
	}{
		{"staff cannot raise tickets", env.sam, "Subject", "Body", service.ErrCustomerOnly},
		{"blank subject", env.ana, "   ", "Body", service.ErrBlankText},
		{"blank body", env.ana, "Subject", " \n ", service.ErrBlankText},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := env.svc.Create(ctx, tt.actor, tt.subject, tt.body); !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}

	t.Run("rolls back the ticket if the first message fails", func(t *testing.T) {
		env := newTickets(t)
		env.store.FailNextMessage = errors.New("disk full")
		if _, err := env.svc.Create(ctx, env.ana, "Subject", "Body"); err == nil {
			t.Fatal("want an error")
		}
		if list, total, _ := env.svc.List(ctx, env.ana, service.TicketFilter{}, false); total != 0 || len(list) != 0 {
			t.Errorf("ticket kept after rollback: %v", list)
		}
		if len(env.queue.ids) != 0 {
			t.Error("failed ticket was queued for triage")
		}
	})
}

func TestTicketVisibility(t *testing.T) {
	ctx := context.Background()
	env := newTickets(t)
	id := env.raise(t, env.ana, "Ana's ticket")
	if _, err := env.svc.Reply(ctx, env.sam, id, "Customer seems upset", true); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Reply(ctx, env.sam, id, "We are on it", false); err != nil {
		t.Fatal(err)
	}

	t.Run("owner sees the ticket without internal notes", func(t *testing.T) {
		d, err := env.svc.Get(ctx, env.ana, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Messages) != 2 {
			t.Fatalf("got %d messages, want 2 (internal note hidden)", len(d.Messages))
		}
		for _, m := range d.Messages {
			if m.Internal {
				t.Error("customer sees an internal note")
			}
		}
	})
	t.Run("staff see internal notes", func(t *testing.T) {
		d, _ := env.svc.Get(ctx, env.sam, id)
		if len(d.Messages) != 3 {
			t.Errorf("got %d messages, want 3", len(d.Messages))
		}
	})
	t.Run("another customer gets not found, like a missing ID", func(t *testing.T) {
		if _, err := env.svc.Get(ctx, env.bob, id); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("Get: %v, want ErrNotFound", err)
		}
		if _, err := env.svc.Reply(ctx, env.bob, id, "hi", false); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("Reply: %v, want ErrNotFound", err)
		}
		if _, err := env.svc.Get(ctx, env.bob, 999); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("missing: %v", err)
		}
	})
	t.Run("another customer never sees it in a list", func(t *testing.T) {
		list, total, _ := env.svc.List(ctx, env.bob, service.TicketFilter{}, false)
		if total != 0 || len(list) != 0 {
			t.Errorf("bob sees %v", list)
		}
	})
}

func TestReplyStatusRules(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		start      string
		staff      bool
		internal   bool
		wantStatus string
		wantErr    error
	}{
		{"staff reply waits for customer", model.StatusOpen, true, false, model.StatusWaitingCustomer, nil},
		{"internal note keeps status", model.StatusInProgress, true, true, model.StatusInProgress, nil},
		{"customer reply reopens waiting ticket", model.StatusWaitingCustomer, false, false, model.StatusOpen, nil},
		{"customer reply reopens resolved ticket", model.StatusResolved, false, false, model.StatusOpen, nil},
		{"customer reply keeps in_progress", model.StatusInProgress, false, false, model.StatusInProgress, nil},
		{"closed ticket takes no replies", model.StatusClosed, false, false, model.StatusClosed, service.ErrTicketClosed},
		{"customer cannot send internal notes", model.StatusOpen, false, true, model.StatusOpen, service.ErrInternalStaffOnly},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTickets(t)
			id := env.raise(t, env.ana, "Subject")
			env.setStatus(t, id, tt.start)
			actor := env.ana
			if tt.staff {
				actor = env.sam
			}
			_, err := env.svc.Reply(ctx, actor, id, "A reply", tt.internal)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Reply() error = %v, want %v", err, tt.wantErr)
			}
			d, _ := env.svc.Get(ctx, env.sam, id)
			if d.Ticket.Status != tt.wantStatus {
				t.Errorf("status = %s, want %s", d.Ticket.Status, tt.wantStatus)
			}
		})
	}

	t.Run("first_response_at is set once, by the first public staff reply", func(t *testing.T) {
		env := newTickets(t)
		id := env.raise(t, env.ana, "Subject")
		_, _ = env.svc.Reply(ctx, env.sam, id, "note", true)
		if d, _ := env.svc.Get(ctx, env.sam, id); d.Ticket.FirstResponseAt != nil {
			t.Fatal("internal note set first_response_at")
		}
		_, _ = env.svc.Reply(ctx, env.sam, id, "first", false)
		first, _ := env.svc.Get(ctx, env.sam, id)
		_, _ = env.svc.Reply(ctx, env.sam, id, "second", false)
		second, _ := env.svc.Get(ctx, env.sam, id)
		if first.Ticket.FirstResponseAt == nil || !second.Ticket.FirstResponseAt.Equal(*first.Ticket.FirstResponseAt) {
			t.Errorf("first_response_at = %v then %v", first.Ticket.FirstResponseAt, second.Ticket.FirstResponseAt)
		}
	})

	t.Run("blank reply", func(t *testing.T) {
		env := newTickets(t)
		id := env.raise(t, env.ana, "Subject")
		if _, err := env.svc.Reply(ctx, env.ana, id, "  ", false); !errors.Is(err, service.ErrBlankText) {
			t.Errorf("error = %v", err)
		}
	})
}

func (e *ticketEnv) setStatus(t *testing.T, id uint, status string) {
	t.Helper()
	tk, _ := e.store.Tickets().Get(context.Background(), id)
	tk.Status = status
	if _, err := e.store.Tickets().Update(context.Background(), tk); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestUpdateTicket(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		actor   func(*ticketEnv) service.Actor
		start   string
		update  func(*ticketEnv) service.TicketUpdate
		wantErr error
		check   func(*testing.T, *ticketEnv, model.Ticket)
	}{
		{
			name:  "staff change status, priority and category",
			actor: func(e *ticketEnv) service.Actor { return e.sam },
			start: model.StatusOpen,
			update: func(*ticketEnv) service.TicketUpdate {
				return service.TicketUpdate{Status: ptr(model.StatusInProgress), Priority: ptr(model.PriorityUrgent), Category: ptr(model.CategoryBilling)}
			},
			check: func(t *testing.T, _ *ticketEnv, tk model.Ticket) {
				if tk.Status != model.StatusInProgress || tk.Priority != model.PriorityUrgent || tk.Category != model.CategoryBilling {
					t.Errorf("ticket = %+v", tk)
				}
			},
		},
		{
			name:   "assign to staff, admin may update too",
			actor:  func(e *ticketEnv) service.Actor { return e.root },
			start:  model.StatusOpen,
			update: func(e *ticketEnv) service.TicketUpdate { return service.TicketUpdate{AssigneeID: ptr(e.sam.UserID)} },
			check: func(t *testing.T, e *ticketEnv, tk model.Ticket) {
				if tk.AssigneeID == nil || *tk.AssigneeID != e.sam.UserID {
					t.Errorf("assignee = %v", tk.AssigneeID)
				}
			},
		},
		{
			name:    "cannot assign to a customer",
			actor:   func(e *ticketEnv) service.Actor { return e.sam },
			start:   model.StatusOpen,
			update:  func(e *ticketEnv) service.TicketUpdate { return service.TicketUpdate{AssigneeID: ptr(e.bob.UserID)} },
			wantErr: service.ErrInvalidAssignee,
		},
		{
			name:    "cannot assign to a missing user",
			actor:   func(e *ticketEnv) service.Actor { return e.sam },
			start:   model.StatusOpen,
			update:  func(*ticketEnv) service.TicketUpdate { return service.TicketUpdate{AssigneeID: ptr(uint(999))} },
			wantErr: service.ErrInvalidAssignee,
		},
		{
			name:    "closed is final",
			actor:   func(e *ticketEnv) service.Actor { return e.sam },
			start:   model.StatusClosed,
			update:  func(*ticketEnv) service.TicketUpdate { return service.TicketUpdate{Status: ptr(model.StatusOpen)} },
			wantErr: service.ErrInvalidTransition,
		},
		{
			name:  "resolved cannot go back to in_progress",
			actor: func(e *ticketEnv) service.Actor { return e.sam },
			start: model.StatusResolved,
			update: func(*ticketEnv) service.TicketUpdate {
				return service.TicketUpdate{Status: ptr(model.StatusInProgress)}
			},
			wantErr: service.ErrInvalidTransition,
		},
		{
			name:  "customers cannot update",
			actor: func(e *ticketEnv) service.Actor { return e.ana },
			start: model.StatusOpen,
			update: func(*ticketEnv) service.TicketUpdate {
				return service.TicketUpdate{Priority: ptr(model.PriorityUrgent)}
			},
			wantErr: service.ErrForbidden,
		},
		{
			name:    "empty update",
			actor:   func(e *ticketEnv) service.Actor { return e.sam },
			start:   model.StatusOpen,
			update:  func(*ticketEnv) service.TicketUpdate { return service.TicketUpdate{} },
			wantErr: service.ErrEmptyUpdate,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTickets(t)
			id := env.raise(t, env.ana, "Subject")
			env.setStatus(t, id, tt.start)
			tk, err := env.svc.Update(ctx, tt.actor(env), id, tt.update(env))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Update() error = %v, want %v", err, tt.wantErr)
			}
			if tt.check != nil {
				tt.check(t, env, tk)
			}
		})
	}

	t.Run("unassign with 0", func(t *testing.T) {
		env := newTickets(t)
		id := env.raise(t, env.ana, "Subject")
		_, _ = env.svc.Update(ctx, env.sam, id, service.TicketUpdate{AssigneeID: ptr(env.sam.UserID)})
		tk, err := env.svc.Update(ctx, env.sam, id, service.TicketUpdate{AssigneeID: ptr(uint(0))})
		if err != nil || tk.AssigneeID != nil {
			t.Errorf("assignee = %v, %v", tk.AssigneeID, err)
		}
	})
	t.Run("missing ticket", func(t *testing.T) {
		env := newTickets(t)
		if _, err := env.svc.Update(ctx, env.sam, 999, service.TicketUpdate{Priority: ptr(model.PriorityLow)}); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestListTickets(t *testing.T) {
	ctx := context.Background()
	env := newTickets(t)
	// Ana raises four tickets, Bob one; staff set priorities.
	prio := map[string]string{"A low": model.PriorityLow, "B urgent": model.PriorityUrgent, "C medium": model.PriorityMedium, "D urgent": model.PriorityUrgent}
	for _, subject := range []string{"A low", "B urgent", "C medium", "D urgent"} {
		id := env.raise(t, env.ana, subject)
		_, _ = env.svc.Update(ctx, env.sam, id, service.TicketUpdate{Priority: ptr(prio[subject])})
	}
	bobs := env.raise(t, env.bob, "E bob")
	_, _ = env.svc.Update(ctx, env.sam, bobs, service.TicketUpdate{AssigneeID: ptr(env.sam.UserID), Category: ptr(model.CategoryBilling)})

	subjects := func(list []model.Ticket) string {
		var s []string
		for _, tk := range list {
			s = append(s, tk.Subject)
		}
		return strings.Join(s, "|")
	}
	tests := []struct {
		name      string
		actor     service.Actor
		filter    service.TicketFilter
		mine      bool
		want      string
		wantTotal int64
	}{
		{"staff queue: urgent first, then oldest", env.sam, service.TicketFilter{}, false, "B urgent|D urgent|C medium|E bob|A low", 5},
		{"customer: own only, newest first", env.ana, service.TicketFilter{}, false, "D urgent|C medium|B urgent|A low", 4},
		{"customer filters cannot escape own tickets", env.bob, service.TicketFilter{CustomerID: env.ana.UserID}, false, "E bob", 1},
		{"filter by priority", env.sam, service.TicketFilter{Priority: model.PriorityUrgent}, false, "B urgent|D urgent", 2},
		{"filter by category", env.sam, service.TicketFilter{Category: model.CategoryBilling}, false, "E bob", 1},
		{"filter by status", env.sam, service.TicketFilter{Status: model.StatusClosed}, false, "", 0},
		{"assignee=me", env.sam, service.TicketFilter{}, true, "E bob", 1},
		{"assignee=me ignored for customers", env.ana, service.TicketFilter{}, true, "D urgent|C medium|B urgent|A low", 4},
		{"page 2 of 2", env.sam, service.TicketFilter{Page: 2, Limit: 3}, false, "E bob|A low", 5},
		{"limit is capped", env.sam, service.TicketFilter{Limit: 1000}, false, "B urgent|D urgent|C medium|E bob|A low", 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list, total, err := env.svc.List(ctx, tt.actor, tt.filter, tt.mine)
			if err != nil {
				t.Fatal(err)
			}
			if got := subjects(list); got != tt.want || total != tt.wantTotal {
				t.Errorf("got %q (total %d), want %q (total %d)", got, total, tt.want, tt.wantTotal)
			}
		})
	}
}
