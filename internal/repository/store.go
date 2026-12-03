package repository

import (
	"context"

	"github.com/lokeshchauhan2801/capstone/internal/service"
	"gorm.io/gorm"
)

// Store implements service.Store on one *gorm.DB, which is either the pool
// or an open transaction.
type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db}
}

func (s *Store) Tickets() service.TicketRepository { return &TicketRepository{db: s.db} }
func (s *Store) Drafts() service.DraftRepository   { return &DraftRepository{db: s.db} }

func (s *Store) Stats(ctx context.Context) (service.Stats, error) { return stats(ctx, s.db) }

// Transaction runs fn in a database transaction. Repositories taken from
// the tx Store use that transaction; any error rolls everything back.
func (s *Store) Transaction(ctx context.Context, fn func(tx service.Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&Store{db: tx})
	})
}
