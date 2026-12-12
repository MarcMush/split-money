# Deploy Split Money on Google Cloud

This runs Split Money on the always-free `e2-micro` VM, with HTTPS and a daily
backup. The cost stays at $0 while you stay inside the free limits.

## What you get

- One `e2-micro` VM (2 shared vCPU, 1 GB RAM) in `us-west1`, `us-central1` or
  `us-east1`, with a 30 GB standard disk.
- Caddy as a reverse proxy. It gets a free certificate from Let's Encrypt.
- A daily backup of the database at 03:30 UTC, kept on the VM and, if you set
  it up, in a Cloud Storage bucket.
- About 1 GB of free outbound traffic per month. One family trip uses much less.

The script `startup.sh` builds all of this when the VM boots. It uses instance
metadata for settings, and it runs again on every boot.

## 1. Sign up

1. Make a Google Cloud project: <https://console.cloud.google.com/projectcreate>.
2. Link a billing account. New accounts get $300 of credit for **90 days**.
   The credit is not monthly.
3. Install the `gcloud` tool on your computer and log in:

   ```sh
   gcloud auth login
   gcloud config set project YOUR_PROJECT_ID
   ```

## 2. Open the ports

```sh
gcloud compute firewall-rules create split-money-web \
  --allow=tcp:80,tcp:443 \
  --target-tags=split-money-web \
  --source-ranges=0.0.0.0/0 \
  --description="Split Money web traffic"
```

## 3. Make a backup bucket (recommended)

```sh
export BUCKET="$(gcloud config get-value project)-split-money-backups"

gcloud storage buckets create "gs://$BUCKET" \
  --location=us-west1 \
  --uniform-bucket-level-access

gcloud storage buckets update "gs://$BUCKET" \
  --lifecycle-file=deploy/gcp/lifecycle.json
```

The lifecycle file deletes backups after 90 days. A few megabytes of storage
stays inside the 5 GB free tier.

## 4. Start the VM

Run this from the root of the repository:

```sh
gcloud compute instances create split-money \
  --zone=us-west1-b \
  --machine-type=e2-micro \
  --image-family=debian-12 \
  --image-project=debian-cloud \
  --boot-disk-size=30GB \
  --boot-disk-type=pd-standard \
  --tags=split-money-web \
  --scopes=storage-rw \
  --metadata=backup-bucket="$BUCKET" \
  --metadata-from-file=startup-script=deploy/gcp/startup.sh
```

Two settings matter for the free tier:

- `--boot-disk-type=pd-standard`: the default `pd-balanced` disk is not free.
- No reserved IP address: a static IP costs about $3.65 per month. The default
  address is free but can change when you stop and start the VM (§7).

The container image comes from GitHub. The package is public, so no login is
needed. If a pull fails with `unauthorized`, check the package visibility at
<https://github.com/MarcMush/split-money/pkgs/container/split-money>.

## 5. Open the app

```sh
gcloud compute instances describe split-money \
  --zone=us-west1-b \
  --format='get(networkInterfaces[0].accessConfigs[0].natIP)'
```

The address looks like `https://34-23-12-8.sslip.io`. `sslip.io` is a free DNS
service: it sends that name to `34.23.12.8`, so Let's Encrypt can issue a
certificate without you buying a domain. It can take a minute after the boot.

Check that it works:

```sh
curl -fsS "https://34-23-12-8.sslip.io/healthz"
```

`ok` means the app and the database are healthy. If you see a certificate
error, wait and retry: `sslip.io` sometimes hits the Let's Encrypt rate limit.
To switch to `nip.io`, which has a separate limit:

```sh
gcloud compute instances add-metadata split-money --zone=us-west1-b \
  --metadata=dns-suffix=nip.io
gcloud compute instances reset split-money --zone=us-west1-b
```

With your own domain, point an `A` record at the VM and set `public-host`:

```sh
gcloud compute instances add-metadata split-money --zone=us-west1-b \
  --metadata=public-host=split.example.com \
  --metadata=acme-email=you@example.com
gcloud compute instances reset split-money --zone=us-west1-b
```

