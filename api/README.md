# BuyGo API

Backend service for BuyGo — a group buying and event registration management platform. Built with Go and ConnectRPC, following Clean Architecture.

## Features

- **Group Buy Management** — Create and manage group buying projects with product catalogs, multi-currency pricing, and order lifecycle tracking
- **Event Registration** — Event creation with item selection, discount rules, and registration management
- **FIFO Batch Fulfillment** — Batch update order item statuses using oldest-first (FIFO) processing
- **Multi-Currency Pricing** — Price templates with configurable exchange rates and rounding strategies (floor/ceil/round)
- **Role-Based Access Control** — User, Creator, and System Admin roles (login is being rebuilt in stage 1: sessions in cookies, Discord / LINE / Google)

## Tech Stack

| Component | Technology |
|-----------|-----------|
| Language | Go 1.27 |
| RPC Framework | ConnectRPC (gRPC-compatible) |
| Database | PostgreSQL 19 |
| ORM | GORM |
| Authentication | Being rebuilt in stage 1 (none between work items 1-0 and 1-4) |
| Protobuf | buf (linting, code generation) |
| Testing | testify, testcontainers |

## Architecture

The project follows **Clean Architecture** (Hexagonal) with strict dependency rules — inner layers never depend on outer layers.

```
buygo-api/
├── gen/buygo/v1/              # Generated from ../proto/buygo/v1/*.proto (do not edit)
│   └── buygov1connect/        # Generated ConnectRPC handlers
├── cmd/
│   ├── admin/                 # Host-side admin commands (promote the first sysadmin)
│   └── server/                # Application entry point & middleware
├── internal/
│   ├── domain/                # Entities & business rules (pure Go, no dependencies)
│   │   ├── auth/
│   │   ├── user/
│   │   ├── groupbuy/
│   │   └── event/
│   ├── service/               # Application services (use cases)
│   └── adapter/               # Infrastructure implementations
│       ├── handler/           # ConnectRPC request handlers
│       ├── interceptor/       # Auth interceptors
│       ├── repository/
│       │   └── postgres/      # PostgreSQL repository (GORM)
│       └── db/                # Database connection
├── scripts/                   # CI/CD helper scripts
└── Dockerfile                 # Multi-stage build (server, migrate, seed, admin → Alpine)
```

## Getting Started

### Prerequisites

- Go 1.27+
- PostgreSQL 19 (or use Docker Compose)

### Environment Variables

Copy `.env.example` and configure:

```bash
cp .env.example .env
```

| Variable | Description | Default |
|----------|-------------|---------|
| `APP_ENV` | `development` or `production` | `development` |
| `DB_HOST` | PostgreSQL host | `localhost` |
| `DB_PORT` | PostgreSQL port | `5432` |
| `DB_USER` | Database user | `buygo` |
| `DB_PASSWORD` | Database password | — |
| `DB_NAME` | Database name | `buygo` |
| `DB_SSLMODE` | SSL mode (`disable` / `require`) | `disable` |
| `BUYGO_SITE_ORIGIN` | The site's origin; cookie requests with another `Origin` are refused. Required unless `APP_ENV=development` | `http://localhost:<PORT>` in development |
| `BUYGO_DEFAULT_TIME_ZONE` | IANA name of the default time zone (EV-06): the zone a new event starts in, and the one clients compare the device's zone with. An unknown name or `Local` stops the server from starting | `Asia/Taipei` |
| `BUYGO_CONTACT_URL` | `https` address for reaching whoever runs the site, public on `/privacy` and `/terms`. Required unless `APP_ENV=development` | none in development |
| `BUYGO_DEV_LOGIN` | `true` turns on the fake login `GET /auth/dev/login`. Only allowed with `APP_ENV=development`; the server refuses to start otherwise | off |
| `BUYGO_COOKIE_KEY` | Base64 key (≥ 32 bytes) that signs the `buygo_oauth` login cookie. Required unless `APP_ENV=development` | random per start in development |
| `BUYGO_DISCORD_CLIENT_ID`, `BUYGO_DISCORD_CLIENT_SECRET` | Discord login; enabled when the ID is set, and the secret is then required. Callback: `<BUYGO_SITE_ORIGIN>/auth/discord/callback` | off |
| `BUYGO_LINE_CLIENT_ID`, `BUYGO_LINE_CLIENT_SECRET` | LINE login (channel ID and channel secret), same rules. Callback: `/auth/line/callback` | off |
| `BUYGO_GOOGLE_CLIENT_ID`, `BUYGO_GOOGLE_CLIENT_SECRET` | Google login, same rules. Callback: `/auth/google/callback` | off |
| `RATE_LIMIT_RPS` | Rate limit (requests/sec) | `100` |
| `RATE_LIMIT_BURST` | Rate limit burst | `200` |

### Running Locally

**Direct execution** (database from `../deploy/`, settings in `.env`):

```bash
go run ./cmd/migrate up && go run ./cmd/server
```

**First sysadmin.** Nobody can change roles until one sysadmin exists, and no HTTP
route makes one. Sign in once, copy your user ID from your profile page, then on the
host (same `DB_*` variables as `migrate`):

```bash
go run ./cmd/admin promote <user ID>
# in the full stack: docker compose -f ../deploy/docker-compose.yml run --rm api admin promote <user ID>
```

It prints the ID and display name it changed, and exits non-zero if the ID is not a
uuid or no such user exists. From then on, sysadmins manage roles through `UpdateUserRole`.

