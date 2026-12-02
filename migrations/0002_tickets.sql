-- Tickets and their conversation (Milestone 2).
CREATE TABLE tickets (
    id                BIGSERIAL PRIMARY KEY,
    customer_id       BIGINT       NOT NULL REFERENCES users (id),
    subject           VARCHAR(200) NOT NULL,
    status            VARCHAR(30)  NOT NULL DEFAULT 'open'
                      CHECK (status IN ('open', 'in_progress', 'waiting_customer', 'resolved', 'closed')),
    priority          VARCHAR(10)  NOT NULL DEFAULT 'medium'
                      CHECK (priority IN ('low', 'medium', 'high', 'urgent')),
    category          VARCHAR(20)  NOT NULL DEFAULT 'general'
                      CHECK (category IN ('billing', 'technical', 'account', 'general')),
    assignee_id       BIGINT       REFERENCES users (id),
    triage_status     VARCHAR(20)  NOT NULL DEFAULT 'pending'
                      CHECK (triage_status IN ('pending', 'running', 'done', 'failed')),
    triage_error      TEXT         NOT NULL DEFAULT '',
    first_response_at TIMESTAMPTZ,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT now()
);
CREATE INDEX idx_tickets_customer ON tickets (customer_id, created_at DESC);
CREATE INDEX idx_tickets_queue ON tickets (status, priority, created_at);
CREATE INDEX idx_tickets_assignee ON tickets (assignee_id);
CREATE INDEX idx_tickets_triage ON tickets (triage_status);

CREATE TABLE messages (
    id         BIGSERIAL PRIMARY KEY,
    ticket_id  BIGINT      NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    author_id  BIGINT      NOT NULL REFERENCES users (id),
    body       TEXT        NOT NULL,
    internal   BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_messages_ticket ON messages (ticket_id, created_at);
