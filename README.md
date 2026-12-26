# BuyGo

BuyGo is a self-hosted site for group buying and event registration. An organizer opens a group buy
(a shared order of products from one source) or an event, members of a small community place orders
or register, and the organizer tracks payments and deliveries. It is meant for people who run such
groups by hand today, with chat messages and spreadsheets, and can run one small server.

The site's user interface is in Traditional Chinese (zh-TW). The code, the API and the contributor
documents are in English. Most of the rule documents under `docs/` are in Traditional Chinese.

## Features

- Sign in with Discord, LINE or Google. Roles: user, organizer and system administrator.
- Group buys: draft, open, closed and archived states, a deadline, co-managers by invite link,
  products with specs and prices, price conversion from a source currency, quantity limits.
- Orders: members order, change or cancel until the organizer advances the order; pickup methods;
  payment reports and confirmation; per-order fees and adjustments.
- Fulfillment: advance orders in batches, mark items as failed, mark deliveries, share costs,
  re-price orders and estimate profit.
- Events: registration for items with limits, discounts when a member picks several items,
  attendance and QR check-in.
- Members proposing products to be bought for them (proxy buying), which a manager accepts or
  rejects.
- Bundles split among members: each member claims pieces of a set.
- VIP exchange rates: a separate rate for the members on a group buy's VIP list.
- QR codes for picking up orders, and walk-in registrations for events.
- E-mail and Discord notifications.
- Link previews for shared group buy and event pages.
- Announcements and a home page; an admin area for users, all group buys, all events, templates
  and announcements.
- Access tokens, so that an organizer's own script or AI agent can call the API.
- Image upload through the API; images are stored as WebP.

## Quick start (Docker only)

You need Docker with Compose v2, `git` and `openssl`. Nothing else is installed on your machine.

```bash
git clone https://github.com/hatsubosi/buygo.git
cd buygo

# 1. Create the settings file and fill in the two empty passwords with random
#    values. This also turns on the dev login (see below).
cp deploy/.env.example deploy/.env
sed -i.bak -e "s|^DB_PASSWORD=.*|DB_PASSWORD=$(openssl rand -hex 24)|" -e "s|^BUYGO_S3_SECRET_ACCESS_KEY=.*|BUYGO_S3_SECRET_ACCESS_KEY=$(openssl rand -hex 24)|" -e "s|^# BUYGO_DEV_LOGIN=true|BUYGO_DEV_LOGIN=true|" deploy/.env
rm deploy/.env.bak

# 2. Build and start PostgreSQL, the API, image storage and the Caddy proxy.
docker compose -f deploy/docker-compose.yml up --build -d

# 3. Add demo data (an administrator, two organizers, five users, group buys and an event).
docker compose -f deploy/docker-compose.yml run --rm api seed
```

The first build downloads images and compiles the Go and Angular code, which takes a few minutes.
When it ends, `docker compose -f deploy/docker-compose.yml ps -a` lists `db`, `storage`, `api` and
`proxy` as running, and `migrate` and `storage-init` as exited.

Open <http://localhost:8000>. The home page shows the demo group buys and announcements.

The seed prints one login address per demo account, among many lines of SQL log. They are listed
here too. Open one in the browser to sign in as that account:

| Account                    | Role                 | Address                                                               |
| -------------------------- | -------------------- | --------------------------------------------------------------------- |
| `admin`                    | system administrator | `http://localhost:8000/auth/dev/login?name=admin&role=sysadmin`       |
| `organizer1`, `organizer2` | organizer            | `http://localhost:8000/auth/dev/login?name=organizer1&role=organizer` |
| `user1` to `user5`         | user                 | `http://localhost:8000/auth/dev/login?name=user1&role=user`           |

The dev login is a fake login that signs in anyone by name and sets their role. It works only when
`APP_ENV=development` and `BUYGO_DEV_LOGIN=true` are both set, and the server refuses to start with
it on in any other `APP_ENV`. Never expose a stack that has it on to the internet.
Seeding again does not duplicate data.

The API reference is also served at <http://localhost:8000/docs/api/api.md>.

**Stop** (data stays in Docker volumes): `docker compose -f deploy/docker-compose.yml down`.
Start again with the same `up -d` command.

**Start over** (deletes the database and the uploaded images of this stack):

```bash
docker compose -f deploy/docker-compose.yml down -v
docker compose -f deploy/docker-compose.yml up --build -d
docker compose -f deploy/docker-compose.yml run --rm api seed
```

To keep the stack and only empty it, run `... run --rm api seed -reset` (development only).

**A port is taken.** The stack publishes the site on 8000, PostgreSQL on 127.0.0.1:5432 and image
storage on 127.0.0.1:8333. To see what holds a port: `lsof -nP -iTCP:8000 -sTCP:LISTEN`. Set other
ports in `deploy/.env` before `up`; the site's origin must follow the site's port:

