#!/usr/bin/env bash
# Starts the lab: the shop database, the order maker and the S3 storage.
# Makes new passwords the first time and keeps them in work/ (never committed).
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p work
chmod 700 work

if [[ ! -f work/.env ]]; then
  echo "Making passwords in work/"
  (
    umask 077
    {
      echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)"
      echo "S3_ACCESS_KEY=$(openssl rand -hex 10)"
      echo "S3_SECRET_KEY=$(openssl rand -hex 24)"
    } > work/.env
  )
fi
# shellcheck source=/dev/null
source work/.env

# SeaweedFS reads its S3 keys from a file. One user, allowed everything.
(
  umask 077
  cat > work/s3.json <<JSON
{
  "identities": [
    {
      "name": "backup",
      "credentials": [{"accessKey": "$S3_ACCESS_KEY", "secretKey": "$S3_SECRET_KEY"}],
      "actions": ["Admin", "Read", "Write", "List", "Tagging"]
    }
  ]
}
JSON
)
# The SeaweedFS container runs as its own user and must be able to read it.
chmod 644 work/s3.json

compose() { docker compose --env-file work/.env "$@"; }

compose up -d --wait postgres seaweedfs
compose up -d orders adminer

weed_shell() { compose exec -T seaweedfs sh -c "echo '$1' | weed shell"; }
if ! weed_shell s3.bucket.list | grep -qw backups; then
  echo "Making the backups bucket"
  weed_shell "s3.bucket.create -name backups" >/dev/null
fi

echo
echo "The lab is running:"
echo "  Postgres  127.0.0.1:15432, database shop, user postgres"
echo "  S3        http://127.0.0.1:8333, bucket backups"
echo "  Passwords work/.env"
echo
echo "In your browser:"
echo "  Database  http://localhost:8080/?pgsql=postgres&username=postgres&db=shop"
echo "            (password: POSTGRES_PASSWORD in work/.env)"
echo "  Backups   http://localhost:8888/buckets/backups/"
echo
compose exec -T postgres psql -U postgres -d shop -c \
  "SELECT count(*) AS orders, max(created_at) AS newest_order FROM orders;"
