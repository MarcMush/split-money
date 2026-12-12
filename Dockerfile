FROM golang:1.26-alpine AS build

WORKDIR /src
ARG VERSION=dev
ARG COMMIT=
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/ardoise ./cmd/ardoise

FROM alpine:3.21

RUN addgroup -S ardoise && adduser -S -G ardoise ardoise
WORKDIR /app
COPY --from=build /out/ardoise /app/ardoise

RUN mkdir -p /app/data && chown -R ardoise:ardoise /app
USER ardoise
EXPOSE 8080
ENV DB_PATH=/app/data/ardoise.db
ENV PORT=8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${PORT:-8080}/healthz" || exit 1

CMD ["/app/ardoise"]
