# helpdesk-ai

A help-desk API in Go (Gin, GORM, PostgreSQL) with a background AI triage
agent whose drafts staff approve. Built as the Auriga Go capstone, one
milestone per branch.

## Status

- [x] Milestone 1 — foundation and accounts
- [ ] Milestone 2 — tickets and conversation
- [ ] Milestone 3 — knowledge base and the triage agent
- [ ] Milestone 4 — background triage and review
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
| `GET` | `/api/v1/admin/users` | admin | list users |
| `PATCH` | `/api/v1/admin/users/:id/role` | admin | change role |
| `GET` | `/healthz`, `/readyz` | public | health checks |

## Tests

```bash
go test ./...          # unit + HTTP tests; DB tests run when TEST_DATABASE_URL is set
go test -short ./...   # skip the PostgreSQL integration tests
```
