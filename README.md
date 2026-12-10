# helpdesk-ai

A help-desk API in Go with a background **AI triage agent**. Customers raise
tickets; an agent reads each one, searches the knowledge base and drafts a
category, priority and reply; **a staff member approves or rejects every
draft** before anything reaches the customer.

Gin · GORM · PostgreSQL (full-text search) · any OpenAI-compatible LLM
(Ollama by default) · zap · Docker Compose. Built as the Auriga Go capstone,
one milestone per branch (`milestone-1` … `milestone-5`).

## Quick start (Docker)

```bash
git clone https://github.com/lokeshchauhan2801/capstone.git && cd capstone
docker compose up --build
```

This starts PostgreSQL, Ollama, pulls `llama3.1:8b` once (about 5 GB, so the
first start takes a while), applies the migrations, creates the admin and
serves the API on <http://localhost:8080>. No `.env` is needed for a local
demo; copy `.env.example` to `.env` to change anything.

Load demo data (users, knowledge-base articles and four tickets for the
agent), in a second terminal:

```bash
docker compose run --rm --entrypoint /app/seed api
```

Within a minute the API's triage pool drafts replies for the four tickets.
Then try the flow with curl (or import the Postman collection, below):

```bash
B=http://localhost:8080/api/v1
STAFF=$(curl -s $B/auth/login -d '{"email":"staff@example.com","password":"password123"}' | jq -r .access_token)
curl -s "$B/tickets?status=open" -H "Authorization: Bearer $STAFF" | jq   # the queue, urgent first
curl -s $B/tickets/1/ai-draft -H "Authorization: Bearer $STAFF" | jq     # the agent's draft
curl -s -X POST $B/tickets/1/ai-draft/approve -H "Authorization: Bearer $STAFF" | jq
```

### Demo accounts

| Email | Password | Role |
|---|---|---|
| `admin@example.com` | `admin-password` (`ADMIN_PASSWORD`) | admin |
| `staff@example.com` | `password123` | staff |
| `alice@example.com`, `bob@example.com` | `password123` | customer |

Change `ADMIN_PASSWORD` and `JWT_SECRET` in `.env` for anything beyond a
local demo.

## Run without Docker

Requirements: Go 1.26+, PostgreSQL 16, Ollama (or another OpenAI-compatible API).

```bash
docker compose up -d postgres     # or your own PostgreSQL
ollama pull llama3.1:8b
cp .env.example .env              # then edit secrets
go run ./cmd/seed                 # migrations + demo data
go run ./cmd/api                  # http://localhost:8080
go run ./cmd/triage -ticket 1     # triage one ticket and print the draft (saves nothing)
```

## Configuration

All settings are environment variables (or `.env`), read once into a typed
`Config`. Startup fails with a clear message if one is missing or invalid.

| Variable | Default | Notes |
|---|---|---|
| `DATABASE_URL` | — (required) | PostgreSQL DSN |
| `JWT_SECRET` | — (required) | at least 32 characters |
| `CORS_ALLOWED_ORIGINS` | — (required) | exact origins, comma-separated; `*` is refused |
| `PORT` | `8080` | |
| `APP_ENV` | `development` | `production` = JSON logs, Gin release mode |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `TRUSTED_PROXIES` | none | proxies whose `X-Forwarded-For` is believed |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` | — | seed admin, created or promoted at startup |
| `LLM_BASE_URL` | `http://localhost:11434/v1` | OpenAI-compatible API (Compose uses `http://ollama:11434/v1`, or `DOCKER_LLM_BASE_URL`) |
| `LLM_API_KEY` | empty | not needed for Ollama |
| `LLM_MODEL` | `llama3.1:8b` | must support tool calling |
| `TRIAGE_WORKERS` | `2` | background workers |
| `TRIAGE_MAX_STEPS` | `6` | model calls per triage before giving up |
| `TRIAGE_TIMEOUT` | `90s` | per ticket |

## Architecture

```
cmd/api/main.go        config → DB + migrations → seed admin → LLM client → worker pool → router → server; shutdown: server, then pool
cmd/seed, cmd/triage   demo data; triage one ticket from the command line
internal/config        .env → typed Config with validation
internal/model         User, Ticket, Message, KBArticle, AIDraft, status rules
internal/repository    GORM queries (WithContext everywhere), full-text search, transactions
internal/service       business rules: who may do what, status changes, draft approval
internal/handler       Gin handlers, request/response DTOs, the router
internal/middleware    auth, roles, request ID, request logging, errors, recovery, CORS, rate limit, security headers
internal/ai            OpenAI-compatible chat client + agent loop (aitest: scripted fake LLM)
internal/triage        triage tools and prompt, worker pool
internal/fake          in-memory repositories for tests
migrations/            SQL migrations, embedded and applied at startup
```

Dependencies point one way: handler → service → repository interfaces
(declared in `service`), implemented by `repository` (GORM) and `fake` (tests).

## Roles

| Role | Can |
|---|---|
| `customer` | register, raise and follow their own tickets |
| `staff` | work the queue, add internal notes, review AI drafts, read the KB |
| `admin` | everything staff can, plus users, roles, KB writes and stats |

Registration always creates a **customer** (a `role` in the body is
ignored). Only an admin can change a role, and not their own.

## Endpoints

