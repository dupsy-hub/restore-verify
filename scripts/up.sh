#!/usr/bin/env bash
# Starts the lab: the shop database, the order maker and the S3 storage.
# Makes passwords and certificates the first time and keeps them in work/
# (never committed).
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p work
chmod 700 work

# Any password not made yet is made now, so a lab started by an older version
# of this script gets the new ones too.
touch work/.env
chmod 600 work/.env
add_secret() {
  if ! grep -q "^$1=" work/.env; then
    echo "Making $1 in work/.env"
    echo "$1=$(openssl rand -hex "$2")" >> work/.env
  fi
}
add_secret POSTGRES_PASSWORD 24
add_secret S3_ACCESS_KEY 10
add_secret S3_SECRET_KEY 24
add_secret RESULTS_PASSWORD 24
add_secret GRAFANA_PASSWORD 16
# shellcheck source=/dev/null
source work/.env

# HTTPS for the S3 storage: a small certificate authority (CA) of our own, and a
# certificate for SeaweedFS signed by it. pgBackRest checks it against the CA.
if [[ ! -f work/tls/ca.crt ]]; then
  echo "Making a CA and a certificate in work/tls/"
  mkdir -p work/tls
  (
    cd work/tls
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
      -keyout ca.key -out ca.crt -days 365 -subj "/CN=restore-verify lab CA" 2>/dev/null
    openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
      -keyout seaweedfs.key -out seaweedfs.csr -subj "/CN=seaweedfs" 2>/dev/null
    openssl x509 -req -in seaweedfs.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
      -out seaweedfs.crt -days 365 \
      -extfile <(echo "subjectAltName=DNS:seaweedfs,DNS:localhost,IP:127.0.0.1") 2>/dev/null
    rm -f seaweedfs.csr ca.srl ca.key # the CA key is not needed again
    # The containers run as their own users and must be able to read these.
    chmod 644 ca.crt seaweedfs.crt seaweedfs.key
  )
fi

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

compose build --quiet postgres
compose up -d --wait postgres seaweedfs results
compose up -d orders adminer grafana

weed_shell() { compose exec -T seaweedfs sh -c "echo '$1' | weed shell"; }
if ! weed_shell s3.bucket.list | grep -qw backups; then
  echo "Making the backups bucket"
  weed_shell "s3.bucket.create -name backups" >/dev/null
fi

# The stanza is pgBackRest's place in the bucket for this database. Making it
# again is harmless. Then check that WAL archiving reaches the bucket.
pgbackrest() { compose exec -T -u postgres postgres pgbackrest --stanza=shop "$@"; }
pgbackrest stanza-create --log-level-console=warn
pgbackrest check --log-level-console=warn

echo
echo "The lab is running:"
echo "  Postgres  127.0.0.1:15432, database shop, user postgres"
echo "  S3        http://127.0.0.1:8333 and https://127.0.0.1:8443, bucket backups"
echo "  Passwords work/.env"
echo
echo "In your browser:"
echo "  Database  http://localhost:8080/?pgsql=postgres&username=postgres&db=shop"
echo "            (password: POSTGRES_PASSWORD in work/.env)"
echo "  Backups   http://localhost:8888/buckets/backups/"
echo "  Results   http://localhost:3000  (Grafana; to change it, log in as admin,"
echo "            password GRAFANA_PASSWORD in work/.env)"
echo
compose exec -T postgres psql -U postgres -d shop -c \
  "SELECT count(*) AS orders, max(created_at) AS newest_order FROM orders;"
