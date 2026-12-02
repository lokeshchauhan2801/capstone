package model

import "time"

// KBArticle is a knowledge-base article. The search column (a generated
// tsvector with a GIN index) lives only in the database.
type KBArticle struct {
	ID        uint `gorm:"primaryKey"`
	Title     string
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (KBArticle) TableName() string { return "kb_articles" }
