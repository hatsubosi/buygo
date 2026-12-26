# Contributing to BuyGo

Thank you for helping. This page tells you what to install, how a change is made, which checks run, and
what gets a pull request rejected. Commands and conventions of each part are in
[AGENTS.md](AGENTS.md) (whole repository), [api/AGENTS.md](api/AGENTS.md) and
[web/AGENTS.md](web/AGENTS.md); they are not repeated here. Open an issue before a large change.

## Prerequisites

| Tool                   | Version                                  | Needed for                                                                             |
| ---------------------- | ---------------------------------------- | -------------------------------------------------------------------------------------- |
| Go                     | 1.27.5 (`api/go.mod`)                    | the backend                                                                            |
| Node.js and npm        | Node 26, npm 11 (`web/package.json`, CI) | the frontend, and the TypeScript plugins of `buf generate`                             |
| Docker with Compose v2 | recent                                   | the local stack, and backend tests (they start PostgreSQL 19 and SeaweedFS containers) |
| buf                    | recent                                   | only when you change `proto/`                                                          |
| Google Chrome          | recent                                   | only for Playwright end-to-end tests                                                   |

PostgreSQL 19 is not installed by hand; Docker runs it. Dependencies are kept at the latest release,
including major versions; the versions in the documents are not pins.

## Set up

```bash
git clone https://github.com/hatsubosi/buygo.git && cd buygo
scripts/install-git-hooks.sh      # once per clone: pre-commit runs gofmt, go vet, prettier, eslint, buf lint on staged files
(cd web && npm ci)
```

Then run the stack or run from source as in [README.md](README.md). Do not bypass the hook with
`--no-verify`. The Traditional Chinese rule documents under `docs/` are the specification; read the
part a change touches (`docs/domain-rules.md`, `docs/algorithms.md`, `docs/frontend.md`).

## How to make a change

**Change the API (`proto/buygo/v1/*.proto`).** Follow [.agents/skills/proto-change/SKILL.md](.agents/skills/proto-change/SKILL.md).
One `buf generate` from the repository root rewrites `api/gen/` and `web/src/app/core/api/gen/`, and
`go generate ./internal/adapter/interceptor/` rewrites the auth policy table. Commit the generated
files with the change, together with the backend, the frontend and the tests. Changes must stay
compatible: add fields and RPCs; do not rename, renumber, retype or delete.

**Change the database.** Add the next file `api/migrations/NNNNN_name.sql` (goose format). Update
`docs/schema.sql` in the same commit. Never edit a committed migration. The server does not run
migrations; `go run ./cmd/migrate up` does.

**Change a business rule.** Write the failing test first, with the rule's name from
`docs/domain-rules.md`, then the code. Backend tests run against a real PostgreSQL; time comes from
`internal/testutil/clock`. Changing a rule means changing `docs/domain-rules.md` or
`docs/algorithms.md` in the same commit. A write that touches several kinds of rows must follow the
lock order at the top of `docs/algorithms.md`.

**Change the frontend.** Standalone components, signals, no `[innerHTML]`; the style rules are in
`web/AGENTS.md`. Every page has a title. Times on screen come only from
`web/src/app/shared/utils/local-time.ts`.

**Change the deployment.** The local stack (`deploy/docker-compose.yml`) and production
(`deploy/quadlet/`, `deploy/deploy.sh`) are written twice. The table "本機與正式環境要一起改的地方" in
[deploy/README.md](deploy/README.md) lists what has to change on both sides.

**Wording.** Words shown to users come from [GLOSSARY.md](GLOSSARY.md). Use its terms; add a term there
before using a new one. The interface is in Traditional Chinese.

## Checks

CI (`.github/workflows/`) runs these; run the one for your change before you push.

| Workflow       | What it checks                                                                                                                                      | Run it locally                                                                                                                                                                                                                                                  |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Backend        | `go mod verify`, gofmt, tests with `-race`, total statement coverage of at least 70%, gosec, govulncheck, build, Docker image                       | `cd api && gofmt -l . && go test -race -coverprofile=coverage.out $(go list ./... \| grep -v -e /gen/ -e '/scripts$') && bash scripts/check-coverage.sh 70`                                                                                                     |
| Frontend       | prettier, eslint, colour contrast of the design tokens, `npm audit`, tests with coverage (at least 70% of statements and lines), build, proxy image | `cd web && npm run format:check && npm run lint && node scripts/check-contrast.mjs && npm audit --omit=dev --audit-level=high && npm run test:coverage && node scripts/check-coverage.mjs --scope=app-only --min-statements=70 --min-lines=70 && npm run build` |
| Proto          | `buf lint`, no breaking change against the base, generated code has no drift                                                                        | `scripts/check-breaking.sh` and `scripts/check-generated.sh` (set `GIT=/usr/bin/git` if your `git` is not the system one)                                                                                                                                       |
| End-to-end     | the `flows` project (`web/e2e/flows/`: the flows and the page walks) against the compose stack                                                      | `cd web && npm run e2e`; what must be running is in `web/e2e/README.md`                                                                                                                                                                                         |
| Deploy scripts | on changes under `deploy/` or to `web/src/index.html`: `bash -n`, `shellcheck -x`, the `deploy/test-*.sh` tests                                     | `cd deploy && shellcheck -x *.sh rehearsal/*.sh`, then `bash test-<name>.sh` for each                                                                                                                                                                           |
| Gitleaks       | no secrets in history                                                                                                                               | `gitleaks git --redact`                                                                                                                                                                                                                                         |
| Images, Deploy | build images; deploy by hand                                                                                                                        | not needed for a normal change                                                                                                                                                                                                                                  |

`go test ./...` needs Docker. `ng test` without `--watch=false` never exits; use `npm run test:coverage`.

## Commits and pull requests

- One change per commit, with the code, the tests and the generated files it needs. Every commit passes
  `go build ./...`, `go test ./...` and `npm run build`.
- Message format: `area: imperative summary` (for example `api: reject a negative quantity`), then a body of
  about 72 columns that says what was wrong and why the change fixes it.
- Describe in the pull request how you checked the change.

## What gets a pull request rejected

- Editing a migration that is already committed.
- Hand-editing generated code (`api/gen/`, `docs/api/api.md`, `*_generated.go`, `web/src/app/core/api/gen/`).
- A proto change that is not compatible.
- Weakening a test, a lint rule or a coverage gate to make a check pass; deleting a test without a replacement.
- A secret, token, password or personal data in the code, tests, logs or history (`deploy/.env` is never committed).
- Floating point for money or exchange rates.
- Domain code (`api/internal/domain/`) that imports GORM, ConnectRPC or another outside service.

## License of contributions

By submitting a contribution you agree to license it under the project's license, AGPL-3.0-only
([LICENSE](LICENSE)). You keep your copyright.

## Documentation languages

Code, comments, commit messages, issues and the documents at the repository root are in English. The
product's interface text, `GLOSSARY.md`, and the rule and deployment documents under `docs/` and
`deploy/` (except `docs/architecture.md`) are in Traditional Chinese; keep a document in the language it is written in. Proto comments
are English because they become the API reference.

To report a security problem, do not open an issue; read [SECURITY.md](SECURITY.md).
