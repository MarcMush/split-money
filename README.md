# Split Money

Split Money is a small, open-source web app for sharing bills across families on
multi-day holidays.

This was completely vibe-coded, use at your own risk.

## Features

- Shared trip links with no accounts or permissions
- Families with members who pay separately, or families that pay together with a member count
- Family checkboxes for event participation, with member details or a member count
- Decimal participation weights for days, meals, and activities
- Bills linked to one or more events
- Exact-cent bill allocation and suggested settlements
- Append-only audit history, soft delete, and restore
- SQLite storage and a Docker deployment
- English and French interface with a persistent language selector

## Translations

Translations are stored as one JSON catalog per language in
`internal/i18n/locales/`. The current catalogs are `en.json` and `fr.json`.

To add another language:

1. Add `locales/<language-code>.json`.
2. Add the language code to `i18n.init`.
3. Add the language label and behavior to the template or HTTP handlers.

## Deploy from the published image (server)

Images are published to GitHub Container Registry as
`ghcr.io/marcmush/split-money`:

- `latest` — the newest release (a `v*` tag), the version to deploy
- `1.2.3`, `1.2` — release versions, for pinning or rollback
- `edge` — the newest commit on `master`
- `sha-<commit>` — every published build

The image is built for `linux/amd64`. Docker Compose v2 is required. The server
needs no source checkout and no build step: only `docker-compose.yml`.

The first `latest` appears after the first release. Until then the deployment
file cannot pull it, so publish a release or point `image:` at `:edge`.

1. Copy the deployment file to the server:

   ```sh
   curl -fsSLO https://raw.githubusercontent.com/MarcMush/split-money/master/docker-compose.yml
   ```

2. Packages published with `GITHUB_TOKEN` are private by default. Either make
   the package public (GitHub profile → Packages → `split-money` → Package
   settings → Change visibility), or log in once with a GitHub token that has
   the `read:packages` scope:

   ```sh
   echo $TOKEN | docker login ghcr.io -u <github-user> --password-stdin
   ```

3. Pull and start it, then open `http://<server>:28080`:

   ```sh
   docker compose pull && docker compose up -d
   ```

   The `docker-compose` standalone binary works the same way.

### Updating and rolling back

Releases move `latest`. Tag a commit on `master`, then pull on the server:

```sh
git tag v1.2.0 && git push origin v1.2.0
# on the server
docker compose pull && docker compose up -d
```

Pushes to `master` update `edge` but never move `latest`. To pin one build,
set `image:` to a version or commit tag instead of `latest`, for example
`ghcr.io/marcmush/split-money:1.2.0` or `...:sha-1a2b3c4`.

### Where the data lives

The database is `/app/data/split-money.db` inside the container, stored in the
named volume `split-money-data` mounted at `/app/data`. Trips survive
`docker compose down` and redeploys; `docker compose down -v` deletes the volume.

Back up with the container stopped so the SQLite WAL is consistent:

```sh
docker compose stop
docker run --rm -v split-money-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/split-money-$(date +%F).tar.gz -C /data .
docker compose start
```

Restore:

```sh
docker compose stop
docker run --rm -v split-money-data:/data -v "$PWD":/backup alpine \
  sh -c 'find /data -mindepth 1 -delete && tar xzf /backup/split-money-YYYY-MM-DD.tar.gz -C /data'
docker compose start
```

There is no healthcheck in the deployment file because the app exposes no
health endpoint.

## Development and releases

- Work on short-lived branches and open a pull request against `master`.
  Pull requests run `go build`, `go vet` and `go test`.
- Merging to `master` publishes `edge` and a `sha-<commit>` image.
- A `v*` tag publishes `1.2.3`, `1.2`, `latest` and the `sha-<commit>` image.

## Run locally from source (Docker)

```sh
docker compose up --build
```

This uses `compose.yaml`, which builds from the current checkout and
bind-mounts `./data`. Open `http://localhost:28080`.

Compose prefers `compose.yaml` over `docker-compose.yml` when both are present,
so on a development machine plain `docker compose up --build` keeps using the
local build.

## Localized URLs

Localized pages use a language prefix:

- `http://localhost:8080/en`
- `http://localhost:8080/fr`
- `http://localhost:8080/fr/t/<trip-token>`

The root URL selects a language from the saved cookie or browser preferences.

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
