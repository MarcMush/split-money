#!/bin/bash
# Boot script for a Compute Engine e2-micro VM.
#
# It installs Docker, writes the compose file and a Caddy reverse proxy, then
# starts Split Money. It also installs a daily backup timer.
#
# It runs on every boot, so it repairs the public URL when the ephemeral IP
# changes. Pass settings as instance metadata; see deploy/gcp/README.md.
#
#   public-host   full hostname to serve (default: <ip with dashes>.<dns-suffix>)
#   dns-suffix    sslip.io (default) or nip.io
#   image         container image (default: ghcr.io/marcmush/split-money:edge)
#   backup-bucket Cloud Storage bucket for backups (default: local only)
#   acme-email    contact address for Let's Encrypt (optional)
set -euo pipefail

exec > >(tee -a /var/log/split-money-setup.log) 2>&1

APP_DIR=/opt/split-money
BACKUP_DIR=/var/backups/split-money
META=http://metadata.google.internal/computeMetadata/v1/instance

meta() {
	curl -fsS --retry 10 --retry-connrefused --retry-delay 2 \
		-H 'Metadata-Flavor: Google' "$META/attributes/$1" 2>/dev/null || true
}

log() { printf '== %s\n' "$*"; }

log "Install packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ca-certificates curl jq

if ! command -v docker >/dev/null 2>&1; then
	log "Install Docker"
	curl -fsSL https://get.docker.com | sh
fi
systemctl enable --now docker

log "Read settings"
IP=$(curl -fsS --retry 10 --retry-connrefused --retry-delay 2 \
	-H 'Metadata-Flavor: Google' \
	"$META/network-interfaces/0/access-configs/0/external-ip")

PUBLIC_HOST=$(meta public-host)
DNS_SUFFIX=$(meta dns-suffix)
DNS_SUFFIX=${DNS_SUFFIX:-sslip.io}
if [ -z "$PUBLIC_HOST" ]; then
	PUBLIC_HOST="$(printf '%s' "$IP" | tr '.' '-').${DNS_SUFFIX}"
fi

IMAGE=$(meta image)
IMAGE=${IMAGE:-ghcr.io/marcmush/split-money:edge}
BACKUP_BUCKET=$(meta backup-bucket)
ACME_EMAIL=$(meta acme-email)

log "Public URL: https://$PUBLIC_HOST"

mkdir -p "$APP_DIR" "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

# Settings for docker compose. It reads .env from the project directory.
cat >"$APP_DIR/.env" <<EOF
PUBLIC_HOST=$PUBLIC_HOST
PUBLIC_URL=https://$PUBLIC_HOST
IMAGE=$IMAGE
BACKUP_BUCKET=$BACKUP_BUCKET
EOF
chmod 600 "$APP_DIR/.env"

cat >"$APP_DIR/docker-compose.yaml" <<'EOF'
services:
  split-money:
    image: ${IMAGE}
    restart: unless-stopped
    environment:
      DB_PATH: /app/data/split-money.db
      PORT: "8080"
      PUBLIC_URL: ${PUBLIC_URL}
    volumes:
      - split-money-data:/app/data
    networks: [web]
    security_opt:
      - no-new-privileges:true

  caddy:
    image: caddy:2-alpine
    restart: unless-stopped
    depends_on: [split-money]
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy-data:/data
      - caddy-config:/config
    networks: [web]
    security_opt:
      - no-new-privileges:true

networks:
  web:

volumes:
  split-money-data:
    name: split-money-data
  caddy-data:
    name: caddy-data
  caddy-config:
    name: caddy-config
EOF

if [ -n "$ACME_EMAIL" ]; then
	printf '{\n\temail %s\n}\n\n' "$ACME_EMAIL" >"$APP_DIR/Caddyfile"
else
	: >"$APP_DIR/Caddyfile"
fi
cat >>"$APP_DIR/Caddyfile" <<EOF
$PUBLIC_HOST {
	encode zstd gzip
	reverse_proxy split-money:8080
}
EOF

# The database runs in WAL mode, so stop the app before the copy.
cat >"$APP_DIR/backup.sh" <<'EOF'
#!/bin/bash
# Daily backup: a tar.gz of the data volume, then an upload to Cloud Storage.
set -euo pipefail

cd /opt/split-money
# shellcheck disable=SC1091
. ./.env

BACKUP_DIR=/var/backups/split-money
STAMP=$(date -u +%Y%m%dT%H%M%SZ)
FILE="split-money-$STAMP.tgz"
mkdir -p "$BACKUP_DIR"

restart() { docker compose start split-money >/dev/null 2>&1 || true; }
trap restart EXIT

docker compose stop split-money >/dev/null
docker run --rm --network none \
	-v split-money-data:/data:ro -v "$BACKUP_DIR":/backup \
	alpine:3.21 tar czf "/backup/$FILE" -C /data .
restart
trap - EXIT

echo "backup: $BACKUP_DIR/$FILE ($(du -h "$BACKUP_DIR/$FILE" | cut -f1))"

# Keep two weeks of copies on the VM.
find "$BACKUP_DIR" -name 'split-money-*.tgz' -mtime +14 -delete

if [ -z "${BACKUP_BUCKET:-}" ]; then
	echo "backup: no bucket set, kept on the VM only"
	exit 0
fi

# Upload with the instance service account. This needs the storage-rw scope.
TOKEN=$(curl -fsS -H 'Metadata-Flavor: Google' \
	'http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token' |
	jq -r .access_token)
curl -fsS -X POST \
	-H "Authorization: Bearer $TOKEN" \
	-H 'Content-Type: application/gzip' \
	--data-binary "@$BACKUP_DIR/$FILE" \
	"https://storage.googleapis.com/upload/storage/v1/b/$BACKUP_BUCKET/o?uploadType=media&name=$FILE" \
	>/dev/null
echo "backup: uploaded gs://$BACKUP_BUCKET/$FILE"
EOF
chmod 700 "$APP_DIR/backup.sh"

cat >/etc/systemd/system/split-money-backup.service <<'EOF'
[Unit]
Description=Back up Split Money

[Service]
Type=oneshot
ExecStart=/opt/split-money/backup.sh
EOF

cat >/etc/systemd/system/split-money-backup.timer <<'EOF'
[Unit]
Description=Daily Split Money backup

[Timer]
OnCalendar=*-*-* 03:30:00 UTC
RandomizedDelaySec=300
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl daemon-reload
systemctl enable --now split-money-backup.timer

log "Start the app"
cd "$APP_DIR"
docker compose up -d --remove-orphans
docker pull -q alpine:3.21 >/dev/null

log "Done. Waiting for the first certificate can take a minute."
