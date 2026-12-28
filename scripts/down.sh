#!/usr/bin/env bash
# Removes the lab: its containers, the database, the stored backups and the
# passwords. Nothing is kept.
set -euo pipefail
cd "$(dirname "$0")/.."

# The passwords are needed only to read the compose file, so any value works.
POSTGRES_PASSWORD=unused docker compose down --volumes --remove-orphans
rm -f work/.env work/s3.json
echo "The lab is removed"
