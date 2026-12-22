# The buygo-web image: the web build served by Caddy. Build context: web/,
# plus two named contexts:
#   apidocs  docs/api/, which angular.json reads as ../docs/api
#   deploy   this folder, for the Caddy files and the host's scripts
# From the repo root:
#   docker build -f deploy/proxy.Dockerfile --build-context apidocs=docs/api --build-context deploy=deploy web
FROM node:26-alpine AS web
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
COPY --from=apidocs *.md /docs/api/
RUN npm run build

FROM caddy:2.11-alpine
COPY --from=deploy Caddyfile.prod /etc/caddy/Caddyfile
COPY --from=deploy site.conf /etc/caddy/site.conf
COPY --from=web /app/dist/buygo-web/browser /srv
# The licenses of the bundled packages ask for their notices to come along.
COPY --from=web /app/dist/buygo-web/3rdpartylicenses.txt /srv/
# The host's scripts and units of this version. Caddy never reads them: the
# host's ci-entry.sh copies them out when it deploys this image (README.md).
COPY --from=deploy ci-entry.sh lib.sh deploy.sh check-settings.sh backup.sh restore.sh restore-images.sh prune-images.sh status.sh cloudflare-ips.txt /buygo/deploy/
COPY --from=deploy quadlet/ /buygo/deploy/quadlet/
