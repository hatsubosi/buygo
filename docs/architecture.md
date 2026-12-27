# Architecture

This page describes how BuyGo is put together. The business rules themselves are in
[domain-rules.md](domain-rules.md) and the step-by-step procedures in [algorithms.md](algorithms.md);
both are in Traditional Chinese.

## Components and request path

A deployment has three long-running parts and, optionally, a fourth:

- **Caddy** (image `buygo-web`) serves the built Angular files and forwards other requests. It is the only part the
  browser talks to. In production it also gets and renews the TLS certificate.
- **API** (`api/`, a Go program). It serves the ConnectRPC services, the plain HTTP auth routes, `GET /preview/{kind}/{id}` (the tags of a link preview) and `GET /health`.
- **PostgreSQL 19** holds all state that must survive a restart.
- **Image storage** (optional): Cloudflare R2, or a SeaweedFS container on the same host. Local development uses SeaweedFS.

The API also calls outside services: the OAuth providers, an SMTP server when mail is configured, and Discord webhooks when channel
messages are on.

The browser sees one origin. `deploy/site.conf` is shared by the local and the production Caddyfile:

| Path                            | Goes to                                                                                                       |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `/api/*`                        | the API, with `/api` removed (the API serves ConnectRPC at `/`); request bodies up to 1 MiB                   |
| `/api/buygo.v1.UploadService/*` | the same, with a body up to 14 MiB (a 10 MiB image as base64 in JSON)                                         |
| `/auth/*`                       | the API, path unchanged                                                                                       |
| `/images/<key>`                 | the image storage, read-only and only for keys the API creates; present only when images are kept on the host |
| anything else                   | the static web files; unknown paths fall back to `index.html` for the Angular router                          |

