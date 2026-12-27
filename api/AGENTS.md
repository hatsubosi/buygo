# api — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Go backend of BuyGo: Go 1.27, ConnectRPC, Clean Architecture, PostgreSQL 19 +
GORM, protobuf via buf. Repo-wide rules and the starting point are in
`../AGENTS.md`; the frontend is `../web/`. Commands below run from `api/`.

## Commands

- Build: `go build -buildvcs=false ./...` · CI's scans: `go run github.com/securego/gosec/v2/cmd/gosec@latest -exclude-dir=gen -conf .gosec.json ./...` and `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` (an installed binary of either, built with a Go older than `go.mod`'s, fails on this module)
- Tests: `go test ./...` · coverage as CI: `go test -race -timeout 60m -coverprofile=coverage.out $(go list ./... | grep -v -e /gen/ -e '/scripts$')`
  Each package starts its own PostgreSQL container. When one fails within seconds on `pgtest: cannot start`
  (reaper `unexpected container status "created"`, or a Docker timeout), it is Docker, not the test: add `-p 4`.
- Coverage gate, on that `coverage.out`: `scripts/check-coverage.sh 70`. A package's coverage counts only its own
  tests: code exercised from another package's tests still reads 0%, so test a service
  in `internal/service/` even when handler tests already cover it.
- Migrations: `go run ./cmd/migrate up|down|status` (reads the server's `DB_*`
  variables; `DB_PASSWORD` must be set). New ones go in `migrations/` as
  `NNNNN_name.sql`, the next number after the highest one there (`00013_baseline.sql`
  is the whole launch schema; its `down` is refused); never edit a committed one, and update
  `../docs/schema.sql` with it. The server does not migrate.
- First sysadmin: `go run ./cmd/admin promote <user ID>` (same `DB_*` variables; there is
  no HTTP route for this, AU-10).
- Settings: `go run ./cmd/admin check-config` validates the environment the way the
  server does at start-up (`cmd/internal/settings`, one function for both), lists every
  fault and starts nothing. A new setting is read and validated there, never in `main.go`.
- Auth-policy codegen: `go generate ./internal/adapter/interceptor/` (runs
  `scripts/gen_auth_policy.go`; writes `auth_policy_generated.go`).
- Local database and full stack: `../deploy/` (see `../deploy/README.md`).
  `docker compose -f ../deploy/docker-compose.yml up -d db` gives Postgres 19
  on 127.0.0.1:5432 for `go run`; `up --build -d` runs db, storage, storage-init,
  migrate, API and the Caddy proxy (on :8000). Seed: `docker compose -f ../deploy/docker-compose.yml run --rm api seed`.
- Proto codegen does NOT run here: it runs from the repo root, see
  `../.agents/skills/proto-change/SKILL.md`. Go plugins are version-locked by
  the `tool` block in `go.mod`.

## Conventions

- `internal/domain/` is pure Go: no imports of GORM, ConnectRPC or any external
  service. Check imports before adding code there.
- Never hand-edit `gen/`, `../docs/api/api.md` or `*_generated.go`; change the proto
  and regenerate.
- Handlers live in `internal/adapter/handler/`, each with a compile-time
  assertion `var _ buygov1connect.XServiceHandler = (*XHandler)(nil)`; a new RPC
  breaks the build until the handler implements it.
- Write the test first, with names from `../docs/domain-rules.md`.
  Time comes from `internal/testutil/clock`, data from `internal/testutil/fixtures`.
- The API can run as several instances, so nothing a request needs may live only in the
  process. Counts that do (upload quota, rate limiter) are in `internal/adapter/memory`
  behind an interface their user declares; see `../deploy/README.md`「API 開多份」.
- Image storage in tests is `internal/testutil/s3test` (the compose SeaweedFS image,
  one container per package, a bucket per `s3test.New`); with pgtest in the same package:
  `func TestMain(m *testing.M) { os.Exit(s3test.Wrap(func() int { return pgtest.Run(m) })) }`.
- Every `id` / `*_id` column is `uuid`. Tests name rows with `fixtures.ID("creator-1")`
  (a fixed uuid per name; `fixtures.User` takes the name); the postgres and model
  packages, which fixtures imports, use `testutil/testid.ID` instead. Handlers reject
  a non-uuid ID from a request with `checkID` (NotFound) before calling the service.
- Money and exchange rates never pass through floating point.
- A fake clock stands still, so rows created back to back share `created_at` and a list
  ordered by `created_at, id` falls to random uuids: advance the clock between creates
  before asserting order. Never let state-changing calls run in Go map order.
- A foreign key is a lock: an INSERT takes `FOR KEY SHARE` on every row it references. A table written
  under an order's lock must not also reference `group_buys` (layer 1 after layer 4: it deadlocked with the
  90-day clearing, 2026-12-22); give a row one owner, as `tracking_numbers` has.
- Searching: exclude `coverage*.out` and other `*.out` files.
- GORM `Raw(sql, map[string]any{...})` fails with "expected 0 arguments, got 1" when
  the SQL names no `@arg` (e.g. a count query without placeholders): pass the map only
  to SQL that uses it.
