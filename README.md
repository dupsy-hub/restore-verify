# restore-verify

A tool that proves PostgreSQL backups can be restored, not just that they ran.

It restores the latest backup into a throwaway database, checks the data, and
reports pass or fail, how long the restore took and how old the data was. It
works with two kinds of backup: pg_dump and pgBackRest.

> Status: early. The lab runs and pg_dump backups work; the tool comes next.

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
| S3 | `http://127.0.0.1:8333` |
| Database in the browser | <http://localhost:8080/?pgsql=postgres&username=postgres&db=shop> |
| Backups in the browser | <http://localhost:8888/buckets/backups/> |

The passwords are in `work/.env`.

SeaweedFS stands in for AWS S3. MinIO was the first choice, but its free edition
is no longer maintained. Its file browser asks for no password, so it must never
be open beyond this machine.

## Backups

```bash
scripts/backup-pgdump.sh  # back up the shop with pg_dump, then list the backups
```

The dump uses PostgreSQL's compressed format (`pg_dump -Fc`) and is named by
time, for example `pgdump/shop-20261228T130439Z.dump`. The script checks that
`pg_restore` can read it before uploading it.

## Checks

Every pull request starts the lab, checks that orders keep coming and makes two
pg_dump backups. It also runs the pre-commit checks (secrets, YAML, shell
scripts, workflows) and scans the whole history for secrets. Run the same checks
on your own machine:

```bash
pre-commit install          # once, so they run before every commit
pre-commit run --all-files  # any time
```

## Licence

[MIT](LICENSE)
