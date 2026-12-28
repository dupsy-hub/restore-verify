#!/usr/bin/env bash
# Breaks backups on purpose and proves restore-verify says FAIL, with the right
# reason, for each one. A checker that always says PASS would prove nothing.
#
# The bad pg_dump files go under drills/ in the bucket, never pgdump/. The
# missing-WAL case damages the newest pgBackRest backup, so the drill ends with
# a new full backup, and proves it passes. Needs the lab to be running
# (scripts/up.sh). Exits 0 only if every bad backup was caught and the repair
# passes.
set -euo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=/dev/null
source work/.env
export S3_ACCESS_KEY S3_SECRET_KEY
export RESULTS_URL="postgres://postgres:$RESULTS_PASSWORD@127.0.0.1:15433/results" # for Grafana

compose() { docker compose --env-file work/.env "$@"; }
pgbackrest() { compose exec -T -u postgres postgres pgbackrest --stanza=shop "$@"; }
s3() {
  curl -sS --fail --aws-sigv4 "aws:amz:us-east-1:s3" \
    --user "$S3_ACCESS_KEY:$S3_SECRET_KEY" "$@"
}
s3_keys() { # every key under a prefix, one per line
  s3 "http://127.0.0.1:8333/backups?list-type=2&prefix=$1" | python3 -c '
import sys, xml.etree.ElementTree as ET
ns = {"s3": "http://s3.amazonaws.com/doc/2006-03-01/"}
for key in ET.parse(sys.stdin).getroot().iterfind("s3:Contents/s3:Key", ns):
    print(key.text)
'
}
s3_delete_prefix() {
  local key
  for key in $(s3_keys "$1"); do
    s3 -X DELETE "http://127.0.0.1:8333/backups/$key" >/dev/null
  done
}

# Builds the tool once, so each case only measures the restore.
go build -o work/restore-verify .

# Makes a pg_dump of the shop with extra pg_dump options and uploads it as the
# newest file under drills/<case>/.
upload_dump() {
  local case=$1 file
  shift
  file="work/drill-$case.dump"
  compose exec -T postgres pg_dump -U postgres -d shop -Fc "$@" > "$file"
  upload "$case" "$file"
}
upload() {
  local case=$1 file=$2
  s3 -T "$file" "http://127.0.0.1:8333/backups/drills/$case/shop-$(date -u +%Y%m%dT%H%M%SZ).dump" >/dev/null
  rm -f "$file"
}

results=()
caught=0
# expect_fail CASE REASON COMMAND...: the command must fail (exit 1) and print
# REASON (an extended regular expression).
expect_fail() {
  local case=$1 reason=$2 log status=0
  shift 2
  log="work/drill-$case.log"
  echo
  echo "=== $case"
  "$@" > "$log" 2>&1 || status=$?
  grep -E '^(Backup|FAIL|PASS|ERROR|RESULT)' "$log" | sed 's/^/    /' || true
  if [[ $status -eq 1 ]] && grep -Eq "$reason" "$log"; then
    results+=("caught      $case")
    caught=$((caught + 1))
  else
    results+=("NOT CAUGHT  $case (exit $status, expected a FAIL matching: $reason)")
  fi
}

echo "Breaking backups on purpose. Each one must FAIL."
s3_delete_prefix drills/

# 1. The backup job wrote nothing.
: > work/drill-empty.dump
upload empty work/drill-empty.dump
expect_fail empty "the backup is empty" \
  work/restore-verify pgdump -prefix drills/empty/

# 2. The file was cut short: half of a real dump.
compose exec -T postgres pg_dump -U postgres -d shop -Fc > work/drill-full.dump
head -c "$(($(stat -c %s work/drill-full.dump) / 2))" work/drill-full.dump > work/drill-corrupted.dump
rm -f work/drill-full.dump
upload corrupted work/drill-corrupted.dump
expect_fail corrupted "pg_restore" \
  work/restore-verify pgdump -prefix drills/corrupted/

# 3. Someone added --schema-only to the backup job: tables, but no rows.
upload_dump schema-only --schema-only
expect_fail schema-only "FAIL +there are at least 1000 orders" \
  work/restore-verify pgdump -prefix drills/schema-only/

# 4. The backup is fine, but older than the rule allows. The rule here is
# 30 seconds, and the check runs 35 seconds after the dump.
sed 's/max_age: 1h/max_age: 30s/' checks.yaml > work/drill-strict-checks.yaml
upload_dump too-old
echo
echo "    (waiting 35 seconds, so the dump is older than the 30-second rule)"
sleep 35
expect_fail too-old "FAIL +newest data is recent enough" \
  work/restore-verify pgdump -prefix drills/too-old/ -checks work/drill-strict-checks.yaml

# 5. A WAL file that the newest pgBackRest backup needs has gone missing.
pgbackrest backup --type=full --log-level-console=warn
wal=$(pgbackrest info --output=json | python3 -c '
import json, sys
print(json.load(sys.stdin)[0]["backup"][-1]["archive"]["start"])')
s3_delete_prefix "pgbackrest/archive/shop/18-1/${wal:0:16}/$wal"
echo
echo "    (deleted WAL file $wal from the bucket)"
expect_fail missing-wal "could not start server" \
  work/restore-verify pgbackrest

echo
echo "Repairing: a new full backup, and the drill files removed"
pgbackrest backup --type=full --log-level-console=warn
s3_delete_prefix drills/

# A repair is only done once it is proven: the new backup must PASS.
echo
echo "=== repaired"
repaired=0
work/restore-verify pgbackrest > work/drill-repaired.log 2>&1 || repaired=$?
grep -E '^(Backup|FAIL|PASS|ERROR|RESULT)' work/drill-repaired.log | sed 's/^/    /' || true
rm -f work/drill-strict-checks.yaml work/restore-verify

echo
echo "Results:"
printf '  %s\n' "${results[@]}"
echo
echo "$caught of ${#results[@]} bad backups caught. The FAIL reports are in work/reports/."
if [[ $repaired -eq 0 ]]; then
  echo "The repaired pgBackRest backup passes."
else
  echo "The repaired pgBackRest backup does NOT pass (exit $repaired)."
fi
[[ $caught -eq ${#results[@]} && $repaired -eq 0 ]]
