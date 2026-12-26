# End-to-end tests

Playwright with the installed Chrome (no browser download). Commands run from `web/`;
`npm run e2e` runs every project. `playwright.config.ts` is the source for projects and addresses.

## Projects and what they hit

| Project | Specs             | Address                                                    |
| ------- | ----------------- | ---------------------------------------------------------- |
| `stack` | `stack.spec.ts`   | the compose stack, `E2E_STACK_URL` (default :8000)         |
| `dev`   | `dev-ui.spec.ts`  | `ng serve`, `E2E_DEV_URL` (default :4200)                  |
| `flows` | `flows/*.spec.ts` | `E2E_DEV_URL`; needs the API with dev login on             |
| `smoke` | `smoke.spec.ts`   | a deployed site, `BASE_URL`; with it set, the only project |

- `ng serve` on :4200 proxies `/api` and `/auth` to a `go run` API on :8080, not to the stack. Start that API with
  `APP_ENV=development`, `BUYGO_DEV_LOGIN=true`, `BUYGO_SITE_ORIGIN=http://localhost:4200`.
- Global setup checks every project's address, so `--project=flows` without the stack on :8000 fails before the
  first test; add `E2E_STACK_URL=http://localhost:4200`.
- `ng serve` reloads open pages after any source edit, failing a test that is running; let "Page reload sent"
  appear in its log before starting a run.

## Other setups

- `flows` against a compose stack (any port): set both `E2E_STACK_URL` and `E2E_DEV_URL` to its origin. A second
  stack beside the default one: `../../deploy/README.md`「本機的設定」.
- Beside an API already on :8080 (possibly built from older code): `createdb` a scratch database,
  `go run ./cmd/migrate up` into it, run the API with `PORT=8081 BUYGO_SITE_ORIGIN=http://localhost:4201`,
  `ng serve --port 4201 --proxy-config <copy of proxy.conf.json pointing at 8081>`, and set both addresses to :4201.
- A deployed site: `BASE_URL=https://<domain> npm run e2e` runs only `smoke.spec.ts` (no login, no writes). Add
  `SITE_PROXY=cloudflare` to expect a `cf-ray` header, `LOGINS=google` when not all three logins are on.
  Rehearsal stack: `../../deploy/README.md`「在本機演練」.

## Seed reset

The specs that reset the database (`flow-2`, `-3`, `-4`, `-8`, `-10`, `-11`, `-12`, `-13` and the three `*-pages` specs) do it by running
the shell command in `E2E_SEED_RESET` from the repo root, e.g.
`docker compose -p <project> --env-file <file> -f deploy/docker-compose.yml run --rm api seed -reset`; unset, they
fail. The config runs one worker so no test overlaps a reset; for the same reason, run one Playwright process per
stack at a time.

## Link previews (`flow-13`)

The web server fills the preview tags into the page, so `flow-13` signs in, writes and reads all on
`E2E_STACK_URL` (the other flows use `E2E_DEV_URL`), and is skipped when that address is `ng serve`. The stack's
`BUYGO_SITE_ORIGIN` must be that address, and `E2E_SEED_RESET` must reset that stack.

## Letters and channel messages (`flow-10`)

`flow-10` has two tests. One is for a site without mail and channels, which is what CI runs. The other needs a
stack that sends to `outbox-receiver.mjs`, a stand-in for the mail server and Discord that writes each letter and
post to a file; without `E2E_OUTBOX_DIR` it is skipped.

The stack is a second one (`../../deploy/README.md`「本機的設定」) whose env file, say `/abs/post.env`, also has:

```
APP_ENV=development
BUYGO_DEV_LOGIN=true
BUYGO_SITE_PORT=8040
BUYGO_STORAGE_PORT=8353
DB_PUBLISH_PORT=5462
BUYGO_SITE_ORIGIN=http://localhost:8040
BUYGO_ENV_FILE=/abs/post.env
BUYGO_SMTP_HOST=127.0.0.1
BUYGO_SMTP_PORT=2525
BUYGO_SMTP_USERNAME=e2e
BUYGO_SMTP_PASSWORD=not-a-secret
BUYGO_MAIL_FROM=BuyGo <no-reply@example.com>
BUYGO_DISCORD_WEBHOOKS=true
BUYGO_DISCORD_WEBHOOK_BASE=http://127.0.0.1:9000
```

The API sends without TLS only to its own loopback, so the receiver runs in the API container's network
namespace. From the repo root:

```bash
export BUYGO_ENV_FILE=/abs/post.env
dc="docker compose -p buygo-post --env-file $BUYGO_ENV_FILE -f deploy/docker-compose.yml"
$=dc up --build -d && $=dc run --rm api seed
mkdir -p /abs/outbox
docker run -d --name buygo-post-receiver --network container:$($=dc ps -q api) \
  -v /abs/outbox:/out -v "$PWD/web/e2e/outbox-receiver.mjs:/receiver.mjs:ro" node:26-alpine node /receiver.mjs
```

(`$=dc` splits the words in zsh; in bash write `$dc`.) Whenever the API container is made again, remove the
receiver and start it again. Then, from `web/`, with the three variables of this test:

```bash
export E2E_STACK_URL=http://localhost:8040 E2E_DEV_URL=http://localhost:8040
export E2E_SEED_RESET="$dc run --rm api seed -reset"
export E2E_OUTBOX_DIR=/abs/outbox
export E2E_OUTBOX_DUE="$dc exec -T db psql -U buygo -d buygo -c 'UPDATE notifications SET not_before = now() WHERE done_at IS NULL'"
npx playwright test --project=flows flow-10
```

`E2E_OUTBOX_DUE` makes what waits 10 minutes due; the sending loops still run once a minute, so the test takes
about five minutes. To stop: `docker rm -f buygo-post-receiver && $=dc down -v --rmi local`.

## Writing specs

- `toBeInViewport({ ratio: 1 })` fails on elements with fractional widths (ratio 0.9987 for a fully visible tab);
  compare `getBoundingClientRect()` with a 0.5px tolerance instead.
- `page.mouse.click(x, y)` does not scroll. A spec that clicks a point of the screen (`flow-6`'s timed double
  click) calls `scrollIntoViewIfNeeded()` before it reads the box: a block added above pushes the target off a
  phone's first screen and the click lands on nothing, with no error.
- A loop that reuses one group buy sees whole-group-buy figures (the 收款 block) grow with every pass; write
  the expected numbers from the pass, not as constants.
- What each `flows/*-pages.spec.ts` walks and checks: `../../docs/frontend.md`「測試」.
