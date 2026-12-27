# BuyGo — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Group-buying & event-registration platform, one monorepo. New here: [README.md](README.md),
then [docs/architecture.md](docs/architecture.md).

## Folder map

- `api/` — Go backend (ConnectRPC, Clean Architecture, PostgreSQL + GORM). See `api/AGENTS.md`.
- `web/` — Angular frontend (ConnectRPC TS client, Vitest). See `web/AGENTS.md`.
- `proto/buygo/v1/` — the API contract; the only hand-written source of the API.
- `deploy/` — PostgreSQL, API, Caddy and image storage (optional in production), twice: compose
  for local use and CI, `quadlet/` (rootless Podman) for production. A change to one needs the other: table in `deploy/README.md`.
  No Podman on your machine is no reason to leave a unit or script untried: `deploy/rehearsal/up.sh` runs them on AlmaLinux in Docker.
- `scripts/` — repo-wide scripts (`check-generated.sh`, `check-breaking.sh`,
  `install-git-hooks.sh`, `git-hooks/`).
- `docs/` — with `proto/`, the authority for behaviour (Traditional Chinese except
  `architecture.md`): `domain-rules.md` (every rule: code, text, test name), `algorithms.md`
  (lock order, pricing, allocation, login), `frontend.md` (tokens, folders, routes),
  `decisions.md` (product decisions), `schema.sql` (final tables; `schema-check.sh` checks it),
  `api/api.md` (generated). A change of rule changes its doc in the same commit.
- `GLOSSARY.md` — the vocabulary for every user-facing word.
- `buf.yaml`, `buf.gen.yaml`, `buf.gen.doc.yaml` — codegen config, run from the root.

## Hard rules

- Proto changes are compatible only (no rename, renumber or RPC removal); follow
  `.agents/skills/proto-change/SKILL.md`; `GIT=/usr/bin/git scripts/check-breaking.sh` runs in CI too.
- Committed migrations are never edited. A new one takes the next number, keeps data
  (never wipes a table) and updates `docs/schema.sql`.
- Generated code (`api/gen/`, `docs/api/api.md`,
  `api/internal/adapter/interceptor/auth_policy_generated.go`,
  `web/src/app/core/api/gen/`) is never hand-edited; regenerate it. `GIT=/usr/bin/git
  scripts/check-generated.sh` regenerates everything and fails on drift from the git index.
- `api/internal/domain` imports no GORM, ConnectRPC or external service package.
- No floats for money or exchange rates.
- No secrets in code, tests, docs or commits; settings come from environment variables.
- Every user-facing word follows `GLOSSARY.md`.
- Never disable, loosen or delete a test to get green.
- Every management RPC checks AZ-01 (the IDs in the request belong to what the caller
  manages) and has a test for it.
- Frontend: no `[innerHTML]`, no `bypassSecurityTrust*`; user text renders as plain text.
- Backend rules are test-first, with test names from `docs/domain-rules.md`.
- Every backend write follows the lock order at the top of `docs/algorithms.md`.
- Agents never create accounts, pay, request keys, push or deploy on the maintainer's behalf.
- When docs contradict each other or a rule is missing, and the choice changes amounts
  or permissions, stop and ask. Naming, folders and wording: follow the neighbouring code.

## Working here

- Pre-commit hook (format and lint of staged files only: gofmt + go vet, prettier +
  eslint, buf lint): enable once per clone with `GIT=/usr/bin/git scripts/install-git-hooks.sh`.
  Don't bypass it with `--no-verify`. Prettier is for `web/` only: on `docs/*.md` it re-pads whole tables.
- One logical change per commit, with the backend, frontend, tests and generated code it
  needs; every commit passes `go build`, `go test ./...` and `npm run build`.
  Format `area: imperative summary`, body says what and why.
- Machine quirks: `-buildvcs=false` for `go build`/`vet`/`test` in git worktrees and sandboxes;
  macOS has no `timeout`; in zsh quote globs (`--include='*.go'`): an unquoted one fails
  before the command runs and looks like "no results".
- Searching from the root: exclude `node_modules/`, `dist/`, `coverage/`, `*.out`.
- Replies to the maintainer are in Traditional Chinese.

## Claude Code only

`CLAUDE.md` files (here, `api/`, `web/`) are symlinks to the sibling `AGENTS.md`: older
Claude Code versions don't read `AGENTS.md`, and an `@AGENTS.md` import would need approval
in subfolders. Edit `AGENTS.md`; never replace a symlink with a copy. Skills live only in
`.agents/skills/`; `.claude/skills/proto-change` is a symlink to it.
