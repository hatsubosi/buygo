FROM golang:1.27.4-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -o /out/ ./cmd/server ./cmd/migrate ./cmd/seed ./cmd/admin

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/ /usr/local/bin/
EXPOSE 8080
CMD ["server"]
