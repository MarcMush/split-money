# Split Money

Split Money is a small, open-source web app for sharing bills across families on
multi-day holidays.

## Features

- Shared trip links with no accounts or permissions
- Families that pay independently or through one payer
- Decimal participation weights for days, meals, and activities
- Bills linked to one or more events
- Exact-cent bill allocation and suggested settlements
- Append-only audit history, soft delete, and restore
- SQLite storage and a Docker deployment
- English and French interface with a persistent language selector

## Run with Docker Compose

```sh
docker compose up --build
```

Open `http://localhost:8080`.

The `split-money-data` named volume persists the SQLite database across restarts.

## Run locally

Install Go 1.26 or newer, then:

```sh
go run ./cmd/split-money
```

The default database is `data/split-money.db` and the default address is `:8080`.
Environment variables:

- `DB_PATH`: SQLite database path
- `ADDRESS`: HTTP listen address

Anyone who has a trip link can edit that trip. For private deployments, protect the
service with your reverse proxy or network controls.

## License

MIT License. See [LICENSE](LICENSE).
