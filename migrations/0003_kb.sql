-- Knowledge-base articles with full-text search (Milestone 3).
CREATE TABLE kb_articles (
    id         BIGSERIAL PRIMARY KEY,
    title      VARCHAR(200) NOT NULL,
    body       TEXT         NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT now(),
    -- Kept up to date by PostgreSQL; title words weigh more than body words.
    search     TSVECTOR GENERATED ALWAYS AS (
                   setweight(to_tsvector('english', title), 'A') ||
                   setweight(to_tsvector('english', body), 'B')
               ) STORED
);
CREATE INDEX idx_kb_articles_search ON kb_articles USING GIN (search);
