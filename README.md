# restore-verify

A tool that proves PostgreSQL backups can be restored, not just that they ran.

It restores the latest backup into a throwaway database, checks the data, and
reports pass or fail, how long the restore took and how old the data was. It
works with two kinds of backup: pg_dump and pgBackRest.

> Status: complete, [v1.0.0](CHANGELOG.md). Both kinds of backup are restored
> and checked, a restore to the moment before an accident is proven, bad backups
> are caught, and every result is on a Grafana dashboard.

## Try it

Everything runs on one machine with Docker and Go, for $0:

```bash
scripts/up.sh                 # start the lab
scripts/backup-pgdump.sh      # a pg_dump backup
scripts/backup-pgbackrest.sh  # a pgBackRest full backup
scripts/verify-pgdump.sh      # restore and check the pg_dump backup
scripts/verify-pgbackrest.sh  # restore and check the pgBackRest backup
scripts/pitr-drill.sh         # the accident drill: DELETE FROM orders, then the rescue
scripts/bad-backup-drill.sh   # five bad backups, each must FAIL
scripts/down.sh               # remove everything
```

Then look at the dashboard on <http://localhost:3000>, the database on
<http://localhost:8080>, the backups on <http://localhost:8888/buckets/backups/>,
and each run's report in `work/reports/`.

## The lab

A small "production" setup that runs on one machine with Docker:

- **postgres**: PostgreSQL 18 with a `shop` database (customers and orders).
- **orders**: adds an order every 2 seconds, so the data keeps changing.
- **seaweedfs**: S3-compatible storage, with a `backups` bucket.
- **adminer**: a web page to look at the database.
- **results** and **grafana**: every restore-verify run is saved, and shown on a
  dashboard.

```bash
scripts/up.sh    # start it (makes new passwords in work/ the first time)
scripts/down.sh  # remove it all: containers, data, backups and passwords
```

It needs Docker and about 400 MB of memory. Everything is open to this machine
only:

| What | Where |
| --- | --- |
| Postgres | `127.0.0.1:15432` |
| S3 | `http://127.0.0.1:8333`, and HTTPS on `8443` |
| Database in the browser | <http://localhost:8080/?pgsql=postgres&username=postgres&db=shop> |
| Backups in the browser | <http://localhost:8888/buckets/backups/> |
| Dashboard | <http://localhost:3000> |

The passwords are in `work/.env`.

SeaweedFS stands in for AWS S3. MinIO was the first choice, but its free edition
is no longer maintained. Its file browser asks for no password, so it must never
be open beyond this machine.

## Backups

### pg_dump

```bash
scripts/backup-pgdump.sh  # back up the shop with pg_dump, then list the backups
```

The dump uses PostgreSQL's compressed format (`pg_dump -Fc`) and is named by
time, for example `pgdump/shop-20261228T130439Z.dump`. The script checks that
`pg_restore` can read it before uploading it.

### pgBackRest

```bash
scripts/backup-pgbackrest.sh  # a full backup, then the list of backups
```

The live database runs in our own image: PostgreSQL 18.7 with pgBackRest
2.60.2 ([`lab/postgres/`](lab/postgres/)). Two kinds of copy go to the bucket,
under `pgbackrest/`:

- **Full backups**: the database's files, compressed with zstd. The two newest
  are kept.
- **WAL archive**: PostgreSQL's log of every change. Each finished WAL file is
  sent as soon as it is done, and at least once a minute. With a full backup,
  it can rebuild the database up to any moment.

pgBackRest only talks to S3 over HTTPS. `scripts/up.sh` makes a small
certificate authority of its own the first time, signs a certificate for
SeaweedFS (port 8443), and pgBackRest checks it against that CA. It then runs
`pgbackrest check`, which proves a WAL file can reach the bucket.

## Restore and check

```bash
scripts/verify-pgdump.sh      # restore the newest pg_dump backup and check it
scripts/verify-pgbackrest.sh  # restore the newest pgBackRest backup, replay the WAL, check it
```

The tool (Go, in this folder) restores into a throwaway PostgreSQL in Docker,
open to this machine only, and never touches the live database:

| | pg_dump | pgBackRest |
| --- | --- | --- |
| Finds the newest backup | in the bucket, by name | with `pgbackrest info` |
| Restores it | downloads it, then `pg_restore --exit-on-error` | `pgbackrest restore`, then PostgreSQL replays the archived WAL |
| Data it brings back | up to the moment of the dump | up to the newest archived WAL, usually under a minute old |

Then, for both, it:

1. runs the checks in [`checks.yaml`](checks.yaml): each is one SQL query that
   returns a number, which must be within a minimum and/or maximum
2. measures the restore time and the age of the newest data
3. removes the throwaway database, even after an error or Ctrl+C

The restored pgBackRest copy runs with `archive_mode=off`, so it can never send
WAL of its own into the live database's archive.

It prints the result and saves it as JSON and as an HTML page in
`work/reports/`. It exits with 0 on PASS and 1 on FAIL.

