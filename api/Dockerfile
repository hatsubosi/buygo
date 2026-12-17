FROM golang:1.27.4-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -o /out/ ./cmd/server ./cmd/migrate ./cmd/seed ./cmd/admin

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/ /usr/local/bin/
# Converting uploaded images needs up to 240 MB for a moment (webpconv); without
# a limit Go lets its memory grow to twice what is in use. A soft limit.
ENV GOMEMLIMIT=512MiB
EXPOSE 8080
CMD ["server"]