**Full stack** (PostgreSQL + API + Caddy serving the web build on
http://localhost:8000): see [../deploy/README.md](../deploy/README.md).

## API Documentation

The API is defined in Protocol Buffers (`../proto/buygo/v1/*.proto`, generated with `buf generate` from the repo root). Full generated documentation is available at [`../docs/api/api.md`](../docs/api/api.md).

To regenerate after modifying `.proto` files:

```bash
go install github.com/pseudomuto/protoc-gen-doc/cmd/protoc-gen-doc@latest
buf generate --template buf.gen.doc.yaml
```

### Overview

Three main services:

### UserService (`user.proto`)

| RPC | Description | Access |
|-----|-------------|--------|
| `GetMe` | Get the caller's profile (empty when logged out) | Public |
| `UpdateMe` | Update display name, avatar and default contact | Authenticated |
| `UnlinkIdentity` | Unlink a login provider (never the last one) | Authenticated |
| `CreateAccessToken` | Create an access token for AI agents (not via a token) | Authenticated, manages anything |
| `ListAccessTokens` | List the caller's access tokens | Authenticated |
| `RevokeAccessToken` | Revoke one of the caller's tokens | Authenticated |
| `LookupUser` | Find a user by id | Authenticated, manages anything |
| `ListUsers` | List and search all users (paged; name or email, role, suspended only) | Admin only |
| `UpdateUserRole` | Grant or remove the organizer or sysadmin role (not one's own) | Admin only |
| `SetUserSuspended` | Suspend (deletes all their sessions) or restore a user (not oneself) | Admin only |

### GroupBuyService (`groupbuy.proto`)

| RPC | Description | Access |
|-----|-------------|--------|
| `CreateGroupBuy` | Create group buy project | Creator / Admin |
| `ListGroupBuys` | List active group buys | Public |
| `GetGroupBuy` | Get group buy with products | Public |
| `UpdateGroupBuy` | Update group buy details | Creator / Manager |
| `AddProduct` | Add product with specs | Creator / Manager |
| `CreateOrder` | Place an order | Authenticated |
| `UpdateOrder` | Modify order (only if unordered) | Order Owner |
| `CancelOrder` | Cancel order (only if unordered) | Order Owner |
| `UpdatePaymentInfo` | Submit payment proof | Order Owner |
| `GetMyOrders` / `GetMyGroupBuyOrder` | View own orders | Authenticated |
| `ListGroupBuyOrders` | View all orders for a group buy | Manager |
| `ConfirmPayment` | Approve/reject payment | Manager |
| `BatchUpdateStatus` | FIFO batch status progression | Manager |
| `ListRateRoundingTemplates` / `ListSpecTemplates` | Read site-wide templates | Organizer / Admin / any group buy or event manager |
| `CreateRateRoundingTemplate` / `UpdateRateRoundingTemplate` / `DeleteRateRoundingTemplate` | Manage rate and rounding templates | Admin |
| `CreateSpecTemplate` / `UpdateSpecTemplate` / `DeleteSpecTemplate` | Manage spec name templates | Admin |

### EventService (`event.proto`)

| RPC | Description | Access |
|-----|-------------|--------|
| `CreateEvent` | Create event with items & discounts | Creator / Admin |
| `ListEvents` / `GetEvent` | Browse events | Public |
| `UpdateEvent` / `UpdateEventStatus` | Manage event | Creator / Manager |
| `RegisterEvent` | Register for event | Authenticated |
| `UpdateRegistration` | Modify registration | Registrant |
| `CancelRegistration` | Cancel registration | Registrant |
| `UpdateRegistrationStatus` | Approve/reject registration | Manager |
| `GetMyRegistrations` | View own registrations | Authenticated |
| `ListEventRegistrations` | View all registrations | Manager |

## Core Business Logic

### FIFO Batch Status Update

When a manager updates item statuses (e.g., "5 items arrived"), the system processes orders oldest-first:

1. Query items matching `SpecID` with `Status < TargetStatus`
2. Sort by `CreatedAt` ascending (oldest first)
3. Take top `Count` items
4. Update their status to `TargetStatus`

### Multi-Currency Pricing

```
FinalPrice = Round(OriginalPrice × ExchangeRate, RoundingConfig)
```

Rounding methods: `FLOOR`, `CEIL`, `ROUND` with configurable digit precision.

### Key Enums

| Domain | Enum | Values |
|--------|------|--------|
| GroupBuy | Status | Draft → Active → Ended → Archived |
| Order Item | Status | Unordered → Ordered → Arrived Overseas → Arrived Domestic → Ready for Pickup → Sent / Failed |
| Payment | Status | Unset → Submitted → Confirmed / Rejected |
| Event | Status | Draft → Active → Ended → Archived |
| Registration | Status | Pending → Confirmed / Cancelled |

## Testing

Run all tests:

```bash
go test ./...
```

Run with race detection and coverage:

```bash
go test -race -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

- **Coverage gate**: 70% minimum (enforced in CI)
- **Integration tests**: Use testcontainers for real PostgreSQL
- **Race detection**: Enabled in CI with `-race` flag

## CI/CD

GitHub Actions pipeline (`.github/workflows/ci.yml`) runs on push/PR to `main` and `dev`:

1. **test** — `go mod verify` → `gofmt` check → tests with race detection & coverage → coverage gate (70%) → gosec & govulncheck → build verification
2. **buf-lint** — Protobuf linting (STANDARD rules) + breaking change detection
3. **docker** — Docker image build test (depends on test passing)
4. **gitleaks** — Secret scanning
