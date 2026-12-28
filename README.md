# restore-verify

A tool that proves PostgreSQL backups can be restored, not just that they ran.

It restores the latest backup into a throwaway database, checks the data, and
reports pass or fail, how long the restore took and how old the data was. It
works with two kinds of backup: pg_dump and pgBackRest.

> Status: early. The lab runs; backups and the tool come next.

## The lab

A small "production" setup that runs on one machine with Docker:

- **postgres**: PostgreSQL 18 with a `shop` database (customers and orders).
- **orders**: adds an order every 2 seconds, so the data keeps changing.
- **seaweedfs**: S3-compatible storage, with a `backups` bucket.

```bash
scripts/up.sh    # start it (makes new passwords in work/ the first time)
scripts/down.sh  # remove it all: containers, data, backups and passwords
```

It needs Docker and about 150 MB of memory. Ports are open to this machine only:
Postgres on 15432, S3 on 8333.

SeaweedFS stands in for AWS S3. MinIO was the first choice, but its free edition
is no longer maintained.

## Checks

Every pull request starts the lab and checks that orders keep coming. It also
runs the pre-commit checks (secrets, YAML, shell scripts, workflows) and scans
the whole history for secrets. Run the same checks on your own machine:

```bash
pre-commit install          # once, so they run before every commit
pre-commit run --all-files  # any time
```

## Licence

[MIT](LICENSE)
