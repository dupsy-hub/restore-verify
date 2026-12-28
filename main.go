// restore-verify proves that a backup can be restored: it restores the newest
// backup into a throwaway PostgreSQL, checks the data and reports PASS or FAIL.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

const usage = `usage: restore-verify pgdump|pgbackrest [flags]

  pgdump      restore the newest pg_dump file from the bucket
  pgbackrest  restore the newest pgBackRest backup and replay its WAL
              (with -target, only up to that moment)

Add -keep to leave the restored database running, to look at it.`

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "pgdump" && os.Args[1] != "pgbackrest") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	kind := os.Args[1]

	flags := flag.NewFlagSet(kind, flag.ExitOnError)
	configPath := flags.String("checks", "checks.yaml", "the checks file")
	reports := flags.String("reports", "work/reports", "where to save the reports")
	workDir := flags.String("work", "work", "where to download pg_dump files")
	prefix := flags.String("prefix", "pgdump/", "pg_dump only: the folder in the bucket to take the newest file from")
	pgdumpImage := flags.String("pgdump-image", "postgres:18.7-trixie", "PostgreSQL image for pg_dump restores")
	pgbr := PgBackRestOptions{}
	flags.StringVar(&pgbr.Image, "pgbackrest-image", "restore-verify-postgres:18.7", "PostgreSQL and pgBackRest image for pgBackRest restores")
	flags.StringVar(&pgbr.Network, "network", "restore-verify_default", "Docker network the S3 storage is on (pgBackRest)")
	flags.StringVar(&pgbr.CAFile, "ca", "work/tls/ca.crt", "CA that signed the S3 storage's certificate (pgBackRest)")
	flags.StringVar(&pgbr.Stanza, "stanza", "shop", "pgBackRest stanza")
	flags.StringVar(&pgbr.Target, "target", "", "pgBackRest only: restore up to this moment, e.g. \"2026-12-28 15:01:00+00\"")
	keep := flags.Bool("keep", false, "leave the restored database running, to look at it")
	_ = flags.Parse(os.Args[2:])
	if pgbr.Target != "" {
		if kind != "pgbackrest" {
			fmt.Fprintln(os.Stderr, "error: -target works with pgbackrest only")
			os.Exit(2)
		}
		t, err := parseTarget(pgbr.Target)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(2)
		}
		pgbr.TargetTime = t
	}
	keepScratch = *keep

	config, err := LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}

	// Ctrl+C stops the run, and the throwaway database is still removed.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var report Report
	if kind == "pgdump" {
		storage := NewStorage(
			getenv("S3_ENDPOINT", "http://127.0.0.1:8333"),
			getenv("S3_BUCKET", "backups"),
			os.Getenv("S3_ACCESS_KEY"),
			os.Getenv("S3_SECRET_KEY"),
		)
		report = verifyPgDump(ctx, storage, config, *prefix, *pgdumpImage, pgbr.Network, *workDir)
	} else {
		report = verifyPgBackRest(ctx, config, pgbr)
	}
	report.Decide()
	report.PrintText(os.Stdout)

	// Saving to the results database is optional: without RESULTS_URL, or if
	// it fails, the run still counts.
	if url := os.Getenv("RESULTS_URL"); url != "" {
		if err := SaveResult(ctx, url, report); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not save the result for Grafana:", err)
		}
	}

	page, err := report.Save(*reports)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error saving the report:", err)
	} else {
		fmt.Println("Report:", page)
	}
	if !report.Pass {
		os.Exit(1)
	}
}

