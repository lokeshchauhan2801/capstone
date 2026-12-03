package fake

import (
	"context"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/lokeshchauhan2801/capstone/internal/model"
	"github.com/lokeshchauhan2801/capstone/internal/service"
)

// Store is an in-memory service.Store. Transaction snapshots the data and
// restores it if fn fails, so rollback behaves like the database.
type Store struct {
	mu   *sync.Mutex
	data *storeData
	// FailNextMessage makes the next AddMessage fail, to test rollback.
	FailNextMessage error
}

type storeData struct {
	tickets  map[uint]model.Ticket
	messages map[uint]model.Message
	drafts   map[uint]model.AIDraft
	lastIDs  map[string]uint // per table, like database sequences
	clock    time.Time
}

func NewStore() *Store {
	return &Store{mu: &sync.Mutex{}, data: &storeData{
		tickets:  map[uint]model.Ticket{},
		messages: map[uint]model.Message{},
		drafts:   map[uint]model.AIDraft{},
		lastIDs:  map[string]uint{},
		clock:    time.Unix(1_700_000_000, 0),
	}}
}

func (s *Store) Tickets() service.TicketRepository { return (*ticketRepo)(s) }
func (s *Store) Drafts() service.DraftRepository   { return (*draftRepo)(s) }

func (s *Store) Transaction(_ context.Context, fn func(tx service.Store) error) error {
	s.mu.Lock()
	snapshot := storeData{
		tickets:  maps.Clone(s.data.tickets),
		messages: maps.Clone(s.data.messages),
		drafts:   maps.Clone(s.data.drafts),
		lastIDs:  maps.Clone(s.data.lastIDs),
		clock:    s.data.clock,
	}
	s.mu.Unlock()

	if err := fn(s); err != nil {
		s.mu.Lock()
		*s.data = snapshot
		s.mu.Unlock()
		return err
	}
	return nil
}

// tick returns the next ID for table and a timestamp one second after the
// last one, so ordering in tests is stable. The caller holds s.mu.
func (s *Store) tick(table string) (uint, time.Time) {
	s.data.lastIDs[table]++
	s.data.clock = s.data.clock.Add(time.Second)
	return s.data.lastIDs[table], s.data.clock
}

type ticketRepo Store

func (r *ticketRepo) s() *Store { return (*Store)(r) }

func (r *ticketRepo) Create(_ context.Context, t model.Ticket) (model.Ticket, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	t.ID, t.CreatedAt = s.tick("tickets")
	t.UpdatedAt = t.CreatedAt
	s.data.tickets[t.ID] = t
	return t, nil
}

func (r *ticketRepo) Get(_ context.Context, id uint) (model.Ticket, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.data.tickets[id]
	if !ok {
		return model.Ticket{}, service.ErrNotFound
	}
	return t, nil
}

var priorityRank = map[string]int{model.PriorityUrgent: 0, model.PriorityHigh: 1, model.PriorityMedium: 2, model.PriorityLow: 3}

// List mirrors the SQL: filters, then queue or newest-first order, then paging.
func (r *ticketRepo) List(_ context.Context, f service.TicketFilter) ([]model.Ticket, int64, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Ticket
	for _, t := range s.data.tickets {
		switch {
		case f.CustomerID != 0 && t.CustomerID != f.CustomerID,
			f.AssigneeID != 0 && (t.AssigneeID == nil || *t.AssigneeID != f.AssigneeID),
			f.Status != "" && t.Status != f.Status,
			f.Priority != "" && t.Priority != f.Priority,
			f.Category != "" && t.Category != f.Category:
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if f.Queue {
			if priorityRank[a.Priority] != priorityRank[b.Priority] {
				return priorityRank[a.Priority] < priorityRank[b.Priority]
			}
			return a.ID < b.ID
		}
		return a.ID > b.ID
	})
	total := int64(len(out))
	start := min((f.Page-1)*f.Limit, len(out))
	end := min(start+f.Limit, len(out))
	return out[start:end], total, nil
}

func (r *ticketRepo) Update(_ context.Context, t model.Ticket) (model.Ticket, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.data.tickets[t.ID]
	if !ok {
		return model.Ticket{}, service.ErrNotFound
	}
	t.CustomerID, t.Subject, t.CreatedAt = old.CustomerID, old.Subject, old.CreatedAt
	s.data.clock = s.data.clock.Add(time.Second)
	t.UpdatedAt = s.data.clock
	s.data.tickets[t.ID] = t
	return t, nil
}

