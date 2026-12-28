#!/usr/bin/env bash
# Backs up the shop database with pg_dump and uploads the file to the backups
# bucket, under pgdump/. Needs the lab to be running (scripts/up.sh).
set -euo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=/dev/null
source work/.env
s3=http://127.0.0.1:8333/backups
s3_call() {
  curl -sS --fail --aws-sigv4 "aws:amz:us-east-1:s3" \
    --user "$S3_ACCESS_KEY:$S3_SECRET_KEY" "$@"
}

name="shop-$(date -u +%Y%m%dT%H%M%SZ).dump"
file="work/$name"
trap 'rm -f "$file"' EXIT

echo "Dumping the shop database"
# -Fc: PostgreSQL's own compressed format, which pg_restore reads.
docker compose --env-file work/.env exec -T postgres \
  pg_dump -U postgres -d shop -Fc > "$file"

# A dump that pg_restore cannot list is broken: stop before uploading it.
docker compose --env-file work/.env exec -T postgres pg_restore --list < "$file" >/dev/null

echo "Uploading $name ($(du -h "$file" | cut -f1))"
s3_call -T "$file" "$s3/pgdump/$name" >/dev/null

echo
echo "Backups in the bucket:"
s3_call "$s3?list-type=2&prefix=pgdump/" | python3 -c '
import sys, xml.etree.ElementTree as ET
ns = {"s3": "http://s3.amazonaws.com/doc/2006-03-01/"}
for item in ET.parse(sys.stdin).getroot().findall("s3:Contents", ns):
    key, size = item.find("s3:Key", ns).text, item.find("s3:Size", ns).text
    print(f"  {key}  {int(size):>8} bytes")
'
