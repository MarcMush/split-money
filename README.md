# L'Ardoise

L'Ardoise is a small, open-source web app for sharing bills across families on
multi-day holidays.

L'Ardoise is French for the tab you run up at the bar: it all goes on the slate.

This was completely vibe-coded, use at your own risk.

## Features

- Shared trip links with no accounts or permissions
- Families with members who pay separately, or families that pay together with a member count
- Family checkboxes for event participation, with member details or a member count
- Decimal participation weights for days, meals, and activities
- Bills linked to one or more events
- Exact-cent bill allocation and suggested settlements
- Append-only audit history, soft delete, and restore, plus an editable CSV audit log that can rebuild a trip
- Read-only trip links for guests
- CSV backup download and restore
- SQLite storage and a Docker deployment
- Update status on the About page plus a `/healthz` health check
- English and French interface with a persistent language selector

## Translations

Translations are stored as one JSON catalog per language in
`internal/i18n/locales/`. The current catalogs are `en.json` and `fr.json`.

To add another language:

1. Add `locales/<language-code>.json`.
2. Add the language code to `i18n.init`.
3. Add the language label and behavior to the template or HTTP handlers.

## Run with Docker Compose

`ghcr.io/marcmush/ardoise` is published by CI: `latest` follows `v*` tags,
`edge` follows `master`. Pushing a `v*` tag also creates a GitHub release with
generated notes, which is where the About page's update link points.

```sh
curl -fsSLO https://raw.githubusercontent.com/MarcMush/ardoise/master/docker-compose.yaml
docker compose pull && docker compose up -d
```

Open `http://<server>:28080` and update with the same two commands. Trips live in
the `ardoise-data` volume; with the container stopped, back it up with:

```sh
docker run --rm -v ardoise-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/ardoise.tgz -C /data .
```

Log in to `ghcr.io` first if the package is private. For local development,
`docker compose up --build` builds `compose.yaml` from the checkout.

The image declares a `HEALTHCHECK` that polls `GET /healthz`, which answers
`200 ok` while the SQLite database is reachable and its directory writable, so
`docker compose ps` and `docker ps` show the container as healthy or unhealthy.
A read-only data volume therefore turns the container unhealthy instead of
failing only when someone saves.

## Deploy on Google Cloud

On the always-free `e2-micro` VM, use the boot script and steps in
[deploy/gcp](deploy/gcp/README.md). It adds HTTPS through Caddy and a daily
backup.

## Localized URLs

Localized pages use a language prefix:

- `http://localhost:8080/en`
- `http://localhost:8080/fr`
- `http://localhost:8080/fr/t/<trip-token>`

The root URL selects a language from the saved cookie or browser preferences.

## Run locally

Install Go 1.26 or newer, then:

```sh
go run ./cmd/ardoise
```

The default database is `data/ardoise.db` and the server listens on port
`8080`. Environment variables:

- `DB_PATH`: SQLite database path
- `PORT`: HTTP port
- `PUBLIC_URL`: public origin used in share links, for example `https://ardoise.example.com` (optional; set it when a reverse proxy hides the original host)
- `UPDATE_CHECK`: set to `off` to stop the About page from asking GitHub for the latest release and commit (optional)

Anyone who has a trip link can edit that trip. For private deployments, protect the
service with your reverse proxy or network controls.

## License

MIT License. See [LICENSE](LICENSE).
