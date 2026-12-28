package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Report is everything one run found out.
type Report struct {
	Kind           string        `json:"kind"`
	StartedAt      time.Time     `json:"started_at"`
	Backup         Backup        `json:"backup"`
	Target         string        `json:"target,omitempty"`
	RestoreSeconds float64       `json:"restore_seconds"`
	DataAgeSeconds float64       `json:"data_age_seconds"`
	Checks         []CheckResult `json:"checks"`
	Pass           bool          `json:"pass"`
	Error          string        `json:"error,omitempty"`
}

// Decide sets Pass: true only if the run had no error and every check passed.
func (r *Report) Decide() {
	r.Pass = r.Error == "" && len(r.Checks) > 0
	for _, c := range r.Checks {
		if !c.Pass {
			r.Pass = false
		}
	}
}

// Result is PASS or FAIL.
func (r Report) Result() string {
	if r.Pass {
		return "PASS"
	}
	return "FAIL"
}

// PrintText writes the report for people.
func (r Report) PrintText(w io.Writer) {
	fmt.Fprintln(w)
	if r.Backup.Key != "" {
		fmt.Fprintf(w, "Backup     %s (%s)\n", r.Backup.Key, size(r.Backup.Size))
	}
	if r.Target != "" {
		fmt.Fprintf(w, "Target     %s\n", r.Target)
	}
	if r.RestoreSeconds > 0 {
		fmt.Fprintf(w, "Restore    %.1f s\n", r.RestoreSeconds)
	}
	if r.DataAgeSeconds > 0 {
		fmt.Fprintf(w, "Data age   %s\n", time.Duration(r.DataAgeSeconds*float64(time.Second)).Round(time.Second))
	}
	fmt.Fprintln(w)
	// The name column fits the longest check name.
	width := 0
	for _, c := range r.Checks {
		width = max(width, len(c.Name))
	}
	for _, c := range r.Checks {
		mark := "PASS"
		if !c.Pass {
			mark = "FAIL"
		}
		detail := fmt.Sprintf("%g%s (want %s)", c.Value, c.Unit, c.Want)
		if c.Error != "" {
			detail = c.Error
		}
		fmt.Fprintf(w, "%s  %-*s  %s\n", mark, width, c.Name, detail)
	}
	if r.Error != "" {
		fmt.Fprintf(w, "ERROR  %s\n", r.Error)
	}
	fmt.Fprintf(w, "\nRESULT: %s\n", r.Result())
}

// Save writes the report as JSON and as an HTML page in dir, and returns the
// HTML file's path.
func (r Report) Save(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(dir, fmt.Sprintf("%s-%s", r.Kind, r.StartedAt.UTC().Format("20060102T150405Z")))

	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(base+".json", append(data, '\n'), 0o644); err != nil {
		return "", err
	}

	f, err := os.Create(base + ".html")
	if err != nil {
		return "", err
	}
	if err := page.Execute(f, r); err != nil {
		f.Close()
		return "", err
	}
	return base + ".html", f.Close()
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

var page = template.Must(template.New("report").Funcs(template.FuncMap{
	"size": size,
	"age": func(s float64) string {
		return time.Duration(s * float64(time.Second)).Round(time.Second).String()
	},
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>restore-verify: {{.Result}}</title>
<style>
  body { font-family: system-ui, sans-serif; max-width: 52rem; margin: 2rem auto; padding: 0 1rem; color: #1f2328; }
  .result { font-size: 2rem; font-weight: 700; padding: .5rem 1rem; border-radius: .5rem; display: inline-block; }
  .PASS { background: #dafbe1; color: #116329; }
  .FAIL { background: #ffebe9; color: #a40e26; }
  table { border-collapse: collapse; width: 100%; margin-top: 1rem; }
  th, td { text-align: left; padding: .4rem .6rem; border-bottom: 1px solid #d0d7de; }
  dt { font-weight: 600; float: left; width: 9rem; }
  dd { margin: 0 0 .3rem 9rem; }
</style>
</head>
<body>
<h1>Restore check: {{.Kind}}</h1>
<p class="result {{.Result}}">{{.Result}}</p>
<dl>
  <dt>Started</dt><dd>{{.StartedAt.UTC.Format "2006-01-02 15:04:05 UTC"}}</dd>
  {{if .Backup.Key}}<dt>Backup</dt><dd>{{.Backup.Key}} ({{size .Backup.Size}})</dd>{{end}}
  {{if .Target}}<dt>Restored to</dt><dd>{{.Target}}</dd>{{end}}
  {{if .RestoreSeconds}}<dt>Restore time</dt><dd>{{printf "%.1f" .RestoreSeconds}} s</dd>{{end}}
  {{if .DataAgeSeconds}}<dt>Data age</dt><dd>{{age .DataAgeSeconds}}</dd>{{end}}
  {{if .Error}}<dt>Error</dt><dd>{{.Error}}</dd>{{end}}
</dl>
{{if .Checks}}
<table>
  <tr><th>Check</th><th>Value</th><th>Wanted</th><th>Result</th></tr>
  {{range .Checks}}
  <tr>
    <td>{{.Name}}</td>
    <td>{{if .Error}}{{.Error}}{{else}}{{.Value}}{{.Unit}}{{end}}</td>
    <td>{{.Want}}</td>
    <td class="{{if .Pass}}PASS{{else}}FAIL{{end}}">{{if .Pass}}PASS{{else}}FAIL{{end}}</td>
  </tr>
  {{end}}
</table>
{{end}}
</body>
</html>
`))
