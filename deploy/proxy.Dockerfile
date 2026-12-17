# The buygo-web image: the web build served by Caddy. Build context: web/,
# plus two named contexts:
#   apidocs  docs/api/, which angular.json reads as ../docs/api
#   deploy   this folder, for the Caddy files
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
