package main

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SaveResult adds one row for this run to the results database, which the
// Grafana dashboard reads.
func SaveResult(ctx context.Context, url string, r Report) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())

	_, err = conn.Exec(ctx, `
		INSERT INTO runs (started_at, kind, pass, backup, backup_bytes, target,
		                  restore_seconds, data_age_seconds, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		r.StartedAt, r.Kind, r.Pass,
		nullIfEmpty(r.Backup.Key), nullIfZero(float64(r.Backup.Size)), nullIfEmpty(r.Target),
		nullIfZero(r.RestoreSeconds), nullIfZero(r.DataAgeSeconds), nullIfEmpty(r.Reason()))
	return err
}

// Reason says in one line why the run failed: the error, or the checks that
// did not pass. Empty on PASS.
func (r Report) Reason() string {
	if r.Error != "" {
		return strings.SplitN(r.Error, "\n", 2)[0]
	}
	var failed []string
	for _, c := range r.Checks {
		if !c.Pass {
			failed = append(failed, c.Name)
		}
	}
	return strings.Join(failed, "; ")
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfZero(f float64) any {
	if f == 0 {
		return nil
	}
	return f
}
