# Changelog

All notable changes to this project are recorded here. Versions follow
[semantic versioning](https://semver.org).

## [1.0.0] - 2026-12-28

First stable release.

### The lab

- PostgreSQL 18 with a shop database that gets a new order every 2 seconds,
  SeaweedFS as S3 storage, Adminer to look at the data, all on one machine with
  Docker and open to it only. `scripts/up.sh` makes the passwords and a small
  CA; `scripts/down.sh` removes everything.

### Backups

- pg_dump: compressed dumps in the bucket, checked with `pg_restore --list`
  before upload.
- pgBackRest 2.60.2: full backups and continuous WAL archiving to the bucket
  over HTTPS, checked against the lab's CA.

### The tool

- `restore-verify`, in Go: restores the newest pg_dump or pgBackRest backup into
  a throwaway PostgreSQL, never the live one, runs the SQL checks in
  `checks.yaml`, measures restore time (RTO) and data age (RPO), and reports
  PASS or FAIL as text, JSON and an HTML page. It always removes the throwaway
  database.
- `-target` restores to a chosen moment; `-keep` leaves the restored copy up.

### Drills

- The accident drill: `DELETE FROM orders`, a restore to the moment before it,
  proof that every order is back and nothing newer, and the lost orders copied
  back into the live database.
- The bad-backup drill: an empty file, a dump cut in half, a schema-only dump, a
  dump older than the rule, and a missing WAL file. Each must FAIL with the
  right reason, and the repaired backup must PASS.

### Dashboard

- Every run is saved to a results database. Grafana 13.4.1, set up from files in
  the repo, shows the latest result per kind, restore time and data age over
  time, and recent runs with why they failed.

### Checks

- Every pull request, and a run every Monday, starts the lab and runs every
  backup, restore and drill. Both jobs must pass to merge.

[1.0.0]: https://github.com/dupsy-hub/restore-verify/releases/tag/v1.0.0
