# ============================================================================
# KutSocial (Go) · Dockerfile
# Build context: KutSocial/GO/  (docker build -f Docker/Dockerfile .)
# ============================================================================
FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/kutsocial .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata ffmpeg
WORKDIR /app
COPY --from=builder /out/kutsocial /usr/local/bin/kutsocial
COPY Docker/config.docker.json /etc/kutsocial/config.json
RUN mkdir -p /data/data /data/uploads
VOLUME ["/data"]
EXPOSE 8094
ENTRYPOINT ["/usr/local/bin/kutsocial"]
CMD ["-config", "/etc/kutsocial/config.json"]
