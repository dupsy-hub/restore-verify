#!/usr/bin/env bash
# A staged accident, and the rescue: point-in-time recovery with pgBackRest.
#   1. a full backup, like last night's
#   2. note the time and the number of orders
#   3. the accident: every order is deleted
#   4. restore a copy of the database to the moment before the accident
#   5. prove every order came back, and nothing from after that moment
# Needs the lab to be running (scripts/up.sh). Run it in a terminal and it
# stops at each step, so you can look in Adminer; it keeps the restored copy.
set -euo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=/dev/null
source work/.env
export S3_ACCESS_KEY S3_SECRET_KEY
export RESULTS_URL="postgres://postgres:$RESULTS_PASSWORD@127.0.0.1:15433/results" # for Grafana

compose() { docker compose --env-file work/.env "$@"; }
sql() { compose exec -T postgres psql -U postgres -d shop -tAc "$1"; }
pgbackrest() { compose exec -T -u postgres postgres pgbackrest --stanza=shop "$@"; }

interactive=false
[[ -t 0 ]] && interactive=true
pause() {
  if $interactive; then
    read -r -p "    $1 Press Enter to go on. "
  fi
}

echo "1. A full backup, like last night's"
pgbackrest backup --type=full --log-level-console=warn
echo "    Done. Orders keep coming in for 15 seconds after it."
sleep 15

echo
echo "2. Note the time and the number of orders"
# Pause the order maker, so the count and the time belong together.
compose stop orders >/dev/null 2>&1
read -r before target < <(sql "SELECT count(*), now() FROM orders" | tr '|' ' ' | awk '{print $1, $2" "$3}')
echo "    $before orders at $target"
pause "Open Adminer and look at the orders."
sleep 1

echo
echo "3. The accident: someone runs DELETE FROM orders"
sql "DELETE FROM orders" >/dev/null
compose start orders >/dev/null 2>&1
echo "    Orders left: $(sql "SELECT count(*) FROM orders")"
pause "Refresh Adminer: the orders are gone."

# Make sure the WAL with the accident is in the bucket before restoring.
pgbackrest check --log-level-console=warn

echo
echo "4. Restore a copy of the database to $target"
cat > work/pitr-checks.yaml <<YAML
database: shop
checks:
  - name: every order from before the accident is back
    sql: SELECT count(*) FROM orders
    min: $before
    max: $before
  - name: there are 100 customers
    sql: SELECT count(*) FROM customers
    min: 100
    max: 100
  - name: every order belongs to a customer
    sql: >-
      SELECT count(*) FROM orders o
      LEFT JOIN customers c ON c.id = o.customer_id
      WHERE c.id IS NULL
    max: 0
freshness:
  sql: SELECT max(created_at) FROM orders
  max_age: 1h
YAML
keep=()
$interactive && keep=(-keep)
go run . pgbackrest -checks work/pitr-checks.yaml -target "$target" "${keep[@]}"

echo
echo "5. Before the accident: $before orders. In the live database now: $(sql "SELECT count(*) FROM orders"). In the restored copy: $before."
