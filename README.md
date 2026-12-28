# restore-verify

A tool that proves PostgreSQL backups can be restored, not just that they ran.

It restores the latest backup into a throwaway database, checks the data, and
reports pass or fail, how long the restore took and how old the data was. It
works with two kinds of backup: pg_dump and pgBackRest.

> Status: just started. Nothing works yet.

## Checks

Every pull request runs the pre-commit checks (secrets, YAML, shell scripts,
workflows) and scans the whole history for secrets. Run the same checks on your
own machine:

```bash
pre-commit install          # once, so they run before every commit
pre-commit run --all-files  # any time
```

## Licence

[MIT](LICENSE)
