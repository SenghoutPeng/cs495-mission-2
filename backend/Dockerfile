FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/vaultsync-api ./cmd/api \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/vaultsync-migrate ./cmd/migrate

FROM alpine:3.21

RUN apk add --no-cache ca-certificates wget \
    && addgroup -S vaultsync && adduser -S vaultsync -G vaultsync \
    && mkdir -p /app/tmp /app/migrations /app/docs \
    && chown -R vaultsync:vaultsync /app

COPY --from=builder /out/vaultsync-api /usr/local/bin/vaultsync-api
COPY --from=builder /out/vaultsync-migrate /usr/local/bin/vaultsync-migrate

USER vaultsync
WORKDIR /app
EXPOSE 8080
ENV API_LISTEN_ADDR=:8080
ENV UPLOAD_TEMP_DIR=/app/tmp

ENTRYPOINT ["/usr/local/bin/vaultsync-api"]

