FROM golang:1.27.5-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -o /out/ ./cmd/server ./cmd/migrate ./cmd/seed ./cmd/admin
# The licenses of the modules built in ask for their notices to come along.
RUN go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/... | sort -u | \
    while read -r module dir; do \
      mkdir -p "/licenses/$module" && \
      find "$dir" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' \) \
        -exec cp {} "/licenses/$module/" \; ; \
    done && \
    mkdir /licenses/go && cp /usr/local/go/LICENSE /licenses/go/

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/ /usr/local/bin/
COPY --from=builder /licenses/ /usr/share/licenses/buygo/
# Converting uploaded images needs up to 240 MB for a moment (webpconv); without
# a limit Go lets its memory grow to twice what is in use. A soft limit.
ENV GOMEMLIMIT=512MiB
EXPOSE 8080
CMD ["server"]
