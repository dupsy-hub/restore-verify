package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Scratch is a throwaway PostgreSQL in Docker. The backup is restored here,
// never on top of the live database, and it is removed afterwards.
type Scratch struct {
	Name     string
	password string
	port     string
}

// StartScratch starts an empty PostgreSQL on the given Docker network and
// waits until it takes connections.
func StartScratch(ctx context.Context, image, network string) (*Scratch, error) {
	s := &Scratch{
		Name:     fmt.Sprintf("restore-verify-scratch-%d", time.Now().Unix()),
		password: randomHex(16),
	}
	// Port 0 on 127.0.0.1: Docker picks a free port, open to this machine only.
	if _, err := docker(ctx, nil, "run", "-d", "--name", s.Name,
		"--network", network,
		"-e", "POSTGRES_PASSWORD="+s.password,
		"-p", "127.0.0.1:0:5432", image); err != nil {
		return nil, err
	}
	if err := s.readPort(ctx); err != nil {
		return s, err
	}

	// While the image sets itself up it runs a temporary server without TCP,
	// so asking over TCP only succeeds once the real server is up.
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := docker(ctx, nil, "exec", s.Name, "pg_isready", "-q", "-h", "127.0.0.1"); err == nil {
			return s, nil
		}
		if time.Now().After(deadline) {
			return s, fmt.Errorf("the scratch database did not start within 60 s")
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// RestoreDump creates the database and restores a pg_dump file into it,
// stopping at the first error.
func (s *Scratch) RestoreDump(ctx context.Context, database, path string) error {
	if _, err := docker(ctx, nil, "exec", s.Name, "createdb", "-U", "postgres", database); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = docker(ctx, f, "exec", "-i", s.Name,
		"pg_restore", "-U", "postgres", "-d", database, "--exit-on-error", "--no-owner")
	return err
}

// Password is the throwaway database's own password.
func (s *Scratch) Password() string { return s.password }

// URL is how to connect to the scratch database.
func (s *Scratch) URL(database string) string {
	return fmt.Sprintf("postgres://postgres:%s@127.0.0.1:%s/%s", s.password, s.port, database)
}

// Remove deletes the scratch database and its data.
func (s *Scratch) Remove() error {
	// A new context: clean up even when the run was cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := docker(ctx, nil, "rm", "-f", "-v", s.Name)
	return err
}

func docker(ctx context.Context, stdin *os.File, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// The command's own message says what went wrong; Docker's exit
		// status only matters when there is no message.
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return stdout.String(), nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