```bash
sed -i.bak -e 's|^# BUYGO_SITE_PORT=8000|BUYGO_SITE_PORT=18000|' -e 's|^BUYGO_SITE_ORIGIN=.*|BUYGO_SITE_ORIGIN=http://localhost:18000|' -e 's|^# DB_PUBLISH_PORT=5432|DB_PUBLISH_PORT=15432|' -e 's|^# BUYGO_STORAGE_PORT=8333|BUYGO_STORAGE_PORT=18333|' deploy/.env
rm deploy/.env.bak
```

Then use `http://localhost:18000` instead of 8000 everywhere above. To run a second stack beside
an existing one, see the section 「本機的設定」 in [deploy/README.md](deploy/README.md) (Traditional Chinese).

## Develop from source

Prerequisites are in [CONTRIBUTING.md](CONTRIBUTING.md). With `deploy/.env` filled in as above:

```bash
docker compose -f deploy/docker-compose.yml up -d db          # PostgreSQL on 127.0.0.1:5432
cd api
cp .env.example .env
sed -i.bak -e "s|^DB_PASSWORD=.*|$(grep '^DB_PASSWORD=' ../deploy/.env)|" -e 's|^# BUYGO_DEV_LOGIN=true|BUYGO_DEV_LOGIN=true|' .env && rm .env.bak
go run ./cmd/migrate up                                       # the server does not migrate by itself; "no pending migrations" is fine
go run ./cmd/seed                                             # optional demo data
go run ./cmd/server                                           # API on :8080; restart it after Go changes
```

In another terminal: `cd web && npm ci && npm start`. The site is at <http://localhost:4200> and
reloads on every change. The dev server sends `/api` and `/auth` to the API on port 8080
(`web/proxy.conf.json`), so the browser sees one origin, as in production. `api/.env` sets
`BUYGO_SITE_ORIGIN=http://localhost:4200`, so the login addresses that `seed` prints use port 4200.

Tests:

- Backend: `cd api && go test ./...`. The tests start a real PostgreSQL 19 (and a SeaweedFS
  container for image storage) through Testcontainers, so Docker must be running.
- Frontend: `cd web && npm run test:coverage` (Vitest).
- End to end: `cd web && npm run e2e` (Playwright, installed Chrome; needs the stack and `npm start`).
  The projects and their environment are described in [web/e2e/README.md](web/e2e/README.md).

## Deploy

Production is one AlmaLinux 10 host running three rootless Podman containers (PostgreSQL, the API,
and Caddy with the built web files), managed by systemd through Quadlet units. The site works behind
Cloudflare's proxy (recommended; the firewall then admits only Cloudflare) or directly on the
internet, and keeps uploaded images in Cloudflare R2 or on the host itself. Images are built by
GitHub Actions and deployed by a manually started workflow. The full guide, with backup and restore, is
[deploy/README.md](deploy/README.md) and the first-launch checklist is
[deploy/launch-checklist.md](deploy/launch-checklist.md). Both are in Traditional Chinese.
The shape of the system is in [docs/architecture.md](docs/architecture.md).

## Documentation

| Document                                                                                       | Content                                               | Language                          |
| ---------------------------------------------------------------------------------------------- | ----------------------------------------------------- | --------------------------------- |
| [docs/architecture.md](docs/architecture.md)                                                   | Components, layers, auth, images, deployment shape    | English                           |
| [CONTRIBUTING.md](CONTRIBUTING.md)                                                             | How to set up, change and submit                      | English                           |
| [SECURITY.md](SECURITY.md)                                                                     | How to report a vulnerability                         | English                           |
| [AGENTS.md](AGENTS.md), [api/AGENTS.md](api/AGENTS.md), [web/AGENTS.md](web/AGENTS.md)         | Commands and conventions for coding agents and people | English                           |
| [docs/api/api.md](docs/api/api.md)                                                             | API reference, generated from `proto/`                | English                           |
| [docs/api/README.md](docs/api/README.md)                                                       | Calling the API with an access token                  | Traditional Chinese               |
| [docs/domain-rules.md](docs/domain-rules.md)                                                   | Business rules, each with a test name                 | Traditional Chinese               |
| [docs/algorithms.md](docs/algorithms.md)                                                       | Step-by-step procedures, lock order, auth flows       | Traditional Chinese               |
| [docs/frontend.md](docs/frontend.md)                                                           | Frontend design rules                                 | Traditional Chinese               |
| [docs/decisions.md](docs/decisions.md)                                                         | Product decisions                                     | Traditional Chinese               |
| [docs/schema.sql](docs/schema.sql)                                                             | The database schema                                   | SQL, Traditional Chinese comments |
| [GLOSSARY.md](GLOSSARY.md)                                                                     | The words used in the interface                       | Traditional Chinese               |
| [deploy/README.md](deploy/README.md), [deploy/launch-checklist.md](deploy/launch-checklist.md) | Local stack, production, backup                       | Traditional Chinese               |

## License

BuyGo is licensed under the [GNU Affero General Public License v3.0](LICENSE) only. If you run a
changed version as a site for others, section 13 of the license requires you to offer its visitors the
source code of that version: set `SOURCE_URL` in `web/src/app/core/layout/site-links.ts`, the
"原始碼" link on the home and login pages, to your own repository.

Contributing is described in [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem, read
[SECURITY.md](SECURITY.md) first.
