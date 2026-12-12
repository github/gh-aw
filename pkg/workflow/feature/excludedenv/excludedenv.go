// Package excludedenv owns decoding and import resolution for the workflow's
// excluded-env setting.
package excludedenv

import (
	"errors"
	"fmt"
	"slices"
)

// Config holds environment variable names explicitly excluded from the agent
// container. Its zero value means no exclusions are configured.
type Config struct {
	Names []string
}

// Decode decodes a workflow's excluded-env section.
// Absent or null values return the zero Config.
func Decode(section any) (Config, error) {
	switch items := section.(type) {
	case nil:
		return Config{}, nil
	case []string:
		if len(items) == 0 {
			return Config{}, nil
		}
		out := make([]string, 0, len(items))
		for _, s := range items {
			if s == "" {
				return Config{}, errors.New("excluded-env list items must be non-empty strings")
			}
			out = append(out, s)
		}
		return Config{Names: out}, nil
	case []any:
		if len(items) == 0 {
			return Config{}, nil
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return Config{}, fmt.Errorf("excluded-env list items must be strings, got %T", item)
			}
			if s == "" {
				return Config{}, errors.New("excluded-env list items must be non-empty strings")
			}
			out = append(out, s)
		}
		return Config{Names: out}, nil
	default:
		return Config{}, fmt.Errorf("excluded-env must be a list of strings, got %T", section)
	}
}

// Resolve unions excluded-env names from imports and main, deduplicates them,
// and sorts the result for deterministic output.
func Resolve(main Config, imports []Config) Config {
	// Use max() rather than summing lengths for capacity hints to stay overflow-safe.
	hint := len(main.Names)
	for _, imp := range imports {
		hint = max(hint, len(imp.Names))
	}
	if hint == 0 {
		return Config{}
	}

	seen := make(map[string]struct{}, hint)
	merged := make([]string, 0, hint)
	add := func(names []string) {
		for _, name := range names {
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				merged = append(merged, name)
			}
		}
	}
	for _, imp := range imports {
		add(imp.Names)
	}
	add(main.Names)
	slices.Sort(merged)
	return Config{Names: merged}
}

// Append returns a Config with names appended after c.Names without mutating
// c's backing array. When names is non-empty, the returned slice has a fresh
// backing array that aliases neither c.Names nor names.
func (c Config) Append(names ...string) Config {
	if len(names) == 0 {
		return c
	}
	return Config{Names: slices.Concat(c.Names, names)}
}

// Prepend returns a Config with names placed ahead of c.Names without mutating
// c's backing array. When names is non-empty, the returned slice has a fresh
// backing array that aliases neither names nor c.Names.
func (c Config) Prepend(names ...string) Config {
	if len(names) == 0 {
		return c
	}
	return Config{Names: slices.Concat(names, c.Names)}
}
