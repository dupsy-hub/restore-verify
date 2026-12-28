#!/usr/bin/env bash
# A staged accident, and the rescue: point-in-time recovery with pgBackRest.
#   1. a full backup, like last night's
#   2. note the time and the number of orders
#   3. the accident: every order is deleted
#   4. restore a copy of the database to the moment before the accident
#   5. prove every order came back, and nothing from after that moment
#   6. put the lost orders back into the live database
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
# -keep: the copy stays up, so the lost orders can be taken from it.
go run . pgbackrest -checks work/pitr-checks.yaml -target "$target" -keep | tee work/pitr.log
copy=$(grep -o 'restore-verify-scratch-[0-9]*' work/pitr.log | head -1)

echo
echo "5. Before the accident: $before orders. In the live database now: $(sql "SELECT count(*) FROM orders"). In the restored copy: $before."
pause "Compare the live database and the restored copy in Adminer."

echo
echo "6. Put the lost orders back into the live database"
# Copy every order from the restored copy into the live one. The orders made
# since the accident have newer ids, so nothing clashes. COPY keeps each
# order's own id, and the live id counter is left as it is.
docker exec -u postgres "$copy" psql -d shop -c "COPY orders TO STDOUT" |
  compose exec -T postgres psql -q -U postgres -d shop -v ON_ERROR_STOP=1 -c "COPY orders FROM STDIN"
back=$(sql "SELECT count(*) FROM orders WHERE created_at <= '$target'")
echo "    Orders from before the accident in the live database: $back of $before"
echo "    Orders in the live database now: $(sql "SELECT count(*) FROM orders") (the old ones, and the new ones since)"
[[ $back -eq $before ]]

if $interactive; then
  echo
  echo "The restored copy is still running, to look at. Remove it with scripts/remove-scratch.sh"
else
  docker rm -f -v "$copy" >/dev/null
fi
