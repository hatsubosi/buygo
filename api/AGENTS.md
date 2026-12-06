# api — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Go backend of BuyGo: Go 1.25, ConnectRPC, Clean Architecture, PostgreSQL 18 +
GORM, protobuf via buf. Repo-wide rules and the starting point are in
`../AGENTS.md`; the frontend is `../web/`. Commands below run from `api/`.

## Commands

- Build: `go build -buildvcs=false ./...`
- Tests: `go test ./...` · with coverage: `go test -race -coverprofile=coverage.out ./...`
- Coverage gate: `scripts/check-coverage.sh`
- Migrations: `go run ./cmd/migrate up|down|status` (reads the server's `DB_*`
  variables; `DB_PASSWORD` must be set). New ones go in `migrations/` as
  `NNNNN_name.sql`; never edit a committed one. The server does not migrate.
- Auth-policy codegen: `go generate ./internal/adapter/interceptor/` (runs
  `scripts/gen_auth_policy.go`; writes `auth_policy_generated.go`).
- Local database: `docker compose up -d db` (Postgres 18 on :5432), stop with
  `docker compose down`. The `api` and `web` services in `docker-compose.yml`
  still point at the old layout; start only `db` until they are fixed. If `up`
  fails because a container named `buygo-db` already exists (left by the old
  repo), stop and ask the developer; do not remove it yourself.
- Proto codegen does NOT run here: it runs from the repo root, see
  `../.agents/skills/proto-change/SKILL.md`. Go plugins are version-locked by
  the `tool` block in `go.mod`.

## Conventions

- `internal/domain/` is pure Go: no imports of GORM, ConnectRPC or any external
  service. Check imports before adding code there.
- Never hand-edit `gen/`, `docs/api.md` or `*_generated.go`; change the proto
  and regenerate.
- Handlers live in `internal/adapter/handler/`, each with a compile-time
  assertion `var _ buygov1connect.XServiceHandler = (*XHandler)(nil)`; a new RPC
  breaks the build until the handler implements it.
- Write the test first, with names from `../wayfinder/impl/domain-rules.md`.
  Time comes from `internal/testutil/clock`, data from `internal/testutil/fixtures`
  (both created in work item 0-9).
- Money and exchange rates never pass through floating point.
- Searching: exclude `coverage*.out` and other `*.out` files.
