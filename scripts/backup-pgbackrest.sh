#!/usr/bin/env bash
# Makes a full pgBackRest backup of the shop database to the backups bucket,
# under pgbackrest/, then shows every backup pgBackRest knows about.
# Needs the lab to be running (scripts/up.sh).
set -euo pipefail
cd "$(dirname "$0")/.."

pgbackrest() {
  docker compose --env-file work/.env exec -T -u postgres postgres \
    pgbackrest --stanza=shop "$@"
}

echo "Making a full backup"
pgbackrest backup --type=full --log-level-console=warn

echo
pgbackrest info
