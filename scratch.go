package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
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

// StartScratch starts an empty PostgreSQL and waits until it takes connections.
func StartScratch(ctx context.Context, image string) (*Scratch, error) {
	s := &Scratch{
		Name:     fmt.Sprintf("restore-verify-scratch-%d", time.Now().Unix()),
		password: randomHex(16),
	}
	// Port 0 on 127.0.0.1: Docker picks a free port, open to this machine only.
	if _, err := docker(ctx, nil, "run", "-d", "--name", s.Name,
		"-e", "POSTGRES_PASSWORD="+s.password,
		"-p", "127.0.0.1:0:5432", image); err != nil {
		return nil, err
	}
	out, err := docker(ctx, nil, "port", s.Name, "5432/tcp")
	if err != nil {
		return s, err
	}
	_, s.port, err = net.SplitHostPort(strings.TrimSpace(strings.Split(out, "\n")[0]))
	if err != nil {
		return s, fmt.Errorf("reading the scratch port %q: %w", out, err)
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
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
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
