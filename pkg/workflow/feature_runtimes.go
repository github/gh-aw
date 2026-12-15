package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

// Only explicitly mapped runtimes contribute an ecosystem to agent egress.
var runtimeToEcosystem = map[string]string{
	"node":    "node",
	"python":  "python",
	"go":      "go",
	"java":    "java",
	"ruby":    "ruby",
	"dotnet":  "dotnet",
	"haskell": "haskell",
	"gh-aw":   "gh-aw",
	"bun":     "node",
	"deno":    "node",
	"uv":      "python",
	"clojure": "clojure",
	"dart":    "dart",
	"elixir":  "elixir",
	"kotlin":  "kotlin",
	"php":     "php",
	"scala":   "scala",
	"swift":   "swift",
	"zig":     "zig",
}

func getDomainsFromRuntimes(entries map[string]runtimes.Entry) firewallDomains {
	if len(entries) == 0 {
		return firewallDomains{}
	}
	domainMap := make(map[string]struct{})
	for runtimeID := range entries {
		ecosystem, exists := runtimeToEcosystem[runtimeID]
		if !exists {
			domainsLog.Printf("No ecosystem mapping for runtime '%s'", runtimeID)
			continue
		}
		domains := getEcosystemDomains(ecosystem)
		domainsLog.Printf("Runtime '%s' mapped to ecosystem '%s' with %d domains", runtimeID, ecosystem, len(domains))
		for _, d := range domains {
			domainMap[d] = struct{}{}
		}
	}
	return sliceutil.SortedKeys(domainMap)
}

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

type enginePrerequisites struct {
	PreAgentSteps string
	Runtimes      map[string]runtimes.Entry
}

func resolveRuntimes(
	mainCfg runtimes.Config,
	importsResult *parser.ImportsResult,
) (runtimes.Resolved, map[string]enginePrerequisites, error) {
	if importsResult == nil {
		return runtimes.Resolve(mainCfg, nil), nil, nil
	}

	// Keep the import positions so an isolated detector uses only its definition's settings.
	imported := make([]runtimes.Config, len(importsResult.Frontmatters))
	for i, imp := range importsResult.Frontmatters {
		section := imp.Frontmatter[runtimes.FieldName]
		if imp.RelaxedRuntimeValidation {
			imported[i] = runtimes.DecodeRelaxed(section)
			continue
		}
		cfg, err := runtimes.Decode(section)
		if err != nil {
			return runtimes.Resolved{}, nil, fmt.Errorf("failed to merge runtimes: import %q: %w", imp.Path, err)
		}
		imported[i] = cfg
	}
	var prerequisites map[string]enginePrerequisites
	if len(importsResult.EnginePrerequisites) > 0 {
		prerequisites = make(map[string]enginePrerequisites, len(importsResult.EnginePrerequisites))
		for id, source := range importsResult.EnginePrerequisites {
			prerequisites[id] = enginePrerequisites{
				PreAgentSteps: source.PreAgentSteps,
				Runtimes:      imported[source.FrontmatterIndex].Entries,
			}
		}
	}
	return runtimes.Resolve(mainCfg, imported), prerequisites, nil
}
