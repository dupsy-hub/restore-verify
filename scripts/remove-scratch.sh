#!/usr/bin/env bash
# Removes every restored copy left running by -keep.
set -euo pipefail

names=$(docker ps -a --filter name=restore-verify-scratch- --format '{{.Names}}')
if [[ -z "$names" ]]; then
  echo "No restored copies are running"
  exit 0
fi
for name in $names; do
  docker rm -f -v "$name" >/dev/null
  echo "Removed $name"
done