```text
Backup     pgdump/shop-20261228T135126Z.dump (33 KB)
Restore    3.6 s
Data age   8s

PASS  there are at least 1000 orders          2349 (want at least 1000)
PASS  there are 100 customers                 100 (want exactly 100)
PASS  every order belongs to a customer       0 (want at most 0)
PASS  no order has a zero or negative amount  0 (want at most 0)
PASS  newest data is recent enough            8s (want at most 1h)

RESULT: PASS
```

- **Restore time** counts from the download to a restored database: roughly how
  long a recovery from this backup takes (RTO).
- **Data age** is how old the newest order is: roughly how much data would be
  lost by using this backup (RPO). Too old is a FAIL.

## Point-in-time recovery: the accident drill

```bash
scripts/pitr-drill.sh     # stage an accident, then restore to the moment before it
scripts/remove-scratch.sh # remove the restored copy it leaves running
```

1. A full pgBackRest backup, like last night's. Orders keep coming after it.
2. The script notes the time and the number of orders.
3. The accident: `DELETE FROM orders`.
4. The tool restores a copy from the full backup and replays the WAL up to the
   noted time, and no further (`-target`, pgBackRest `--type=time`).
5. The checks prove that every order from before the accident is back, and
   that nothing newer than the target came back.
6. The lost orders are copied from the restored copy back into the live
   database, next to the orders made since the accident.

A real run:

```text
Backup     pgbackrest/shop/20261228-150046F (3.7 MB)
Target     2026-12-28 15:01:18.758704+00
Restore    12.0 s

PASS  every order from before the accident is back  2490 (want exactly 2490)
PASS  there are 100 customers                       100 (want exactly 100)
PASS  every order belongs to a customer             0 (want at most 0)
PASS  newest data is recent enough                  279s (want at most 1h)
PASS  no data after the target                      -2s (want at most 0s)

RESULT: PASS

5. Before the accident: 2490 orders. In the live database now: 54. In the restored copy: 2490.
```

In a terminal it stops at each step, so you can watch the orders disappear in
Adminer, and it leaves the restored copy running (`-keep`) with an Adminer link
to it. The live database is never restored over: only the lost orders go back
into it, so nothing made after the accident is lost either.

## Bad backups: proving it says FAIL

A checker that always says PASS proves nothing, so this drill breaks backups on
purpose and expects a FAIL, with the right reason, for each one:

```bash
scripts/bad-backup-drill.sh
```

| Bad backup | How the drill makes it | The FAIL it expects |
| --- | --- | --- |
| Empty | a 0-byte file | the backup is empty |
| Corrupted | half of a real dump | `pg_restore` cannot read it |
| No data | `pg_dump --schema-only`: tables, no rows | at least 1000 orders: got 0 |
| Too old | checked 35 s after the dump, against a 30 s rule | newest data is not recent enough |
| Missing WAL | one WAL file the newest pgBackRest backup needs is deleted | PostgreSQL cannot start from it |

The bad pg_dump files go under `drills/` in the bucket, never `pgdump/`, and are
removed at the end (`-prefix` tells the tool where to look). The missing-WAL
case damages the newest pgBackRest backup, so the drill ends with a new full
backup, and proves it with a restore that must PASS. Each case leaves a red FAIL report in `work/reports/`.

## The dashboard

Every run of the tool adds a row to the `runs` table of a small results
database ([`lab/results.sql`](lab/results.sql)): when, which kind, PASS or FAIL,
the backup, restore time, data age and, on FAIL, why. Grafana reads it, with
the data source and the dashboard kept in this repo
([`lab/grafana/`](lab/grafana/)), so nothing is set up by hand.

Open <http://localhost:3000>. It shows:

- the latest result for pg_dump, pgBackRest and the point-in-time drill
- restore time and data age over time, one line for each kind
- the recent runs, with the reason for each FAIL

Anyone on this machine can look without logging in. Changing it needs the
`admin` login, with `GRAFANA_PASSWORD` from `work/.env`. Saving a result is
optional: without `RESULTS_URL`, the tool runs the same and only skips it.

## Checks

Every pull request, and a run every Monday on its own, starts the lab, checks
that orders keep coming, makes two pg_dump backups and a pgBackRest backup,
restores and checks both, and runs the accident drill and the bad-backup drill,
then checks Grafana can read the results. It also tests the Go code and runs the
pre-commit checks (secrets, YAML, shell scripts, workflows) and scans the whole
history for secrets. Run the same checks on your own machine:

```bash
pre-commit install          # once, so they run before every commit
pre-commit run --all-files  # any time
go vet ./... && go test ./...
```

## Known limits

- One machine, and nothing is kept: `scripts/down.sh` removes the data, the
  backups and the passwords. The backups sit on the same machine as the
  database, which a real setup must never do.
- The backups are not encrypted (pgBackRest can, with one setting), and the
  certificates come from a small CA made for the lab.
- The file browser on port 8888 asks for no password. It is open to this machine
  only.
- The checks in `checks.yaml` fit this shop. Another database needs its own.

## Licence

[MIT](LICENSE)
