---
name: proto-change
description: Use when editing any file under buygo-api/api/v1/*.proto, adding or changing an RPC, message, or field, or when a feature request needs a new API endpoint. Guides the cross-repo contract-change workflow (buf generate touches BOTH buygo-api and buygo-web).
---

# API Contract Change (proto-first, cross-repo)

## The one fact people get wrong

Running `buf generate` in `buygo-api/` regenerates **both repos at once**: Go code
into `api/v1/` (+ `buygov1connect/`) AND TypeScript into
`../buygo-web/src/app/core/api/api/v1/`. Both repos going dirty from one command is
NORMAL and expected. Do not "revert" the web-side changes, and do not regenerate
only one side. Generated code is committed to git in both repos.

## Workflow

1. **Edit only the `.proto`** under `api/v1/` (`auth.proto`,
   `event.proto`, `groupbuy.proto`). Never hand-edit generated files:
   `*.pb.go`, `buygov1connect/*`, or anything under
   `../buygo-web/src/app/core/api/`.

2. **Prefer additive changes.** CI runs `buf breaking` (WIRE level, against the
   default branch — `.github/workflows/ci.yml`). Renaming, removing,
   or renumbering an existing field FAILS CI. Add new fields with new numbers;
   `reserved` retired numbers/names instead of deleting.

3. **Lint, then generate** (from `buygo-api/`):
   ```bash
   buf lint && buf generate
   ```
   (The README only documents the doc-gen template; this plain `buf generate`
   is the real codegen command.)

4. **Implement Go side, inner layers outward:**
   - `internal/domain/` — business rules, pure Go (must not import GORM,
     ConnectRPC, or Firebase).
   - `internal/service/` — orchestration called by handlers.
   - `internal/adapter/handler/` — the compile-time assertion
     `var _ buygov1connect.XServiceHandler = (*XHandler)(nil)` makes the build
     fail until every new RPC method is implemented; use that as your to-do list.
   - `cmd/server/main.go` (the `mux.Handle(...)` block) — registration; only needed for a NEW
     service, not for new methods on an existing one.

5. **Implement web side** following the existing wrapper pattern: a service in
   `../buygo-web/src/app/core/<domain>/` wraps the generated client via
   `createPromiseClient(<X>Service, transport)` — copy the structure of
   `core/groupbuy/groupbuy.service.ts`. Transport/interceptors already exist in
   `core/providers/transport.provider.ts`; don't rebuild them.

6. **Verify both repos** (write tests first):
   ```bash
   go test ./...
   (cd ../buygo-web && npm run test:coverage)   # never `ng test` — it's watch mode
   ```

7. **Commit per repo, separately** — one commit in each, conventional scope
   matching that repo's `git log` style (e.g. `feat(api): ...` / `feat(web): ...`).

## Checklist before claiming done

- [ ] No hand edits in generated dirs (`git diff` shows them only from `buf generate`)
- [ ] `buf lint` clean; change is additive OR user explicitly accepted a breaking change
- [ ] Compile-time handler assertion passes (`go build ./...` succeeds)
- [ ] Both test suites run with output quoted (Claude Code: if a `verifier` agent is available, it gives the PASS)
- [ ] Two commits, one per repo, correct scopes
