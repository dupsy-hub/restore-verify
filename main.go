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
	"time"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "pgdump" {
		fmt.Fprintln(os.Stderr, "usage: restore-verify pgdump [flags]")
		os.Exit(2)
	}

	flags := flag.NewFlagSet("pgdump", flag.ExitOnError)
	configPath := flags.String("checks", "checks.yaml", "the checks file")
	image := flags.String("image", "postgres:18.7-trixie", "PostgreSQL image for the throwaway database")
	reports := flags.String("reports", "work/reports", "where to save the reports")
	workDir := flags.String("work", "work", "where to download the backup")
	_ = flags.Parse(os.Args[2:])

	config, err := LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	storage := NewStorage(
		getenv("S3_ENDPOINT", "http://127.0.0.1:8333"),
		getenv("S3_BUCKET", "backups"),
		os.Getenv("S3_ACCESS_KEY"),
		os.Getenv("S3_SECRET_KEY"),
	)

	// Ctrl+C stops the run, and the throwaway database is still removed.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	report := verifyPgDump(ctx, storage, config, *image, *workDir)
	report.Decide()
	report.PrintText(os.Stdout)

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
func verifyPgDump(ctx context.Context, storage *Storage, config Config, image, workDir string) Report {
	r := Report{Kind: "pgdump", StartedAt: time.Now()}
	fail := func(err error) Report {
		r.Error = err.Error()
		return r
	}

	step("Finding the newest backup")
	backups, err := storage.List(ctx, "pgdump/")
	if err != nil {
		return fail(err)
	}
	r.Backup, err = Newest(backups, ".dump")
	if err != nil {
		return fail(fmt.Errorf("%w under pgdump/", err))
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
	scratch, err := StartScratch(ctx, image)
	if scratch != nil {
		defer func() {
			step("Removing the throwaway database")
			if err := scratch.Remove(); err != nil {
				fmt.Fprintln(os.Stderr, "warning: could not remove", scratch.Name+":", err)
			}
		}()
	}
	if err != nil {
		return fail(err)
	}

	step("Restoring into " + scratch.Name)
	if err := scratch.RestoreDump(ctx, config.Database, file); err != nil {
		return fail(err)
	}
	r.RestoreSeconds = time.Since(restoreStart).Seconds()

	step("Checking the data")
	checks, age, err := RunChecks(ctx, scratch.URL(config.Database), config)
	if err != nil {
		return fail(err)
	}
	r.Checks = checks
	r.DataAgeSeconds = age.Seconds()
	return r
}

func step(s string) { fmt.Println("==>", s) }

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
