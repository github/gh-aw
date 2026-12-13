package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

func decodeMainRuntimes(frontmatter map[string]any) (runtimes.Config, error) {
	cfg, err := decodeSection(frontmatter, runtimes.FieldName, runtimes.Decode)
	if err != nil {
		return runtimes.Config{}, &frontmatterConfigError{
			field: runtimes.FieldName,
			cause: err,
		}
	}
	return cfg, nil
}

func (c *Compiler) resolveRuntimes(
	mainCfg runtimes.Config,
	importsResult *parser.ImportsResult,
) (runtimes.Resolved, error) {
	var importedCfgs []runtimes.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			section, exists := imp.Frontmatter[runtimes.FieldName]
			if !exists {
				continue
			}
			if imp.RelaxedValidation {
				if cfg := decodeRelaxedRuntimes(section); cfg.Enabled() {
					importedCfgs = append(importedCfgs, cfg)
				}
				continue
			}
			cfg, err := runtimes.Decode(section)
			if err != nil {
				orchestratorToolsLog.Printf("Runtimes decode failed: %v", err)
				return runtimes.Resolved{}, fmt.Errorf("failed to merge runtimes: import %q: %w", imp.Path, err)
			}
			importedCfgs = append(importedCfgs, cfg)
		}
	}
	return runtimes.Resolve(mainCfg, importedCfgs), nil
}

// decodeRelaxedRuntimes extracts valid runtime overrides from Markdown imports
// outside .github/workflows without failing compilation on unrelated metadata
// properties or non-workflow frontmatter shapes.
func decodeRelaxedRuntimes(section any) runtimes.Config {
	raw, ok := section.(map[string]any)
	if !ok || len(raw) == 0 {
		return runtimes.Config{}
	}
	entries := make(map[string]runtimes.Entry, len(raw))
	for id, entryAny := range raw {
		entryMap, ok := entryAny.(map[string]any)
		if !ok || entryMap == nil {
			continue
		}
		cleanEntry := make(map[string]any, len(entryMap))
		for _, key := range []string{"version", "if", "action-repo", "action-version", "cooldown", "run-install-scripts"} {
			val, exists := entryMap[key]
			if !exists {
				continue
			}
			if _, err := runtimes.Decode(map[string]any{"node": map[string]any{key: val}}); err == nil {
				cleanEntry[key] = val
			}
		}
		if len(entryMap) > 0 && len(cleanEntry) == 0 {
			continue
		}
		if cfg, err := runtimes.Decode(map[string]any{id: cleanEntry}); err == nil {
			if entry, ok := cfg.Entries[id]; ok {
				entries[id] = entry
			}
		}
	}
	if len(entries) == 0 {
		return runtimes.Config{}
	}
	return runtimes.Config{Entries: entries}
}

// runtimesMapFromEntries converts resolved slice entries into the legacy
// map[string]any shape expected by WorkflowData.Runtimes and
// FrontmatterConfig.Runtimes until the follow-up reader migration deletes them.
// Always returns a non-nil map.
func runtimesMapFromEntries(entries map[string]runtimes.Entry) map[string]any {
	result := make(map[string]any, len(entries))
	for id, entry := range entries {
		result[id] = runtimeEntryToMap(entry)
	}
	return result
}

func runtimeEntryToMap(entry runtimes.Entry) map[string]any {
	m := make(map[string]any)
	if entry.Version != "" {
		m["version"] = entry.Version
	}
	if entry.If != "" {
		m["if"] = entry.If
	}
	if entry.ActionRepo != "" {
		m["action-repo"] = entry.ActionRepo
	}
	if entry.ActionVersion != "" {
		m["action-version"] = entry.ActionVersion
	}
	if entry.Cooldown != nil {
		m["cooldown"] = *entry.Cooldown
	}
	if entry.RunInstallScripts != nil {
		m["run-install-scripts"] = *entry.RunInstallScripts
	}
	return m
}

// runtimesConfigFromSlice projects a decoded runtimes.Config into the legacy
// central typed RuntimesConfig compatibility view until 02m removes it.
func runtimesConfigFromSlice(cfg runtimes.Config) *RuntimesConfig {
	out := &RuntimesConfig{}
	for id, entry := range cfg.Entries {
		rc := runtimeConfigFromEntry(entry)
		switch id {
		case "node":
			out.Node = rc
		case "python":
			out.Python = rc
		case "go":
			out.Go = rc
		case "uv":
			out.UV = rc
		case "bun":
			out.Bun = rc
		case "deno":
			out.Deno = rc
		case "dotnet":
			out.Dotnet = rc
		case "elixir":
			out.Elixir = rc
		case "gh-aw":
			out.GhAw = rc
		case "haskell":
			out.Haskell = rc
		case "java":
			out.Java = rc
		case "ruby":
			out.Ruby = rc
		}
	}
	return out
}

func runtimeConfigFromEntry(entry runtimes.Entry) *RuntimeConfig {
	rc := &RuntimeConfig{
		Version:       entry.Version,
		If:            entry.If,
		ActionRepo:    entry.ActionRepo,
		ActionVersion: entry.ActionVersion,
	}
	if entry.Cooldown != nil {
		v := *entry.Cooldown
		rc.Cooldown = &v
	}
	if entry.RunInstallScripts != nil {
		v := *entry.RunInstallScripts
		rc.RunInstallScripts = &v
	}
	return rc
}
