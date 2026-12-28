#!/usr/bin/env bash
# Adds one order every 2 seconds, for a random customer, until stopped.
set -euo pipefail

echo "Adding an order every 2 seconds"
while true; do
  psql -q -v ON_ERROR_STOP=1 -c \
    "INSERT INTO orders (customer_id, amount_cents)
     SELECT id, 500 + floor(random() * 20000)::int FROM customers ORDER BY random() LIMIT 1;"
  sleep 2
done
