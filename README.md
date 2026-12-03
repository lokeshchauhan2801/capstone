# helpdesk-ai

A help-desk API in Go (Gin, GORM, PostgreSQL) with a background AI triage
agent whose drafts staff approve. Built as the Auriga Go capstone, one
milestone per branch.

## Status

- [x] Milestone 1 — foundation and accounts
- [x] Milestone 2 — tickets and conversation
- [x] Milestone 3 — knowledge base and the triage agent
- [x] Milestone 4 — background triage and review
- [ ] Milestone 5 — production finish and submission

## Run locally

Requirements: Go 1.26+, PostgreSQL 16.

```bash
docker run --name helpdesk-db -e POSTGRES_USER=helpdesk -e POSTGRES_PASSWORD=helpdesk \
  -e POSTGRES_DB=helpdesk -p 5432:5432 -d postgres:16
cp .env.example .env      # then edit secrets
go run ./cmd/api          # applies migrations/, creates the seed admin, listens on :8080
```

## Roles

| Role | Can |
|---|---|
| `customer` | register, raise and follow their own tickets |
| `staff` | work the ticket queue, review AI drafts, read the knowledge base |
| `admin` | everything staff can, plus manage users, roles and KB articles |

Registration always creates a **customer**. Only an admin can change a role
(`PATCH /api/v1/admin/users/:id/role`), and an admin cannot change their own
role. The seed admin comes from `ADMIN_EMAIL` / `ADMIN_PASSWORD` and is created
(or promoted) at startup.

## Endpoints (so far)

| Method | Path | Who | Does |
|---|---|---|---|
| `POST` | `/api/v1/auth/register` | public | create a customer account |
| `POST` | `/api/v1/auth/login` | public | access + refresh tokens (5/min per IP) |
| `POST` | `/api/v1/auth/refresh` | public | rotate tokens |
| `POST` | `/api/v1/auth/logout` | public | revoke a refresh token |
| `GET` | `/api/v1/auth/me` | logged in | current user |
| `POST` | `/api/v1/tickets` | customer | raise a ticket (`subject`, `body`) → `201` |
| `GET` | `/api/v1/tickets` | logged in | customers: own tickets, newest first; staff: the queue, urgent first then oldest. Filters `status`, `priority`, `category`, `assignee=me`, `page`, `limit` (max 100) |
| `GET` | `/api/v1/tickets/:id` | owner or staff | ticket with messages; internal notes hidden from customers |
| `POST` | `/api/v1/tickets/:id/messages` | owner or staff | reply; staff may send `"internal": true` |
| `PATCH` | `/api/v1/tickets/:id` | staff | `status`, `priority`, `category`, `assignee_id` (0 unassigns) |
| `GET` | `/api/v1/tickets/:id/ai-draft` | staff | latest AI draft |
| `POST` | `/api/v1/tickets/:id/ai-draft/approve` | staff | optional `{"reply": "edited"}`; posts it as the staff member, applies category and priority, sets `waiting_customer` |
| `POST` | `/api/v1/tickets/:id/ai-draft/reject` | staff | mark rejected; optional `{"reason": "..."}` |
| `POST` | `/api/v1/tickets/:id/triage` | staff | re-run triage (e.g. after a failure) → `202` |
| `GET` | `/api/v1/kb` | staff | list articles, or full-text search with `?q=` |
| `GET` | `/api/v1/kb/:id` | staff | one article |
| `POST`, `PUT`, `DELETE` | `/api/v1/kb`, `/api/v1/kb/:id` | admin | write articles |
| `GET` | `/api/v1/admin/users` | admin | list users |
| `PATCH` | `/api/v1/admin/users/:id/role` | admin | change role |
| `GET` | `/api/v1/admin/stats` | admin | tickets by status, average first-response time, draft approval rate, failed triages |
| `GET` | `/healthz`, `/readyz` | public | health checks |

## Tickets

