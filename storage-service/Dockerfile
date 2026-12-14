FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/storage-service ./cmd/storage

FROM alpine:3.21

RUN apk add --no-cache ca-certificates wget \
    && addgroup -S vaultsync && adduser -S vaultsync -G vaultsync \
    && mkdir -p /srv/distributed-storage \
    && chown -R vaultsync:vaultsync /srv/distributed-storage

COPY --from=builder /out/storage-service /usr/local/bin/storage-service

USER vaultsync
EXPOSE 8090
ENV STORAGE_LISTEN_ADDR=:8090
ENV STORAGE_ROOT=/srv/distributed-storage

ENTRYPOINT ["/usr/local/bin/storage-service"]

