package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// The data folder of PostgreSQL 18 in the official image, and in ours.
const pgData = "/var/lib/postgresql/18/docker"

// PgBackRestOptions says how the throwaway container reaches the backups.
type PgBackRestOptions struct {
	Image   string // PostgreSQL with pgBackRest and its settings
	Network string // the Docker network the S3 storage is on
	CAFile  string // the CA that signed the storage's certificate
	Stanza  string
	Target  string // restore up to this moment; empty means up to the newest WAL

	TargetTime time.Time // Target, read
}

// StartPgBackRestScratch starts a container with pgBackRest but no database
// yet. The S3 keys are passed on from this program's environment, so they
// never appear in a command line.
func StartPgBackRestScratch(ctx context.Context, o PgBackRestOptions) (*Scratch, error) {
	ca, err := filepath.Abs(o.CAFile)
	if err != nil {
		return nil, err
	}
	s := &Scratch{
		Name:     fmt.Sprintf("restore-verify-scratch-%d", time.Now().Unix()),
		password: randomHex(16),
	}
	if _, err := docker(ctx, nil, "run", "-d", "--name", s.Name,
		"--network", o.Network,
		"-e", "PGBACKREST_REPO1_S3_KEY",
		"-e", "PGBACKREST_REPO1_S3_KEY_SECRET",
		"-v", ca+":/etc/pgbackrest/ca.crt:ro",
		"-p", "127.0.0.1:0:5432",
		"--entrypoint", "sleep", o.Image, "infinity"); err != nil {
		return nil, err
	}
	return s, s.readPort(ctx)
}

// NewestPgBackRest asks pgBackRest for its newest good backup. With a target
// time, only backups that finished before it count: a restore to that moment
// must start from an older copy and replay the WAL forward.
func (s *Scratch) NewestPgBackRest(ctx context.Context, stanza string, before time.Time) (Backup, error) {
	out, err := s.pgbackrest(ctx, stanza, "info", "--output=json")
	if err != nil {
		return Backup{}, err
	}
	return newestFromInfo([]byte(out), before)
}

// RestorePgBackRest restores one backup set, then starts PostgreSQL, which
// replays the archived WAL: up to the newest change it can find, or, with a
// target, up to that moment and no further.
func (s *Scratch) RestorePgBackRest(ctx context.Context, stanza, set, target string) error {
	if _, err := docker(ctx, nil, "exec", "-u", "postgres", s.Name,
		"install", "-d", "-m", "700", pgData); err != nil {
		return err
	}
	// archive-mode=off: the restored copy must never send WAL of its own into
	// the live database's archive.
	args := []string{"restore", "--archive-mode=off", "--set=" + set}
	if target != "" {
		// Stop the replay at the target, then become a normal database.
		args = append(args, "--type=time", "--target="+target, "--target-action=promote")
	}
	if _, err := s.pgbackrest(ctx, stanza, args...); err != nil {
		return err
	}
	if _, err := docker(ctx, nil, "exec", "-u", "postgres", s.Name,
		"pg_ctl", "-D", pgData, "-w", "-t", "300", "-l", "/tmp/postgres.log",
		"-o", "-c listen_addresses=* -c archive_mode=off", "start"); err != nil {
		log, _ := docker(ctx, nil, "exec", s.Name, "tail", "-n", "20", "/tmp/postgres.log")
		return fmt.Errorf("%w\n%s", err, log)
	}
	// PostgreSQL takes connections while it still replays WAL, read-only.
	// Wait until the replay is over and the copy is a normal database.
	deadline := time.Now().Add(5 * time.Minute)
	for {
		out, err := docker(ctx, nil, "exec", "-u", "postgres", s.Name,
			"psql", "-tAc", "SELECT pg_is_in_recovery()")
		if err == nil && strings.TrimSpace(out) == "f" {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("the WAL replay did not finish within 5 minutes")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	// The restored database has the live database's passwords, which this
	// program does not know. Give the throwaway copy one of its own.
	_, err := docker(ctx, nil, "exec", "-u", "postgres", s.Name, "psql", "-q",
		"-c", fmt.Sprintf("ALTER ROLE postgres PASSWORD '%s'", s.password))
	return err
}

func (s *Scratch) pgbackrest(ctx context.Context, stanza string, args ...string) (string, error) {
	full := append([]string{"exec", "-u", "postgres", s.Name,
		"pgbackrest", "--stanza=" + stanza, "--log-level-console=warn"}, args...)
	return docker(ctx, nil, full...)
}

// newestFromInfo reads pgbackrest info --output=json and returns the newest
// backup without errors, finished before "before" unless that is zero.
func newestFromInfo(data []byte, before time.Time) (Backup, error) {
	var stanzas []struct {
		Name   string `json:"name"`
		Backup []struct {
			Label string `json:"label"`
			Error bool   `json:"error"`
			Info  struct {
				Repository struct {
					Size int64 `json:"size"`
				} `json:"repository"`
			} `json:"info"`
			Timestamp struct {
				Stop int64 `json:"stop"`
			} `json:"timestamp"`
		} `json:"backup"`
	}
	if err := json.Unmarshal(data, &stanzas); err != nil {
		return Backup{}, fmt.Errorf("reading pgbackrest info: %w", err)
	}
	var newest Backup
	for _, st := range stanzas {
		for _, b := range st.Backup {
			if b.Error {
				continue
			}
			when := time.Unix(b.Timestamp.Stop, 0).UTC()
			if !before.IsZero() && !when.Before(before) {
				continue
			}
			if when.After(newest.Modified) {
				newest = Backup{
					Key:      "pgbackrest/" + st.Name + "/" + b.Label,
					Size:     b.Info.Repository.Size,
					Modified: when,
				}
			}
		}
	}
	if newest.Key == "" && !before.IsZero() {
		return newest, fmt.Errorf("pgBackRest has no good backup from before %s", before.Format(time.RFC3339))
	}
	if newest.Key == "" {
		return newest, errors.New("pgBackRest has no good backup")
	}
	return newest, nil
}

// readPort finds the port Docker picked for PostgreSQL.
func (s *Scratch) readPort(ctx context.Context) error {
	out, err := docker(ctx, nil, "port", s.Name, "5432/tcp")
	if err != nil {
		return err
	}
	line := strings.TrimSpace(strings.Split(out, "\n")[0])
	i := strings.LastIndex(line, ":")
	if i < 0 {
		return fmt.Errorf("reading the scratch port from %q", out)
	}
	s.port = line[i+1:]
	return nil
}
