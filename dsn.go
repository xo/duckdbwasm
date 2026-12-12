package duckdbwasm

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// Config is a parsed data source name.
type Config struct {
	// Name is the name of the database. When a Loader is set, it names the
	// file that the Loader gives (D12). Otherwise it names nothing, and the
	// driver keeps it only so that a data source name reads back the same
	// (D4).
	Name string
	// Settings are the configuration options of DuckDB that the database
	// opens with, such as threads or default_order. DuckDB refuses a name
	// that it does not know when the first connection opens.
	Settings map[string]string
}

// ParseDSN parses a data source name. It has the form
//
//	[duckdbwasm:][name][?setting=value&...]
//
// The scheme is optional, because dburl passes the name without it. Each key
// of the query is a configuration option of DuckDB. A key that repeats is an
// error.
func ParseDSN(dsn string) (Config, error) {
	s := strings.TrimPrefix(dsn, Name+":")
	name, query, _ := strings.Cut(s, "?")
	name, err := url.PathUnescape(name)
	if err != nil {
		return Config{}, fmt.Errorf("parsing the name of %q: %w", dsn, err)
	}
	cfg := Config{Name: name}
	values, err := url.ParseQuery(query)
	if err != nil {
		return Config{}, fmt.Errorf("parsing the query of %q: %w", dsn, err)
	}
	for k, v := range values {
		if len(v) != 1 {
			return Config{}, fmt.Errorf("parsing %q: the key %q: %w", dsn, k, ErrRepeatedKey)
		}
		if cfg.Settings == nil {
			cfg.Settings = make(map[string]string, len(values))
		}
		cfg.Settings[k] = v[0]
	}
	return cfg, nil
}

// FormatDSN returns the data source name of cfg, with the scheme and the
// settings in order of name. ParseDSN reads it back to the same Config.
func FormatDSN(cfg Config) string {
	var b strings.Builder
	b.WriteString(Name + ":")
	b.WriteString((&url.URL{Path: cfg.Name}).EscapedPath())
	for i, k := range slices.Sorted(maps.Keys(cfg.Settings)) {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(cfg.Settings[k]))
	}
	return b.String()
}

// encodeSettings encodes the settings for xo_open: each name and value with a
// NUL after it, in order of name.
func encodeSettings(settings map[string]string) []byte {
	var b []byte
	for _, k := range slices.Sorted(maps.Keys(settings)) {
		b = append(b, k...)
		b = append(b, 0)
		b = append(b, settings[k]...)
		b = append(b, 0)
	}
	return b
}
