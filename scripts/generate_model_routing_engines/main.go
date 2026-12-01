// Package main generates the model-selection table from checked-in engine definitions.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
)

const tablePath = "pkg/workflow/data/model_routing_engines.json"

func main() {
	data, err := generate(".")
	if err == nil {
		err = os.WriteFile(filepath.FromSlash(tablePath), data, 0644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(root string) ([]byte, error) {
	engines := make(map[string]map[string]any)
	sources := os.DirFS(root)
	for _, pattern := range []string{"pkg/workflow/data/engines/*.md", ".github/workflows/shared/*.md"} {
		paths, err := fs.Glob(sources, pattern)
		if err != nil {
			return nil, err
		}
		if len(paths) == 0 {
			return nil, fmt.Errorf("no engine definitions found at %s", pattern)
		}
		for _, path := range paths {
			if err := collectCapabilities(filepath.Join(root, filepath.FromSlash(path)), engines); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if len(engines) == 0 {
		return nil, errors.New("no engine model-selection capabilities found")
	}
	table := struct {
		Version          string                    `json:"version"`
		Description      string                    `json:"description"`
		ReasoningEfforts []string                  `json:"reasoning_efforts"`
		Endpoints        []string                  `json:"endpoints"`
		Engines          map[string]map[string]any `json:"engines"`
	}{
		Version:          "1",
		Description:      "Generated from engine frontmatter by make sync-model-routing-engines. Do not edit.",
		ReasoningEfforts: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"},
		Endpoints:        []string{"/v1/messages", "/responses", "/chat/completions"},
		Engines:          engines,
	}
	data, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func collectCapabilities(path string, engines map[string]map[string]any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	result, err := parser.ExtractFrontmatterFromContent(string(content))
	if err != nil {
		return err
	}
	engine, _ := result.Frontmatter["engine"].(map[string]any)
	raw, found := engine["model-selection"]
	if !found {
		return nil
	}
	if err := parser.ValidateIncludedFileFrontmatterWithSchemaAndLocation(result.Frontmatter, path); err != nil {
		return err
	}
	capabilities, ok := raw.(map[string]any)
	if !ok {
		return errors.New("engine.model-selection must be a mapping")
	}
	id, ok := engine["id"].(string)
	if !ok || id == "" {
		return errors.New("engine.model-selection requires an engine id")
	}
	if _, exists := engines[id]; exists {
		return fmt.Errorf("duplicate model-selection capabilities for engine %q", id)
	}
	entry := make(map[string]any, len(capabilities))
	for key, value := range capabilities {
		entry[strings.ReplaceAll(key, "-", "_")] = value
	}
	engines[id] = entry
	return nil
}
