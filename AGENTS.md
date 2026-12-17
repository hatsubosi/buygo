# BuyGo — Agent Instructions

> Shared by every coding agent (Claude Code, Codex, Gemini, Cursor, Copilot).
> `CLAUDE.md` is a symlink to this file — edit `AGENTS.md`.

Group-buying & event-registration platform, one git repo (monorepo).

**Start at [docs/wayfinder/impl/README.md](docs/wayfinder/impl/README.md)**. It is the
implementation handoff: how to do one work
item, the stage files, the report format, and when to stop and ask. Its sections
"一定要遵守的事" (hard rules) and "這台機器上" (machine quirks: `/usr/bin/git`,
`-buildvcs=false`, no `timeout`, zsh quoting) apply to every task here; read them
there instead of relying on a copy.

## Folder map

- `api/` — Go backend (ConnectRPC, Clean Architecture, PostgreSQL + GORM). See `api/AGENTS.md`.
- `web/` — Angular frontend (ConnectRPC TS client, Vitest). See `web/AGENTS.md`.
- `proto/buygo/v1/` — the API contract; the only hand-written source of the API.
- `deploy/` — the same three containers (PostgreSQL, API, Caddy) twice: compose for local use
  and CI, `quadlet/` (rootless Podman on AlmaLinux, with or without Cloudflare) for production, with its
  deploy/backup/restore scripts. A change to one needs the other: table in `deploy/README.md`.
- `scripts/` — repo-wide scripts (`check-generated.sh`, `check-breaking.sh`,
  `install-git-hooks.sh`, `git-hooks/`).
- `docs/wayfinder/` — planning and handoff docs: `impl/` (stages, rules, algorithms,
  target proto shapes), `spec/`, `tickets/`, `research/`, `design/`.
- `GLOSSARY.md` — the vocabulary for every user-facing word.
- `buf.yaml`, `buf.gen.yaml`, `buf.gen.doc.yaml` — codegen config, run from the root.
- `buygo-api/`, `buygo-web/` — old pre-merge folders; ignore them.

## Cross-frontend/backend rules

- API changes start in `proto/` and follow `.agents/skills/proto-change/SKILL.md`.
  One `buf generate` rewrites both `api/gen/` and `web/src/app/core/api/gen/`.
- Generated code (`api/gen/`, `docs/api/api.md`,
  `api/internal/adapter/interceptor/auth_policy_generated.go`,
  `web/src/app/core/api/gen/`) is never hand-edited; regenerate it.
- `GIT=/usr/bin/git scripts/check-generated.sh` regenerates everything and fails
  on drift from the git index. Run it before committing any proto change.
- Proto changes must stay compatible (`GIT=/usr/bin/git scripts/check-breaking.sh`, also in CI).
- Pre-commit hook (format and lint of staged files only: gofmt + go vet, prettier +
  eslint, buf lint): enable once per clone with `GIT=/usr/bin/git scripts/install-git-hooks.sh`.
  Don't bypass it with `--no-verify` to get a commit through.
- One commit per work item, with the backend, frontend, tests and generated code
  it needs. Every commit passes `go build`, `go test ./...` and `npm run build`.
  Format `area: imperative summary`, body says what and why.
- Searching from the root: exclude `node_modules/`, `dist/`, `coverage/`, `*.out`
  (raw `grep -r` / `find` do not skip them; Claude Code's Grep tool does).

## Where docs live

- `docs/wayfinder/impl/progress.md` — which work item is next; update it when one is done.
- `docs/wayfinder/impl/domain-rules.md`, `algorithms.md`, `schema.sql`, `frontend.md` — read the parts a work item points to.
- `docs/wayfinder/spec/` and `docs/wayfinder/tickets/` — decisions; they outrank `impl/`.
- `docs/api/api.md` — generated API reference.

## Claude Code only

`CLAUDE.md` files (here, `api/`, `web/`) are symlinks to the sibling `AGENTS.md`:
older Claude Code versions don't read `AGENTS.md`, and an `@AGENTS.md` import
would need approval in subfolders. Edit `AGENTS.md`; never replace a symlink
with a copy.

Skills live only in `.agents/skills/`; `.claude/skills/proto-change` is a
symlink to `../../.agents/skills/proto-change`. Global rules auto-load from
`~/.claude/CLAUDE.md` (delegation, escalation ladder, verification).
