-- One row for every restore-verify run, for the Grafana dashboard. Runs once,
-- when the results database is first created.
CREATE TABLE runs (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    started_at       timestamptz NOT NULL,
    kind             text NOT NULL,       -- pgdump, pgbackrest or pitr
    pass             boolean NOT NULL,
    backup           text,
    backup_bytes     bigint,
    target           text,                -- pitr only: the moment restored to
    restore_seconds  double precision,
    data_age_seconds double precision,
    reason           text                 -- why it failed, if it did
);

CREATE INDEX runs_started_at ON runs (started_at);
