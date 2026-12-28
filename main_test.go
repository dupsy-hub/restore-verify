package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	c, err := LoadConfig("checks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.Database != "shop" || len(c.Checks) == 0 {
		t.Errorf("unexpected config: %+v", c)
	}
	if c.Freshness.MaxAge != time.Hour {
		t.Errorf("max_age = %v, want 1h", c.Freshness.MaxAge)
	}
}

func TestLoadConfigRejectsBadFiles(t *testing.T) {
	cases := map[string]string{
		"no database": "checks: [{name: a, sql: SELECT 1, min: 1}]\nfreshness: {sql: SELECT now(), max_age: 1h}",
		"no checks":   "database: shop\nfreshness: {sql: SELECT now(), max_age: 1h}",
		"no limits":   "database: shop\nchecks: [{name: a, sql: SELECT 1}]\nfreshness: {sql: SELECT now(), max_age: 1h}",
		"no max_age":  "database: shop\nchecks: [{name: a, sql: SELECT 1, min: 1}]\nfreshness: {sql: SELECT now()}",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "checks.yaml")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfig(path); err == nil {
				t.Error("want an error, got none")
			}
		})
	}
}

func TestNewestPicksTheLatestName(t *testing.T) {
	backups := []Backup{
		{Key: "pgdump/shop-20261228T130439Z.dump"},
		{Key: "pgdump/shop-20261228T131425Z.dump"},
		{Key: "pgdump/notes.txt"},
		{Key: "pgdump/shop-20261227T235959Z.dump"},
	}
	b, err := Newest(backups, ".dump")
	if err != nil {
		t.Fatal(err)
	}
	if b.Key != "pgdump/shop-20261228T131425Z.dump" {
		t.Errorf("got %s", b.Key)
	}
	if _, err := Newest(nil, ".dump"); err == nil {
		t.Error("want an error when there are no backups")
	}
}

func TestWithin(t *testing.T) {
	one, ten := 1.0, 10.0
	cases := []struct {
		v        float64
		min, max *float64
		want     bool
	}{
		{5, &one, &ten, true},
		{0, &one, &ten, false},
		{11, &one, &ten, false},
		{1, &one, nil, true},
		{10, nil, &ten, true},
	}
	for _, c := range cases {
		if got := within(c.v, c.min, c.max); got != c.want {
			t.Errorf("within(%v) = %v, want %v", c.v, got, c.want)
		}
	}
}

func TestDecide(t *testing.T) {
	pass := Report{Checks: []CheckResult{{Pass: true}, {Pass: true}}}
	pass.Decide()
	if !pass.Pass {
		t.Error("all checks passed, want PASS")
	}

	oneFails := Report{Checks: []CheckResult{{Pass: true}, {Pass: false}}}
	oneFails.Decide()
	if oneFails.Pass {
		t.Error("a check failed, want FAIL")
	}

	broken := Report{Error: "restore failed"}
	broken.Decide()
	if broken.Pass {
		t.Error("the run had an error, want FAIL")
	}
}

func TestSaveWritesJSONAndHTML(t *testing.T) {
	r := Report{Kind: "pgdump", StartedAt: time.Now(), Checks: []CheckResult{{Name: "x", Pass: true}}}
	r.Decide()
	dir := t.TempDir()
	page, err := r.Save(dir)
	if err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "PASS") {
		t.Error("the HTML page does not show PASS")
	}
	if _, err := os.Stat(strings.TrimSuffix(page, ".html") + ".json"); err != nil {
		t.Error("no JSON report:", err)
	}
}

func TestShortDuration(t *testing.T) {
	cases := map[time.Duration]string{
		time.Hour:        "1h",
		90 * time.Minute: "1h30m",
		10 * time.Minute: "10m",
		45 * time.Second: "45s",
		10 * time.Second: "10s",
		0:                "0s",
	}
	for d, want := range cases {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDescribe(t *testing.T) {
	hundred, zero := 100.0, 0.0
	if got := describe(&hundred, &hundred); got != "exactly 100" {
		t.Errorf("got %q", got)
	}
	if got := describe(nil, &zero); got != "at most 0" {
		t.Errorf("got %q", got)
	}
}

func TestNewestFromInfo(t *testing.T) {
	info := `[{"name": "shop", "backup": [
	  {"label": "20261228-142056F", "error": false, "info": {"repository": {"size": 3824365}}, "timestamp": {"stop": 1798467661}},
	  {"label": "20261228-150000F", "error": false, "info": {"repository": {"size": 4000000}}, "timestamp": {"stop": 1798470000}},
	  {"label": "20261228-160000F", "error": true,  "info": {"repository": {"size": 1}},       "timestamp": {"stop": 1798480000}}
	]}]`
	b, err := newestFromInfo([]byte(info), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if b.Key != "pgbackrest/shop/20261228-150000F" || b.Size != 4000000 {
		t.Errorf("got %+v, want the newest backup without errors", b)
	}

	if _, err := newestFromInfo([]byte(`[{"name": "shop", "backup": []}]`), time.Time{}); err == nil {
		t.Error("want an error when there are no backups")
	}
}

func TestNewestFromInfoBeforeTarget(t *testing.T) {
	info := `[{"name": "shop", "backup": [
	  {"label": "A", "info": {"repository": {"size": 1}}, "timestamp": {"stop": 1000}},
	  {"label": "B", "info": {"repository": {"size": 1}}, "timestamp": {"stop": 2000}}
	]}]`
	b, err := newestFromInfo([]byte(info), time.Unix(1500, 0))
	if err != nil {
		t.Fatal(err)
	}
	if b.Key != "pgbackrest/shop/A" {
		t.Errorf("got %s, want A: B finished after the target", b.Key)
	}
	if _, err := newestFromInfo([]byte(info), time.Unix(500, 0)); err == nil {
		t.Error("want an error: no backup finished before the target")
	}
}

func TestParseTarget(t *testing.T) {
	want := time.Date(2026, 12, 28, 15, 1, 0, 123456000, time.UTC)
	for _, s := range []string{
		"2026-12-28 15:01:00.123456+00",
		"2026-12-28 16:01:00.123456+01:00",
		"2026-12-28T15:01:00.123456Z",
	} {
		got, err := parseTarget(s)
		if err != nil {
			t.Errorf("%s: %v", s, err)
		} else if !got.Equal(want) {
			t.Errorf("%s: got %v", s, got)
		}
	}
	if _, err := parseTarget("yesterday"); err == nil {
		t.Error("want an error for a time without a date and zone")
	}
}

func TestReason(t *testing.T) {
	if got := (Report{Pass: true, Checks: []CheckResult{{Name: "a", Pass: true}}}).Reason(); got != "" {
		t.Errorf("PASS: got %q, want no reason", got)
	}
	r := Report{Checks: []CheckResult{{Name: "a", Pass: false}, {Name: "b", Pass: true}, {Name: "c", Pass: false}}}
	if got := r.Reason(); got != "a; c" {
		t.Errorf("got %q, want the failed checks", got)
	}
	r = Report{Error: "pg_ctl: could not start server\nlog line 1"}
	if got := r.Reason(); got != "pg_ctl: could not start server" {
		t.Errorf("got %q, want the first line of the error", got)
	}
}
