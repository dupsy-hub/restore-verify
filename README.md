# restore-verify

A tool that proves PostgreSQL backups can be restored, not just that they ran.

It restores the latest backup into a throwaway database, checks the data, and
reports pass or fail, how long the restore took and how old the data was. It
works with two kinds of backup: pg_dump and pgBackRest.

> Status: early. pg_dump backups are restored and checked. pgBackRest backups
> and WAL archiving work; restoring them comes next.

## The lab

A small "production" setup that runs on one machine with Docker:

- **postgres**: PostgreSQL 18 with a `shop` database (customers and orders).
- **orders**: adds an order every 2 seconds, so the data keeps changing.
- **seaweedfs**: S3-compatible storage, with a `backups` bucket.
- **adminer**: a web page to look at the database.

```bash
scripts/up.sh    # start it (makes new passwords in work/ the first time)
scripts/down.sh  # remove it all: containers, data, backups and passwords
```

It needs Docker and about 200 MB of memory. Everything is open to this machine
only:

| What | Where |
| --- | --- |
| Postgres | `127.0.0.1:15432` |
| S3 | `http://127.0.0.1:8333`, and HTTPS on `8443` |
| Database in the browser | <http://localhost:8080/?pgsql=postgres&username=postgres&db=shop> |
| Backups in the browser | <http://localhost:8888/buckets/backups/> |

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
scripts/verify-pgdump.sh  # restore the newest pg_dump backup and check it
```

The tool (Go, in this folder):

1. finds the newest backup under `pgdump/` in the bucket and downloads it
2. starts a throwaway PostgreSQL in Docker, open to this machine only
3. restores the backup into it with `pg_restore --exit-on-error`
4. runs the checks in [`checks.yaml`](checks.yaml): each is one SQL query that
   returns a number, which must be within a minimum and/or maximum
5. measures the restore time and the age of the newest data
6. removes the throwaway database, even after an error or Ctrl+C

It prints the result and saves it as JSON and as an HTML page in
`work/reports/`. It exits with 0 on PASS and 1 on FAIL.

```text
Backup     pgdump/shop-20261228T135126Z.dump (33 KB)
Restore    3.6 s
Data age   8s

PASS  there are at least 1000 orders         2349 (want at least 1000)
PASS  there are 100 customers                100 (want exactly 100)
PASS  every order belongs to a customer      0 (want at most 0)
PASS  no order has a zero or negative amount 0 (want at most 0)
PASS  newest data is recent enough           8s (want at most 1h)

RESULT: PASS
```

- **Restore time** counts from the download to a restored database: roughly how
  long a recovery from this backup takes (RTO).
- **Data age** is how old the newest order is: roughly how much data would be
  lost by using this backup (RPO). Too old is a FAIL.

## Checks

Every pull request starts the lab, checks that orders keep coming, makes two
pg_dump backups, restores the newest and checks it, and makes a pgBackRest
backup. It also tests the Go code and runs the pre-commit checks (secrets,
YAML, shell scripts, workflows) and scans the whole history for secrets. Run the
same checks on your own machine:

```bash
pre-commit install          # once, so they run before every commit
pre-commit run --all-files  # any time
go vet ./... && go test ./...
```

## Licence

[MIT](LICENSE)