- **Statuses:** `open` → `in_progress` → `waiting_customer` → `resolved` →
  `closed`. Staff may move between them as below; `closed` is final.

  | From | Staff may set |
  |---|---|
  | `open` | `in_progress`, `waiting_customer`, `resolved`, `closed` |
  | `in_progress` | `open`, `waiting_customer`, `resolved`, `closed` |
  | `waiting_customer` | `open`, `in_progress`, `resolved`, `closed` |
  | `resolved` | `open`, `closed` |
  | `closed` | — |

- **Replies change the status:** a public staff reply sets `waiting_customer`
  (and `first_response_at` the first time); a customer reply to a
  `waiting_customer` or `resolved` ticket reopens it (`open`); internal notes
  never change it; a `closed` ticket takes no replies (`409`).
- **Privacy:** customers only ever see their own tickets. Another customer's
  ticket returns `404`, exactly like a missing ID, so IDs leak nothing.
  Internal notes and triage fields are never sent to customers.
- **Priorities:** `urgent`, `high`, `medium` (default), `low`.
  **Categories:** `billing`, `technical`, `account`, `general` (default).

## Knowledge base

`kb_articles.search` is a generated `tsvector` (title weighted above body)
with a GIN index. `?q=` uses `websearch_to_tsquery`, so it understands words,
`"phrases"` and `-exclusions`, matches word stems (`reset` finds
"Resetting"), and is always a bound parameter.

## Triage agent

`internal/ai` is a small client for any OpenAI-compatible chat API (Ollama by
default) plus an agent loop; `internal/triage` gives the agent two tools:

| Tool | Does |
|---|---|
| `search_kb(query)` | read-only KB search, top 3 articles with excerpts |
| `submit_draft(category, priority, reply, summary)` | stores the proposal; invalid values are sent back to the model to fix |

The loop stops when `submit_draft` succeeds, fails with `ErrNoDraft` if the
model answers in text instead, and stops at `TRIAGE_MAX_STEPS` model calls
(`ErrTooManySteps`) so a runaway model cannot loop forever.

**Prompt injection:** the ticket is placed inside `<ticket>` tags (tags in
customer text are neutralised) and the system prompt says it is data, not
instructions. Internal notes are never sent to the model. Even if a ticket
steers the model, it can only search the KB and propose a draft: it has no
tool that sends a message or changes a ticket, and a staff member approves
every draft.

Try it on one real ticket with Ollama:

```bash
ollama pull llama3.1:8b
go run ./cmd/triage -ticket 1     # prints the draft as JSON; saves nothing
```

### Background triage and review

```
POST /tickets ──► ticket + first message saved (one transaction), triage_status = pending
     │            response 201 at once
     └─► pool.Enqueue(id) ──► worker: running → agent (search_kb … submit_draft)
                                   ├─ ok:   AIDraft (pending) saved, older pending drafts superseded, triage done
                                   └─ fail: triage failed + reason (visible to staff; re-run with POST /triage)
staff: GET ai-draft ──► approve (one transaction: message as staff + category/priority + waiting_customer
                                 + draft approved) or reject
```

- **The agent never replies on its own.** Workers only save drafts and set
  `triage_status`; they never add messages or change status, priority or
  category. The only path from a draft to the customer is
  `DraftService.Approve`, behind `RequireRole(staff, admin)`.
- **No lost tickets.** The database is the source of truth: a ticket stays
  `pending` until a worker finishes it. On start-up, and every minute,
  `Resume` re-queues every `pending` ticket and any left `running` by a
  crash. A full queue only delays a ticket; it never drops it.
- **Shutdown:** the HTTP server stops first, then the pool waits up to
  10 seconds for running triages.

The agent tests use a scripted fake LLM (`internal/ai/aitest`) and the client
tests an `httptest` server, so they are fast, offline and deterministic.

## Tests

```bash
go test ./...          # unit + HTTP tests; DB tests run when TEST_DATABASE_URL is set
go test -short ./...   # skip the PostgreSQL integration tests
```
