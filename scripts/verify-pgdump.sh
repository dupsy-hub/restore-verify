#!/usr/bin/env bash
# Restores the newest pg_dump backup into a throwaway database and checks it.
# Needs the lab to be running (scripts/up.sh). Exits 0 on PASS, 1 on FAIL.
set -euo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=/dev/null
source work/.env
export S3_ACCESS_KEY S3_SECRET_KEY
export RESULTS_URL="postgres://postgres:$RESULTS_PASSWORD@127.0.0.1:15433/results" # for Grafana

go run . pgdump "$@"
