// Package main generates the model-selection table from checked-in engine definitions.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
)

const tablePath = "pkg/workflow/data/model_routing_engines.json"

var (
	reasoningEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	endpoints        = []string{"/v1/messages", "/responses", "/chat/completions"}
)

var engineSources = []string{
	"pkg/workflow/data/engines/claude.md",
	"pkg/workflow/data/engines/codex.md",
	"pkg/workflow/data/engines/copilot.md",
	"pkg/workflow/data/engines/pi.md",
	".github/workflows/shared/aider.md",
	".github/workflows/shared/crush.md",
	".github/workflows/shared/deepseek-harness.md",
	".github/workflows/shared/goose.md",
	".github/workflows/shared/opencode.md",
}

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
	engines := make(map[string]parser.EngineModelSelection, len(engineSources))
	for _, path := range engineSources {
		id := strings.TrimSuffix(filepath.Base(path), ".md")
		capabilities, err := readCapabilities(filepath.Join(root, filepath.FromSlash(path)), id)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		engines[id] = capabilities
	}
	table := struct {
		Version          string                                 `json:"version"`
		Description      string                                 `json:"description"`
		ReasoningEfforts []string                               `json:"reasoning_efforts"`
		Endpoints        []string                               `json:"endpoints"`
		Engines          map[string]parser.EngineModelSelection `json:"engines"`
	}{
		Version:          "1",
		Description:      "Generated from engine frontmatter by make sync-model-routing-engines. Do not edit.",
		ReasoningEfforts: reasoningEfforts,
		Endpoints:        endpoints,
		Engines:          engines,
	}
	data, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func readCapabilities(path, id string) (parser.EngineModelSelection, error) {
	var capabilities parser.EngineModelSelection
	content, err := os.ReadFile(path)
	if err != nil {
		return capabilities, err
	}
	result, err := parser.ExtractFrontmatterFromContent(string(content))
	if err != nil {
		return capabilities, err
	}
	engine, _ := result.Frontmatter["engine"].(map[string]any)
	if engine["id"] != id {
		return capabilities, fmt.Errorf("expected engine.id %q", id)
	}
	options, _ := engine["options"].(map[string]any)
	raw, ok := options["model-selection"].(map[string]any)
	if !ok {
		return capabilities, errors.New("engine.options.model-selection must be a mapping")
	}
	data, err := yaml.Marshal(raw)
	if err != nil {
		return capabilities, err
	}
	if err := yaml.UnmarshalWithOptions(data, &capabilities, yaml.DisallowUnknownField()); err != nil {
		return capabilities, err
	}
	_, hasSupportedEfforts := raw["supported-efforts"]
	if _, ok := raw["allow-endpoint-override"].(bool); !ok || len(capabilities.Endpoints) == 0 || !hasSupportedEfforts {
		return capabilities, errors.New("model-selection requires endpoints, allow-endpoint-override, and supported-efforts (which can be empty or null)")
	}
	if err := validateValues("endpoints", capabilities.Endpoints, endpoints); err != nil {
		return capabilities, err
	}
	if err := validateValues("supported-efforts", capabilities.SupportedEfforts, reasoningEfforts); err != nil {
		return capabilities, err
	}
	if err := validateValues("effort-min-versions keys", slices.Sorted(maps.Keys(capabilities.EffortMinVersions)), reasoningEfforts); err != nil {
		return capabilities, err
	}
	if err := validateValues("effort-map keys", slices.Sorted(maps.Keys(capabilities.EffortMap)), reasoningEfforts); err != nil {
		return capabilities, err
	}
	return capabilities, nil
}

func validateValues(field string, values, allowed []string) error {
	for i, value := range values {
		if !slices.Contains(allowed, value) {
			return fmt.Errorf("%s contains unknown value %q", field, value)
		}
		if slices.Contains(values[:i], value) {
			return fmt.Errorf("%s contains duplicate value %q", field, value)
		}
	}
	return nil
}
