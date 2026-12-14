---
name: proto-change
description: Use when editing any file under proto/buygo/v1/*.proto, adding or changing an RPC, message, or field, or when a feature needs a new API endpoint. Covers the contract-change workflow where one buf generate rewrites both api/ and web/.
---

# API Contract Change (proto-first, one repo)

## The one fact people get wrong

`buf generate` run from the **repo root** regenerates the Go side (`api/gen/`) and
the TypeScript side (`web/src/app/core/api/gen/`) together. Both folders going
dirty from one command is normal. Never revert one side, never regenerate one
side, never hand-edit generated files. Generated code is committed.

## Workflow

1. **Edit only `proto/buygo/v1/*.proto`.** The final shapes (field level) are in
   `docs/wayfinder/impl/proto/buygo/v1/`; copy from there only what the work item
   that sent you here asks for. Stages move the contract there step by step.

2. **Only compatible changes.** Add fields, enum values and RPCs. Don't rename,
   renumber or retype a field, and don't delete or rename an RPC or service. To drop
   a field or enum value, delete it and `reserved` both its number and name.
   `scripts/check-breaking.sh [base]` (default `main`) checks this, and so does CI.
   If a work item cannot be done compatibly, stop and ask the developer.

3. **Prepare once:** `npm ci` in `web/` (the TypeScript plugins come from its
   `node_modules`). Go plugins come from the `tool` block in `api/go.mod`.

4. **Lint, then generate, from the repo root:**
   ```bash
   buf lint && buf generate
   ```

5. **Regenerate the auth policy** (the interceptor's per-RPC access table):
   ```bash
   (cd api && go generate ./internal/adapter/interceptor/)
   ```

6. **Rewrite every dependent piece in the same commit**: backend (domain,
   service, `internal/adapter/handler/`; the compile-time handler assertion makes
   the build fail until each new RPC is implemented, so use the failures as the
   to-do list), frontend (`web/src/app/core/<domain>/` wrappers, components) and
   tests. Log features that stop working in `docs/known-gaps.md`
   (created in work item 0-9; see `docs/wayfinder/impl/README.md`).

7. **Check drift and build:**
   ```bash
   GIT=/usr/bin/git scripts/check-generated.sh
   GIT=/usr/bin/git scripts/check-breaking.sh
   (cd api && go build -buildvcs=false ./... && go test ./...)
   (cd web && npm run build && npm run test:coverage)
   ```
   `check-generated.sh` reruns codegen (steps 4-5 plus the API doc) and fails
   if any generated file differs from the git index, so stage the regenerated
   files before running it.

8. **One commit** for the work item: proto, generated code, backend, frontend,
   tests. Message `area: imperative summary`.

## Done when

- [ ] `buf lint` is clean; `scripts/check-generated.sh` and `scripts/check-breaking.sh` exit 0
- [ ] `go build`, `go test ./...`, `npm run build` and `npm run test:coverage` pass, output quoted
- [ ] No hand edits in generated paths (`api/gen/`, `docs/api/api.md`,
      `auth_policy_generated.go`, `web/src/app/core/api/gen/`)
- [ ] No caller of a removed field is left behind
- [ ] A fresh-context checker confirmed the above
