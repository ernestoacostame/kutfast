# ============================================================================
# KutFast (Go) · Dockerfile
# Build context: KutFast/GO/  (docker build -f Docker/Dockerfile .)
# ============================================================================
FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/kutfast .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/kutfast /usr/local/bin/kutfast
COPY Docker/config.docker.json /etc/kutfast/config.json
RUN mkdir -p /data
VOLUME ["/data"]
EXPOSE 8091
ENTRYPOINT ["/usr/local/bin/kutfast"]
CMD ["-config", "/etc/kutfast/config.json"]
