package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// CheckResult is the outcome of one check.
type CheckResult struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
	Want  string  `json:"want"`
	Pass  bool    `json:"pass"`
	Error string  `json:"error,omitempty"`
}

// RunChecks runs every check and the freshness check on the restored data.
// With a target time it also checks that nothing newer than the target came
// back. It returns the results and the age of the newest data.
func RunChecks(ctx context.Context, url string, c Config, target string) ([]CheckResult, time.Duration, error) {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return nil, 0, fmt.Errorf("connecting to the restored database: %w", err)
	}
	defer conn.Close(context.Background())

	var results []CheckResult
	for _, ch := range c.Checks {
		r := CheckResult{Name: ch.Name, Want: describe(ch.Min, ch.Max)}
		// Each query must return one number; ::float8 makes counts and sums alike.
		err := conn.QueryRow(ctx, "SELECT ("+ch.SQL+")::float8").Scan(&r.Value)
		if err != nil {
			r.Error = err.Error()
		} else {
			r.Pass = within(r.Value, ch.Min, ch.Max)
		}
		results = append(results, r)
	}

	// Age of the newest data, measured now: what would be lost if this backup
	// had to be used.
	fresh := CheckResult{
		Name: "newest data is recent enough",
		Want: "at most " + shortDuration(c.Freshness.MaxAge),
		Unit: "s",
	}
	var seconds float64
	err = conn.QueryRow(ctx, "SELECT extract(epoch FROM now() - ("+c.Freshness.SQL+"))::float8").Scan(&seconds)
	age := time.Duration(seconds * float64(time.Second))
	if err != nil {
		fresh.Error = err.Error()
	} else {
		fresh.Value = math.Round(seconds)
		fresh.Pass = age <= c.Freshness.MaxAge
	}
	results = append(results, fresh)

	if target != "" {
		// Seconds from the target to the newest data: 0 or less means the
		// restore stopped in time.
		after := CheckResult{Name: "no data after the target", Want: "at most 0s", Unit: "s"}
		err := conn.QueryRow(ctx,
			"SELECT extract(epoch FROM ("+c.Freshness.SQL+") - $1::timestamptz)::float8", target).Scan(&after.Value)
		if err != nil {
			after.Error = err.Error()
		} else {
			after.Value = math.Round(after.Value)
			after.Pass = after.Value <= 0
		}
		results = append(results, after)
	}
	return results, age, nil
}

func within(v float64, min, max *float64) bool {
	if min != nil && v < *min {
		return false
	}
	if max != nil && v > *max {
		return false
	}
	return true
}

func describe(min, max *float64) string {
	switch {
	case min != nil && max != nil && *min == *max:
		return fmt.Sprintf("exactly %g", *min)
	case min != nil && max != nil:
		return fmt.Sprintf("%g to %g", *min, *max)
	case min != nil:
		return fmt.Sprintf("at least %g", *min)
	default:
		return fmt.Sprintf("at most %g", *max)
	}
}

// shortDuration writes 1h instead of 1h0m0s.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
