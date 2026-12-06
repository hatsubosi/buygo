# buygo-api — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Go backend of BuyGo (group-buying & event registration): Go 1.25, ConnectRPC
(gRPC-compatible), Clean Architecture, PostgreSQL 18 + GORM, Firebase Auth + JWT,
protobuf via buf. The Angular frontend lives in the sibling repo `../buygo-web/`.

## Commands

- Tests: `go test ./...` · with coverage: `go test -race -coverprofile=coverage.out ./...`
- Coverage gate: `scripts/check-coverage.sh`
- Local DB stack: `docker-compose up`
- Codegen (run from the repo root): `buf lint && buf generate` — regenerates Go
  in `gen/` AND TypeScript in `../web/src/app/core/api/gen/`. Plugins are local and
  version-locked: Go ones by the `tool` block in `go.mod`, TypeScript ones by
  `../web/package-lock.json` (`npm ci` in `web/` first). Drift check:
  `scripts/check-generated.sh` (root).

## Project rules

- `internal/domain/` is pure Go: it must not import outer layers (GORM,
  ConnectRPC, Firebase). Check imports before adding code there.
- `.proto` files under `../proto/buygo/v1/` are the API source of truth. Any API change
  follows `.agents/skills/proto-change/SKILL.md` — read it before touching a
  `.proto`. Never hand-edit generated code (`gen/`).
- Commits: conventional commits with scope — `feat(api): ...`, `chore(go): ...`,
  `fix(api): ...` (match `git log`).
- Searching: exclude `coverage*.out` and other `*.out` files.
