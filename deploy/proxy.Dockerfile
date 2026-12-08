# Builds the web app and serves it with Caddy. Build context: web/, plus
# the `apidocs` context (docs/api/), which angular.json reads as ../docs/api.
FROM node:26-alpine AS web
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
COPY --from=apidocs *.md /docs/api/
RUN npm run build

FROM caddy:2.11-alpine
COPY --from=web /app/dist/buygo-web/browser /srv
