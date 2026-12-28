package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is the checks file: what good data looks like after a restore.
type Config struct {
	Database  string    `yaml:"database"`
	Checks    []Check   `yaml:"checks"`
	Freshness Freshness `yaml:"freshness"`
}

// Check runs one SQL query that returns one number, and compares it with
// min and/or max.
type Check struct {
	Name string   `yaml:"name"`
	SQL  string   `yaml:"sql"`
	Min  *float64 `yaml:"min"`
	Max  *float64 `yaml:"max"`
}

// Freshness says how old the newest data may be. SQL returns one timestamp.
type Freshness struct {
	SQL    string        `yaml:"sql"`
	MaxAge time.Duration `yaml:"max_age"`
}

// LoadConfig reads and checks the checks file.
func LoadConfig(path string) (Config, error) {
	var c Config
	data, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (c Config) validate() error {
	if c.Database == "" {
		return errors.New("database is missing")
	}
	if len(c.Checks) == 0 {
		return errors.New("there are no checks")
	}
	for i, ch := range c.Checks {
		switch {
		case ch.Name == "":
			return fmt.Errorf("check %d has no name", i+1)
		case ch.SQL == "":
			return fmt.Errorf("check %q has no sql", ch.Name)
		case ch.Min == nil && ch.Max == nil:
			return fmt.Errorf("check %q needs min, max or both", ch.Name)
		}
	}
	if c.Freshness.SQL == "" || c.Freshness.MaxAge <= 0 {
		return errors.New("freshness needs sql and max_age")
	}
	return nil
}