Every page served as `index.html` to a `GET` goes through a Caddy template that fills in its link preview (Open Graph)
tags; for a group buy or event link Caddy asks the API for them first (`/preview/{g|e}/{id}?p={product}`, whose answer carries the page's own `og:url`), with none from the API the general
card is filled in, and when the API does not answer the file is sent as it is on disk.

Caddy also sets the security headers (a Content-Security-Policy that allows scripts only from the site itself) and passes the
visitor's address to the API in `X-Forwarded-For`.

```mermaid
flowchart LR
  B[Browser] --> C[Caddy]
  C -->|static files| W[(web build)]
  C -->|/api, /auth| A[API]
  C -->|/images, if self-hosted| S[(Image storage)]
  A --> P[(PostgreSQL)]
  A -->|upload, HEAD| S
  A -.->|OAuth| O[Discord, LINE, Google]
  A -.->|SMTP| M[Mail server]
  A -.->|webhooks| D[Discord channels]
```

## Backend layers

The backend (`api/internal/`) follows Clean Architecture. A package may import only what is listed.

| Layer        | Path                                                                                                                                                                                                           | May import                                                                                                       |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| Domain       | `domain/<area>/`                                                                                                                                                                                               | the standard library, `shopspring/decimal` and other `domain/` packages. No GORM, ConnectRPC or outside services |
| Service      | `service/`                                                                                                                                                                                                     | `domain/` only. It opens transactions and runs the rules; storage and clock are passed in as interfaces          |
| Adapters     | `adapter/handler`, `adapter/interceptor`, `adapter/repository/postgres`, `adapter/storage/s3store`, `adapter/oauth`, `adapter/memory`, `adapter/webpconv`, `adapter/db`, `adapter/discord`, `adapter/smtpmail` | `domain/` and `service/`                                                                                         |
| Wiring       | `cmd/server` (and `cmd/migrate`, `cmd/seed`, `cmd/admin`, `cmd/internal/settings`)                                                                                                                             | everything; it builds the object graph in `main.go`                                                              |
| Test helpers | `testutil/`                                                                                                                                                                                                    | used by tests only                                                                                               |

Handlers convert between the generated protobuf types (`api/gen/`) and domain types, and each has a compile-time check that
it implements its generated handler interface, so a new RPC does not build until it is implemented. Repositories are the only
place with SQL; their GORM models are in `adapter/repository/postgres/model`.

`cmd/admin` has the host commands `promote`, `delete-user`, `check-config`, `prune-images` and `make-previews`
(the comment at the top of `cmd/admin/main.go` describes each).

## Where the rules live

Entity rules and calculations that need no database (state transitions, price conversion, amount and payment calculations,
allocation) are in `domain/`. Rules that need a transaction or a read of several rows are in `service/`.
Every rule has an ID in `domain-rules.md` and a test named after it. Money and exchange rates use decimal types and never floating point.
The current time always comes from an injected clock, so tests can fix it.

## Transactions and lock order

A service method opens one PostgreSQL transaction at READ COMMITTED, and correctness comes from explicit row locks.
Every transaction that locks several kinds of rows takes them in the fixed order given under "共通：鎖的順序" in
[algorithms.md](algorithms.md), and rows of one kind in ascending ID order, so concurrent writes queue instead of deadlocking.

## Authentication

- **Session cookie.** After login the API sets `buygo_session` (HttpOnly, SameSite=Lax, Secure outside development). The cookie
  holds 32 random bytes; the database stores only their SHA-256. A session lasts 30 days from last use, at most 90 days.
  A request that carries a cookie and an `Origin` header must have the site's own origin (`BUYGO_SITE_ORIGIN`), which is the
  protection against cross-site requests.
- **OAuth.** Discord, LINE and Google use the authorization code flow with PKCE. The flow state is kept in a signed,
  10-minute cookie `buygo_oauth` (HMAC-SHA256 with `BUYGO_COOKIE_KEY`), not on the server. A provider is on when its client ID is set.
- **Dev login.** `GET /auth/dev/login` exists only with `APP_ENV=development` and `BUYGO_DEV_LOGIN=true`; the server refuses to start with it on elsewhere.
- **Access tokens.** A user can create tokens that look like `bgo_...` and send them as `Authorization: Bearer`. When that
  header is present only the token is checked. A token acts as its owner except for the system administrator methods and the
  methods listed in rule TK-05 of [domain-rules.md](domain-rules.md): account changes, manager invites and additions, transfers
  and webhook settings (see also [api/README.md](api/README.md)).
- **Authorization.** Each RPC has an access level written in its proto comment (`Access: Public`, `Authenticated` with an optional role note, or `Admin only`). A generator turns those
  comments into `auth_policy_generated.go`, which the interceptor uses; a method that is not in the table needs sign-in. Finer
  rules (creator, manager, member) are in the services.

## API contract and code generation

`proto/buygo/v1/*.proto` is the only hand-written source of the API (`UserService`, `GroupBuyService`, `EventService`,
`UploadService`). `buf generate` at the repository root writes the Go code to `api/gen/` and the TypeScript client to
`web/src/app/core/api/gen/`; a second template writes the reference `docs/api/api.md`. CI fails on drift between the proto
files and the committed generated code and on any breaking change. The protocol is Connect over HTTP with JSON, so the API can also
be called with `curl`. Errors carry a stable `reason` (see `ErrorDetail` in `common.proto`).

## Images

A browser never writes to the storage. The page shrinks the picture, then calls `UploadService.UploadImage` with the bytes.
The API checks that the caller may upload, limits the picture's size and the memory used for decoding, accepts only JPEG, PNG and WebP
(it reads the file header, not the declared type), scales the long side to 1600 pixels, strips metadata and stores a WebP under
the key `<purpose>/<user ID>/<random UUID>.webp` (`adapter/webpconv`, `adapter/storage/s3store`). It returns the key and the
public address. That address is `BUYGO_IMAGE_PUBLIC_BASE_URL` plus the key: a custom domain on R2, or `<site origin>/images/<key>` when
Caddy serves a SeaweedFS container on the host. When a group buy refers to an image key, the API checks that the key is the caller's and the object exists.

A cover also gets a JPEG copy for link previews, long side at most 1200 pixels, under the same key ending in `.jpg`, and its size is
recorded in `image_previews`. The upload succeeds without them when storing either fails. A copy's key cannot be attached to anything,
and `prune-images` moves and deletes a copy along with its WebP.

## Time zones

The database stores instants. Each event stores its own IANA time zone; `BUYGO_DEFAULT_TIME_ZONE` (default `Asia/Taipei`) is where a
new event starts and is returned by `GetMe`. The frontend shows times through `shared/utils/local-time.ts` only, in the event's
zone, and adds an offset note such as "(GMT+9)" when the visitor's device is in another zone.

## Mail and channel messages

A write that someone should hear about adds a row to the `notifications` table (the outbox) in the same transaction, and a loop
sends it later: mail through `adapter/smtpmail`, Discord channel messages through `adapter/discord`. Mail is off without the SMTP
settings and channel messages are on with `BUYGO_DISCORD_WEBHOOKS=true`; with one off, its loop does not run. The details are under
A-20 in [algorithms.md](algorithms.md).

## Periodic work

There is no job runner. Each API process runs these loops itself (`cmd/server/main.go`), each once on start and then at its interval:

| Every    | Work                                                                                                                                                          |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1 minute | send due mail                                                                                                                                                 |
| 1 minute | post due channel messages                                                                                                                                     |
| 1 minute | scan deadlines, when mail or channel messages are on                                                                                                          |
| 1 minute | settle bundles that are due                                                                                                                                   |
| 24 hours | delete expired sessions and invites, clear the personal data of what was archived 90 days ago, purge old notification and mail rows and expired email changes |

Several instances may run them at the same time.

## State in memory

Everything a request needs is in PostgreSQL, so any instance can serve any request. Three counters live in each process
(`adapter/memory`): the rate limiter (per client address, an IPv6 /64 counting as one; default 100 requests per second with a burst of
200), the daily upload quota (100 images per user per 24 hours) and the upload slots per user (2 at once, beside a limit of 8 uploads at
once in the process; `cmd/server/upload_gate.go`). They reset on restart, and with N instances the limits can reach N times as much.
Several instances need the same `BUYGO_COOKIE_KEY`, migrations run once before the new version starts (the server does not
migrate), and the proxy in front must be the only one that sets `X-Forwarded-For`. `deploy/README.md` (「API 開多份」) has the list.

## Frontend

`web/` is an Angular application with standalone components, signals and lazy-loaded routes (`app.routes.ts`).

- `core/` holds application services: `api/gen` (generated client), `providers` (the ConnectRPC transport, base path `/api`),
  `auth` (current user, guards, error interceptor), `layout`, `scan` (reading QR codes), and one folder per area (`groupbuy`, `event`, `manager`, `home`, `user`, `upload`)
  that wraps the generated client.
- `features/` holds the pages, grouped by area (`home`, `groupbuy`, `orders`, `event`, `manage`, `admin`, `checkin`, `pickup`, `auth`, `profile`, `email`, `legal`, `invite`), and `dev`, a page that shows the UI components.
- `shared/` holds the UI components (`shared/ui`) and helpers (`shared/utils`).

The API address is `/api` in every environment; `ng serve` proxies it to the API on port 8080. User text is rendered as plain text; `[innerHTML]` is not used.

## Testing

- **Backend:** every rule has a test, and tests run against a real PostgreSQL 19 started with Testcontainers (no fake repositories),
  plus a SeaweedFS container for image storage. Concurrency rules are tested with requests sent at the same time. CI runs with `-race` and a total coverage gate of 70%.
- **Frontend:** unit and component tests with Vitest, with the device time zone pinned to `Asia/Taipei`; the same coverage gate.
- **End to end:** Playwright against the compose stack. `smoke.spec.ts` also runs against a deployed site without logging in.
- **Contract:** `buf lint`, the breaking-change check and the generated-code drift check.

## Deployment shape

The local stack (`deploy/docker-compose.yml`) runs PostgreSQL, a one-shot `migrate`, the API, SeaweedFS and Caddy. Production
(`deploy/quadlet/`) runs the same pieces (SeaweedFS only when the site keeps its own images) as rootless Podman containers in one pod, managed by systemd, on one AlmaLinux 10 host, with
Caddy getting its certificate automatically. GitHub Actions builds the images tagged with the full commit hash; a manually started
workflow checks that the commit is on `main`, runs the end-to-end flows and deploys it with `deploy.sh`. Cloudflare in front is
recommended and not required. Backups of the database (and of the images, when kept on the host) go to a separate private bucket.
All details are in [deploy/README.md](../deploy/README.md).
