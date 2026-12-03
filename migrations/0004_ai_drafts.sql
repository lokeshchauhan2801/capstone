-- AI drafts that staff approve or reject (Milestone 4).
CREATE TABLE ai_drafts (
    id            BIGSERIAL PRIMARY KEY,
    ticket_id     BIGINT       NOT NULL REFERENCES tickets (id) ON DELETE CASCADE,
    category      VARCHAR(20)  NOT NULL,
    priority      VARCHAR(10)  NOT NULL,
    reply         TEXT         NOT NULL,
    summary       TEXT         NOT NULL DEFAULT '',
    model         VARCHAR(100) NOT NULL DEFAULT '',
    steps         INT          NOT NULL DEFAULT 0,
    status        VARCHAR(20)  NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'rejected', 'superseded')),
    edited        BOOLEAN      NOT NULL DEFAULT FALSE,
    reject_reason TEXT         NOT NULL DEFAULT '',
    reviewed_by   BIGINT       REFERENCES users (id),
    reviewed_at   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
);
CREATE INDEX idx_ai_drafts_ticket ON ai_drafts (ticket_id, id DESC);
CREATE INDEX idx_ai_drafts_status ON ai_drafts (status);
