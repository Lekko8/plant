# syntax=docker/dockerfile:1

# Этап сборки: исходники и Go-тулчейн остаются только здесь
FROM golang:1.27-alpine AS builder
WORKDIR /src

ARG VERSION=1.0.0-demo

# Сначала копируем go.mod/go.sum для использования кэша слоёв
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/plant .

# Этап запуска: только статический бинарник и минимальные runtime-зависимости
FROM alpine:3

# hadolint ignore=DL3018
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /out/plant /app/plant

# Непривилегированный пользователь: приложению не нужен root
USER nobody

ENV HTTP_ADDR=:8080
ENV HTTPS_ADDR=:8443
EXPOSE 8080 8443

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/ping || exit 1

ENTRYPOINT ["/app/plant"]