| Method | Path | Who | Does |
|---|---|---|---|
| `POST` | `/api/v1/auth/register` | public | create a customer account |
| `POST` | `/api/v1/auth/login` | public | access + refresh tokens (5 per minute per IP) |
| `POST` | `/api/v1/auth/refresh` | public | rotate tokens (the old refresh token stops working) |
| `POST` | `/api/v1/auth/logout` | public | revoke a refresh token |
| `GET` | `/api/v1/auth/me` | logged in | current user |
| `POST` | `/api/v1/tickets` | customer | raise a ticket → `201` at once, triage queued |
| `GET` | `/api/v1/tickets` | logged in | customers: own tickets, newest first. Staff: the queue, urgent first then oldest. Filters `status`, `priority`, `category`, `assignee=me`, `page`, `limit` (max 100) |
| `GET` | `/api/v1/tickets/:id` | owner or staff | ticket with messages (internal notes hidden from customers) |
| `POST` | `/api/v1/tickets/:id/messages` | owner or staff | reply; staff may send `"internal": true` |
| `PATCH` | `/api/v1/tickets/:id` | staff | `status`, `priority`, `category`, `assignee_id` (0 unassigns) |
| `GET` | `/api/v1/tickets/:id/ai-draft` | staff | latest AI draft |
| `POST` | `/api/v1/tickets/:id/ai-draft/approve` | staff | optional `{"reply": "edited"}`; posts it as the staff member, applies category and priority, sets `waiting_customer` |
| `POST` | `/api/v1/tickets/:id/ai-draft/reject` | staff | mark rejected; optional `{"reason": "..."}` |
| `POST` | `/api/v1/tickets/:id/triage` | staff | re-run triage (e.g. after a failure) → `202` |
| `GET` | `/api/v1/kb`, `/api/v1/kb/:id` | staff | list, full-text search (`?q=`), get |
| `POST`, `PUT`, `DELETE` | `/api/v1/kb`, `/api/v1/kb/:id` | admin | write articles |
| `GET` | `/api/v1/admin/users` | admin | list users |
| `PATCH` | `/api/v1/admin/users/:id/role` | admin | change role |
| `GET` | `/api/v1/admin/stats` | admin | tickets by status, average first-response time, draft approval rate, failed triages |
| `GET` | `/healthz`, `/readyz` | public | liveness; readiness (pings the database, `503` when down) |

Every error has one shape, from one middleware:

```json
{ "code": "validation_failed", "message": "one or more fields are invalid", "details": { "title": "is required" } }
```

`400` invalid input · `401` not logged in · `403` wrong role · `404` not found
(including other customers' tickets) · `409` conflicts (closed ticket,
invalid status change, draft already reviewed, email taken) · `429` rate
limited · `500` never shows internal details.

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

## Production defaults

- **Input:** request DTOs with binding tags; business rules in services.
- **Auth:** bcrypt (cost 12) passwords; HS256 access tokens (15 min, algorithm
  pinned when parsing); refresh tokens stored as SHA-256 hashes, rotated on
  every use, revoked on logout.
- **HTTP:** CORS from config (credentials allowed, no `*`); rate limits
  (100/min per IP, 5/min on login); `nosniff`, `X-Frame-Options`, CSP, HSTS,
  `no-store` headers; panics become the standard `500`.
- **SQL:** only bound parameters; `ORDER BY` choices are fixed strings.
- **Logs:** zap (JSON in production), one line per request with
  `request_id`, method, path, status, latency and user ID; `X-Request-ID` on
  every response. Headers and bodies are never logged.
- **Shutdown:** `SIGINT`/`SIGTERM` → stop the HTTP server (running requests
  finish, up to 10 s) → stop the triage pool (running triages finish; queued
  tickets stay `pending` for the next start).
- `govulncheck ./...`: no vulnerabilities found (Go toolchain pinned to 1.26.11).

## Tests

```bash
go test ./...                       # everything; DB tests need TEST_DATABASE_URL
go test -short ./...                # skip the PostgreSQL integration tests
go test -race -cover ./...          # race detector needs cgo (gcc)
go test -coverprofile=cover.out ./... && go tool cover -func=cover.out | tail -1
```

| Layer | How |
|---|---|
| services | table-driven tests on in-memory fakes (`internal/fake`, with transaction rollback) |
| HTTP | `httptest` against the real router and middleware, success and failure cases for every endpoint, plus the full ticket → draft → approve flow with a real worker pool |
| agent | scripted fake LLM: happy path, bad category corrected, missing draft, runaway loop; client against an `httptest` server |
| worker pool | resume after restart, no duplicates, full queue, stop waits for running work |
| repositories | SQL checks without a database (GORM dry run: ranking, WHERE clauses, queue order) plus integration tests against real PostgreSQL: migrations, full-text search and GIN index, transactions, `DELETE … RETURNING` |

Integration tests run when `TEST_DATABASE_URL` is set (e.g.
`postgres://helpdesk:helpdesk@localhost:5432/helpdesk?sslmode=disable` with
`docker compose up -d postgres`) and are skipped with `-short`.

## Postman

Import `postman/helpdesk-ai.postman_collection.json`, run the seed, then run
the folders in order: **Auth** logs in the demo users and stores their
tokens for the other requests. Every request checks its status code.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `llm status 404: model "llama3.1:8b" not found` | `docker compose exec ollama ollama pull llama3.1:8b` (or `ollama pull llama3.1:8b`) |
| `connection refused` to `127.0.0.1:11434` inside Docker | Compose must use `http://ollama:11434/v1` (the default); for a hosted API set `DOCKER_LLM_BASE_URL` |
| the agent answers in text and never calls tools | use a tool-capable model such as `llama3.1:8b` |
| triage failed: `agent stopped: too many steps` | the model kept searching; staff can re-run it (`POST /tickets/:id/triage`) |
| hosted API returns `401` | set `LLM_API_KEY` in `.env` |
| `config: DATABASE_URL is required` | copy `.env.example` to `.env` |