// verifyPgDump restores the newest pg_dump backup and checks it. Any error is
// written into the report, which then fails.
func verifyPgDump(ctx context.Context, storage *Storage, config Config, prefix, image, network, workDir string) Report {
	r := Report{Kind: "pgdump", StartedAt: time.Now()}
	fail := func(err error) Report {
		r.Error = err.Error()
		return r
	}

	step("Finding the newest backup")
	backups, err := storage.List(ctx, prefix)
	if err != nil {
		return fail(err)
	}
	r.Backup, err = Newest(backups, ".dump")
	if err != nil {
		return fail(fmt.Errorf("%w under %s", err, prefix))
	}
	if r.Backup.Size == 0 {
		return fail(errors.New("the backup is empty (0 bytes)"))
	}

	// The restore time counts from the download to the restored database.
	restoreStart := time.Now()
	step("Downloading " + r.Backup.Key)
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return fail(err)
	}
	file := filepath.Join(workDir, filepath.Base(r.Backup.Key))
	defer os.Remove(file)
	if err := storage.Download(ctx, r.Backup.Key, file); err != nil {
		return fail(err)
	}

	step("Starting a throwaway database")
	scratch, err := StartScratch(ctx, image, network)
	defer removeScratch(scratch)
	if err != nil {
		return fail(err)
	}

	step("Restoring into " + scratch.Name)
	if err := scratch.RestoreDump(ctx, config.Database, file); err != nil {
		return fail(err)
	}
	r.RestoreSeconds = time.Since(restoreStart).Seconds()

	return check(ctx, r, scratch, config, "")
}

// verifyPgBackRest restores the newest pgBackRest backup, replays the WAL and
// checks the result. Any error is written into the report, which then fails.
func verifyPgBackRest(ctx context.Context, config Config, o PgBackRestOptions) Report {
	r := Report{Kind: "pgbackrest", StartedAt: time.Now(), Target: o.Target}
	if o.Target != "" {
		r.Kind = "pitr"
	}
	fail := func(err error) Report {
		r.Error = err.Error()
		return r
	}
	// pgBackRest reads its S3 keys from these names.
	os.Setenv("PGBACKREST_REPO1_S3_KEY", os.Getenv("S3_ACCESS_KEY"))
	os.Setenv("PGBACKREST_REPO1_S3_KEY_SECRET", os.Getenv("S3_SECRET_KEY"))

	// The restore time counts from an empty container to a restored database.
	restoreStart := time.Now()
	step("Starting a throwaway container with pgBackRest")
	scratch, err := StartPgBackRestScratch(ctx, o)
	defer removeScratch(scratch)
	if err != nil {
		return fail(err)
	}

	step("Finding the newest backup")
	r.Backup, err = scratch.NewestPgBackRest(ctx, o.Stanza, o.TargetTime)
	if err != nil {
		return fail(err)
	}

	label := r.Backup.Key[strings.LastIndex(r.Backup.Key, "/")+1:]
	if o.Target != "" {
		step("Restoring " + label + " and replaying the WAL up to " + o.Target)
	} else {
		step("Restoring " + label + " and replaying the WAL")
	}
	if err := scratch.RestorePgBackRest(ctx, o.Stanza, label, o.Target); err != nil {
		return fail(err)
	}
	r.RestoreSeconds = time.Since(restoreStart).Seconds()

	return check(ctx, r, scratch, config, o.Target)
}

// check runs the checks on the restored database and adds them to the report.
func check(ctx context.Context, r Report, scratch *Scratch, config Config, target string) Report {
	step("Checking the data")
	checks, age, err := RunChecks(ctx, scratch.URL(config.Database), config, target)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Checks = checks
	r.DataAgeSeconds = age.Seconds()
	return r
}

// keepScratch is set by -keep: leave the restored database running.
var keepScratch bool

func removeScratch(s *Scratch) {
	if s == nil {
		return
	}
	if keepScratch {
		fmt.Println()
		fmt.Println("The restored database is still running, as asked (-keep):")
		fmt.Println("  Adminer   http://localhost:8080/?pgsql=" + s.Name + "&username=postgres&db=shop")
		fmt.Println("  Password  " + s.Password() + "  (this copy's own, made for this run)")
		fmt.Println("  Remove it with: scripts/remove-scratch.sh")
		return
	}
	step("Removing the throwaway database")
	if err := s.Remove(); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not remove", s.Name+":", err)
	}
}

func step(s string) { fmt.Println("==>", s) }

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// parseTarget reads a moment in time, as PostgreSQL prints it
// ("2026-12-28 15:01:00.123456+00") or as RFC 3339 ("2026-12-28T15:01:00Z").
func parseTarget(s string) (time.Time, error) {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999-07",
		"2006-01-02 15:04:05.999999999-07:00",
		time.RFC3339Nano,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot read the target %q: use a time with its zone, like \"2026-12-28 15:01:00+00\"", s)
}
