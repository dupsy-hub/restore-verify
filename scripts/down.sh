#!/usr/bin/env bash
# Removes the lab: its containers, the database, the stored backups, the
# passwords and the certificates. Nothing is kept.
set -euo pipefail
cd "$(dirname "$0")/.."

# The passwords are needed only to read the compose file, so any value works.
POSTGRES_PASSWORD=unused S3_ACCESS_KEY=unused S3_SECRET_KEY=unused \
  RESULTS_PASSWORD=unused GRAFANA_PASSWORD=unused \
  docker compose down --volumes --remove-orphans
rm -rf work/.env work/s3.json work/tls
echo "The lab is removed"
