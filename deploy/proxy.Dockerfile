# Builds the web app and serves it with Caddy. Build context: web/.
FROM node:22-alpine AS web
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM caddy:2.11-alpine
COPY --from=web /app/dist/buygo-web/browser /srv
