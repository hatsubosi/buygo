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
  stack beside the default one: `../../deploy/README.md`「設定」.
- Beside an API already on :8080 (possibly built from older code): `createdb` a scratch database,
  `go run ./cmd/migrate up` into it, run the API with `PORT=8081 BUYGO_SITE_ORIGIN=http://localhost:4201`,
  `ng serve --port 4201 --proxy-config <copy of proxy.conf.json pointing at 8081>`, and set both addresses to :4201.
- A deployed site: `BASE_URL=https://<domain> npm run e2e` runs only `smoke.spec.ts` (no login, no writes). Add
  `SITE_PROXY=cloudflare` to expect a `cf-ray` header, `LOGINS=google` when not all three logins are on.
  Rehearsal stack: `../../deploy/README.md`「在本機演練」.

## Seed reset

The specs that write (`flow-2`, `-3`, `-4`, `-8` and the three `*-pages` specs) first reset the database by running
the shell command in `E2E_SEED_RESET` from the repo root, e.g.
`docker compose -p <project> --env-file <file> -f deploy/docker-compose.yml run --rm api seed -reset`; unset, they
fail. The config runs one worker so no test overlaps a reset; for the same reason, run one Playwright process per
stack at a time.

## Writing specs

- `toBeInViewport({ ratio: 1 })` fails on elements with fractional widths (ratio 0.9987 for a fully visible tab);
  compare `getBoundingClientRect()` with a 0.5px tolerance instead.
- `page.mouse.click(x, y)` does not scroll. A spec that clicks a point of the screen (`flow-6`'s timed double
  click) calls `scrollIntoViewIfNeeded()` before it reads the box: a block added above pushes the target off a
  phone's first screen and the click lands on nothing, with no error.
- A loop that reuses one group buy sees whole-group-buy figures (the 收款 block) grow with every pass; write
  the expected numbers from the pass, not as constants.
- What each `flows/*-pages.spec.ts` walks and checks: `../../docs/frontend.md`「測試」.