## 6. Set a budget alert

The trial cannot bill you. After you upgrade, a limit stops nothing by itself:

```sh
gcloud billing budgets create \
  --billing-account=YOUR_BILLING_ACCOUNT_ID \
  --display-name=split-money \
  --budget-amount=1USD \
  --threshold-rule=percent=0.5 \
  --threshold-rule=percent=1.0
```

## 7. Update Split Money

```sh
gcloud compute ssh split-money --zone=us-west1-b --command \
  'cd /opt/split-money && sudo docker compose pull && sudo docker compose up -d'
```

`edge` follows the `master` branch. `latest` is the newest release. To pin a
release, set the metadata `image` to its version tag, for example
`ghcr.io/marcmush/split-money:0.0.4`.

A stop and start of the VM can change the public address. Run this to repair
the settings, or reset the VM, which does the same:

```sh
gcloud compute instances reset split-money --zone=us-west1-b
```

## 8. Backups

The timer `/etc/systemd/system/split-money-backup.timer` runs every day. The
script stops the app for a second, because SQLite writes to a log file in WAL
mode, then copies the whole data directory.

```sh
# The recent runs
gcloud compute ssh split-money --zone=us-west1-b --command \
  'systemctl list-timers split-money-backup.timer; sudo journalctl -u split-money-backup -n 20'

# The copies on the VM
gcloud compute ssh split-money --zone=us-west1-b --command \
  'sudo ls -lh /var/backups/split-money'

# The copies in the bucket
gcloud storage ls "gs://$BUCKET"
```

The app also has a CSV backup in its own interface, per trip.

To restore a backup on the VM:

```sh
sudo systemctl stop split-money-backup.timer   # optional, avoids a clash
sudo docker compose -f /opt/split-money/docker-compose.yaml stop split-money
sudo docker run --rm -v split-money-data:/data \
  -v /var/backups/split-money:/backup alpine sh -c \
  'rm -f /data/*-wal /data/*-shm && tar xzf /backup/split-money-STAMP.tgz -C /data'
sudo docker compose -f /opt/split-money/docker-compose.yaml start split-money
```

## 9. Costs and the trial

| Item | Free per month | Notes |
| --- | --- | --- |
| `e2-micro` VM | 744 hours | Only in `us-west1`, `us-central1`, `us-east1` |
| Standard disk | 30 GB | `pd-standard` only |
| Outbound traffic | 1 GB | Family use is far below this |
| Cloud Storage | 5 GB | Backups are a few MB |
| Static IP | not free | $3.65 per month, skip it |

The $300 credit lasts 90 days. Before it ends, upgrade the billing account to a
paid account. Otherwise Google stops the VM. On a paid account the items above
stay free, and you pay only for what goes above them.

## Change the settings

All settings are instance metadata. Change one, then reset the VM:

```sh
gcloud compute instances add-metadata split-money --zone=us-west1-b \
  --metadata=backup-bucket=MY_BUCKET
```

| Key | Meaning |
| --- | --- |
| `image` | Container image, default `ghcr.io/marcmush/split-money:edge` |
| `public-host` | Full hostname to serve |
| `dns-suffix` | `sslip.io` (default) or `nip.io` |
| `backup-bucket` | Bucket for backups, default none |
| `acme-email` | Contact address for Let's Encrypt |

Boot logs: `sudo tail -f /var/log/split-money-setup.log`.

## Delete everything

```sh
gcloud compute instances delete split-money --zone=us-west1-b
gcloud compute firewall-rules delete split-money-web
gcloud storage rm -r "gs://$BUCKET"
```

## How the pieces connect

```
Internet -> Caddy (:80, :443) -> split-money (:8080, internal network only)
                                 |
                                 +-> volume split-money-data -> /app/data/split-money.db
```

Caddy keeps certificates in the `caddy-data` volume, so a restart does not ask
for a new certificate.
