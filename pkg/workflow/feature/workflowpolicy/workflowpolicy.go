// Package workflowpolicy decodes and resolves authored strict and features settings.
package workflowpolicy

import (
	"fmt"
	"maps"
	"slices"
)

const samplesFeatureName = "samples"

// Config holds decoded per-workflow policy settings.
// Its zero value means none of these settings were configured.
type Config struct {
	Strict   *bool
	Split    *bool
	Features map[string]any
}

// SamplesEnabled reports whether this config's features map explicitly enables
// the hidden samples replay flag (features.samples: true).
func (c Config) SamplesEnabled() bool {
	return samplesEnabledInMap(c.Features)
}

// Resolved holds authored policy. Its zero value enables strict mode with no features.
type Resolved struct {
	StrictDisabled  bool
	MainFeatures    map[string]any
	Features        map[string]any
	ImportedSamples bool
	AuthoredSplit   *bool `json:"-" yaml:"-"`
	// Split affects import expansion, so a later build must not re-read the lock.
	Split bool `json:"-" yaml:"-"`
}

// Strict reports whether strict mode is enabled by the workflow itself.
// Host CLI and repository overrides are bound separately at compile time.
func (r Resolved) Strict() bool {
	return !r.StrictDisabled
}

// SamplesEnabled reports whether the workflow or any of its imports declared
// features.samples: true. Host --use-samples overrides are bound separately at
// compile time.
func (r Resolved) SamplesEnabled() bool {
	return samplesEnabledInMap(r.MainFeatures) || samplesEnabledInMap(r.Features) || r.ImportedSamples
}

func DecodeStrict(raw any) (*bool, error) {
	if raw == nil {
		return nil, nil
	}
	strict, ok := raw.(bool)
	if !ok {
		return nil, fmt.Errorf("strict must be a boolean, got %T", raw)
	}
	return &strict, nil
}

func DecodeSplit(raw any) (*bool, error) {
	if raw == nil {
		return nil, nil
	}
	split, ok := raw.(bool)
	if !ok {
		return nil, fmt.Errorf("split must be a boolean, got %T", raw)
	}
	return &split, nil
}

func DecodeFeatures(raw any) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	features, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("features must be an object, got %T", raw)
	}
	return maps.Clone(features), nil
}

// Resolve combines decoded main and ordered imported settings purely from
// workflow sources without host overrides:
//   - strict: main frontmatter strict > default (true).
//   - features: main workflow wins per key, then first import in order;
//     MainFeatures preserves main-workflow-only flags separately from merged Features.
//   - ImportedSamples: true when any import declares features.samples: true,
//     preserving authored sample opt-in even if main or an earlier import sets
//     features.samples: false.
func Resolve(main Config, imports []Config) Resolved {
	mainFeatures := maps.Clone(main.Features)
	mergedFeatures := mergeFeatures(main.Features, imports)

	return Resolved{
		StrictDisabled:  main.Strict != nil && !*main.Strict,
		AuthoredSplit:   main.Split,
		MainFeatures:    mainFeatures,
		Features:        mergedFeatures,
		ImportedSamples: slices.ContainsFunc(imports, Config.SamplesEnabled),
	}
}

func mergeFeatures(mainFeatures map[string]any, imports []Config) map[string]any {
	hasImported := false
	for _, imp := range imports {
		if len(imp.Features) > 0 {
			hasImported = true
			break
		}
	}
	if !hasImported {
		return maps.Clone(mainFeatures)
	}

	merged := make(map[string]any, len(mainFeatures))
	maps.Copy(merged, mainFeatures)
	for _, imp := range imports {
		for key, val := range imp.Features {
			if _, exists := merged[key]; !exists {
				merged[key] = val
			}
		}
	}
	return merged
}

func samplesEnabledInMap(features map[string]any) bool {
	if features == nil {
		return false
	}
	enabled, ok := features[samplesFeatureName].(bool)
	return ok && enabled
}