func (r *ticketRepo) AddMessage(_ context.Context, m model.Message) (model.Message, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.FailNextMessage; err != nil {
		s.FailNextMessage = nil
		return model.Message{}, err
	}
	if _, ok := s.data.tickets[m.TicketID]; !ok {
		return model.Message{}, service.ErrNotFound
	}
	m.ID, m.CreatedAt = s.tick("messages")
	s.data.messages[m.ID] = m
	return m, nil
}

func (r *ticketRepo) Messages(_ context.Context, ticketID uint, includeInternal bool) ([]model.Message, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []model.Message
	for _, id := range slices.Sorted(maps.Keys(s.data.messages)) {
		m := s.data.messages[id]
		if m.TicketID == ticketID && (includeInternal || !m.Internal) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *ticketRepo) NeedingTriage(_ context.Context) ([]uint, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []uint
	for _, id := range slices.Sorted(maps.Keys(s.data.tickets)) {
		if st := s.data.tickets[id].TriageStatus; st == model.TriagePending || st == model.TriageRunning {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (r *ticketRepo) SetTriageStatus(_ context.Context, id uint, status, errMsg string) error {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.data.tickets[id]
	if !ok {
		return service.ErrNotFound
	}
	t.TriageStatus, t.TriageError = status, errMsg
	s.data.tickets[id] = t
	return nil
}

type draftRepo Store

func (r *draftRepo) s() *Store { return (*Store)(r) }

func (r *draftRepo) Create(_ context.Context, d model.AIDraft) (model.AIDraft, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data.tickets[d.TicketID]; !ok {
		return model.AIDraft{}, service.ErrNotFound
	}
	d.ID, d.CreatedAt = s.tick("drafts")
	s.data.drafts[d.ID] = d
	return d, nil
}

func (r *draftRepo) Latest(_ context.Context, ticketID uint) (model.AIDraft, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	var best model.AIDraft
	for _, d := range s.data.drafts {
		if d.TicketID == ticketID && d.ID > best.ID {
			best = d
		}
	}
	if best.ID == 0 {
		return model.AIDraft{}, service.ErrNotFound
	}
	return best, nil
}

func (r *draftRepo) Update(_ context.Context, d model.AIDraft) (model.AIDraft, error) {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.data.drafts[d.ID]
	if !ok {
		return model.AIDraft{}, service.ErrNotFound
	}
	old.Reply, old.Status, old.Edited, old.RejectReason = d.Reply, d.Status, d.Edited, d.RejectReason
	old.ReviewedBy, old.ReviewedAt = d.ReviewedBy, d.ReviewedAt
	s.data.drafts[d.ID] = old
	return old, nil
}

func (r *draftRepo) SupersedePending(_ context.Context, ticketID uint) error {
	s := r.s()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, d := range s.data.drafts {
		if d.TicketID == ticketID && d.Status == model.DraftPending {
			d.Status = model.DraftSuperseded
			s.data.drafts[id] = d
		}
	}
	return nil
}

// Stats mirrors the SQL dashboard queries.
func (s *Store) Stats(_ context.Context) (service.Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := service.Stats{TicketsByStatus: map[string]int64{}, DraftsByStatus: map[string]int64{}}
	var total time.Duration
	var answered int64
	for _, t := range s.data.tickets {
		out.TicketsByStatus[t.Status]++
		if t.TriageStatus == model.TriageFailed {
			out.TriageFailed++
		}
		if t.FirstResponseAt != nil {
			total += t.FirstResponseAt.Sub(t.CreatedAt)
			answered++
		}
	}
	if answered > 0 {
		avg := total / time.Duration(answered)
		out.AvgFirstResponse = &avg
	}
	for _, d := range s.data.drafts {
		out.DraftsByStatus[d.Status]++
	}
	if reviewed := out.DraftsByStatus[model.DraftApproved] + out.DraftsByStatus[model.DraftRejected]; reviewed > 0 {
		rate := float64(out.DraftsByStatus[model.DraftApproved]) / float64(reviewed)
		out.DraftApprovalRate = &rate
	}
	return out, nil
}
