# Security policy

## Supported versions

Only the latest commit on the `main` branch is supported. There are no maintained release branches.
Fixes land on `main`; to get one, update your deployment to the new commit.

## Report a vulnerability

Report privately through GitHub: open the repository's **Security** tab, choose **Report a vulnerability**,
and fill in the form. Do not open a public issue, pull request or discussion for a vulnerability, and do
not post details elsewhere before it is fixed.

Please include:

- what the problem is and which part is affected (API method, `/auth/*` route, Caddy rule, deploy script, web page);
- the commit you tested, and whether you used the local stack, a source build or a deployed site;
- steps to reproduce, with the requests or a short script if you have them;
- what an attacker gains (read or change someone's data, take over an account, run code, make the site unavailable);
- your suggestion for a fix, if you have one.

Test only on your own installation. Do not access other people's data on a site you do not run, and use
demo or test data when you can.

## In scope

- Bypassing sign-in, the session cookie, the origin check or access-token rules; acting as another user or role.
- Reading or changing data that the caller's role (user, organizer, group buy or event manager, system administrator) does not allow.
- Injection, cross-site scripting, request forgery, open redirects, and mistakes in the OAuth flows (Discord, LINE, Google).
- Image upload handling: decoding, size and memory limits, storage keys, public read access of the image storage.
- The Caddy rules in `deploy/site.conf` and `deploy/Caddyfile.prod`, the Quadlet units and the deploy, backup and restore scripts
  (leaked secrets, exposed ports, unsafe file permissions).
- Secrets or personal data in the repository, in logs, or in responses.

## Out of scope

- A deployment that was set up against the documentation, for example with the dev login on (see below), or with a weak or reused password.
- Weaknesses that need a stolen device, an already-compromised host or a malicious system administrator.
- Volume attacks (denial of service by sheer traffic). The rate limiter and the upload quota are kept in the memory of each API
  process, so they reset on restart and are looser with several instances; this is documented in `deploy/README.md`.
- Reports from automated scanners without a demonstrated impact, and missing headers that have no effect here.
- Vulnerabilities in a dependency with no way to reach them through BuyGo; report those to the dependency.

## Notes for people who run a site

- Secrets live only in `deploy/.env` (local stack) or `/opt/buygo/deploy/.env` with mode `600` (production). On the production host the deployment scripts also write
  the passwords and keys into the containers' settings files in `/opt/buygo/deploy/env/` (`umask 077`). Secrets are never committed;
  CI runs gitleaks. The backup bucket has its own key and must stay private. The GitHub Actions secrets for deployment hold
  an SSH key and the host's address, not application secrets. Details: [deploy/README.md](deploy/README.md) (Traditional Chinese).
- The dev login (`BUYGO_DEV_LOGIN=true`, only accepted when `APP_ENV=development`) lets anyone sign in as any user, including the
  system administrator. Use it only on your own machine. The API refuses to start with it set to `true` when `APP_ENV` is not `development`; never expose a stack
  that has it on to the internet.
- Set `BUYGO_COOKIE_KEY` (`openssl rand -base64 32`) and keep it identical on every API instance.
- Keep the host's ports 8080, 8443 and 5432 closed to the outside; `deploy/firewall.sh` opens only 80 and 443.

Please give the maintainers a reasonable time to fix a problem before you publish it.
