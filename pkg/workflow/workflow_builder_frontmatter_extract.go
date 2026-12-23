package workflow

import (
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
)

// Frontmatter extraction helpers for workflow builder.

// extractYAMLSections extracts YAML configuration sections from frontmatter
func (c *resolver) extractYAMLSections(frontmatter map[string]any, workflowData *WorkflowData) error {
	workflowBuilderLog.Print("Extracting YAML sections from frontmatter")

	workflowData.Triggers.YAML = c.extractTopLevelYAMLSection(frontmatter, "on")
	workflowData.ConcurrencyJobDiscriminator = extractConcurrencyJobDiscriminator(frontmatter)
	if workflowData.Concurrency == "" {
		workflowData.Concurrency = c.extractConcurrencySection(frontmatter)
	}
	workflowData.RunName = c.extractTopLevelYAMLSection(frontmatter, "run-name")

	ifCondition, conclusionCondition, err := c.extractIfCondition(frontmatter)
	if err != nil {
		return err
	}
	workflowData.If = ifCondition
	workflowData.Triggers.WorkflowRunFilter = conclusionCondition
	return nil
}

type jobSettings struct {
	Permissions                          *Permissions
	RunsOn, AgentImageRunner, RunsOnSlim string
	Environment, Container, Cache        string
	Services, ServicePortExpressions     string
}

func resolveJobSettings(report *diagnostics.Reporter, frontmatter map[string]any, imports *parser.ImportsResult) (jobSettings, error) {
	cache, err := mergeImportedCaches(frontmatter, imports.Frontmatters)
	if err != nil {
		return jobSettings{}, fmt.Errorf("failed to merge cache from imports: %w", err)
	}
	settings := jobSettings{
		Permissions: extractPermissions(frontmatter),
		Environment: renderTopLevelYAMLSection(frontmatter, "environment"),
		Container:   renderTopLevelYAMLSection(frontmatter, "container"),
		Cache:       cache,
	}
	runsOn, imported := resolveEffectiveRunsOn(frontmatter, imports.Frontmatters)
	if _, local := frontmatter["runs-on"]; imported || local {
		settings.RunsOn = renderTopLevelYAMLSection(map[string]any{"runs-on": runsOn}, "runs-on")
		settings.AgentImageRunner = formatAgentImageRunnerIdentifier(runsOn)
	}
	if v, ok := frontmatter["runs-on-slim"]; ok && !isEmptyRunsOnValue(v) {
		settings.RunsOnSlim = renderTopLevelYAMLSection(map[string]any{"runs-on": v}, "runs-on")
	}
	settings.Services, settings.ServicePortExpressions = processAndMergeServices(report, frontmatter, imports)
	return settings, nil
}

// resolveEffectiveRunsOn returns the effective top-level runs-on value and whether it
// came from an ordered import (first-wins when the main frontmatter omits runs-on).
func resolveEffectiveRunsOn(frontmatter map[string]any, imports []parser.ImportedFrontmatter) (any, bool) {
	if local, exists := frontmatter["runs-on"]; exists {
		return local, false
	}
	for _, imp := range imports {
		if runsOn := imp.Frontmatter["runs-on"]; runsOn != nil {
			return runsOn, true
		}
	}
	return nil, false
}

// resolveImportedConcurrencyGroup returns the first import-safe concurrency.group value
// across ordered imported frontmatters (string shorthand or {"group": value}).
func resolveImportedConcurrencyGroup(imports []parser.ImportedFrontmatter) any {
	for _, imp := range imports {
		concurrencyValue, ok := imp.Frontmatter["concurrency"]
		if !ok {
			continue
		}
		if group, ok := concurrencyValue.(string); ok && strings.TrimSpace(group) != "" {
			return group
		}
		concurrencyMap, ok := concurrencyValue.(map[string]any)
		if !ok {
			continue
		}
		if groupValue, ok := concurrencyMap["group"].(string); ok && strings.TrimSpace(groupValue) != "" {
			return map[string]any{"group": groupValue}
		}
	}
	return nil
}

// resolveImportedConcurrencyJobDiscriminator returns the first non-empty
// concurrency.job-discriminator across ordered imported frontmatters.
func resolveImportedConcurrencyJobDiscriminator(imports []parser.ImportedFrontmatter) string {
	for _, imp := range imports {
		if discriminator := extractConcurrencyJobDiscriminator(imp.Frontmatter); discriminator != "" {
			return discriminator
		}
	}
	return ""
}

// extractConcurrencyJobDiscriminator reads the job-discriminator value from the
// frontmatter concurrency block without modifying the original map.
// Returns the discriminator expression string or empty string if not present.
func extractConcurrencyJobDiscriminator(frontmatter map[string]any) string {
	concurrencyRaw, ok := frontmatter["concurrency"]
	if !ok {
		return ""
	}
	concurrencyMap, ok := concurrencyRaw.(map[string]any)
	if !ok {
		return ""
	}
	discriminator, ok := concurrencyMap["job-discriminator"]
	if !ok {
		return ""
	}
	discriminatorStr, ok := discriminator.(string)
	if !ok {
		return ""
	}
	return discriminatorStr
}

// extractConcurrencySection extracts the workflow-level concurrency YAML section,
// stripping the gh-aw-specific job-discriminator field so it does not appear in
// the compiled lock file (which must be valid GitHub Actions YAML).
func (c *resolver) extractConcurrencySection(frontmatter map[string]any) string {
	concurrencyRaw, ok := frontmatter["concurrency"]
	if !ok {
		return ""
	}
	concurrencyMap, ok := concurrencyRaw.(map[string]any)
	if !ok || len(concurrencyMap) == 0 {
		// String or empty format: serialize as-is (no job-discriminator possible)
		return c.extractTopLevelYAMLSection(frontmatter, "concurrency")
	}

	_, hasDiscriminator := concurrencyMap["job-discriminator"]
	if !hasDiscriminator {
		return c.extractTopLevelYAMLSection(frontmatter, "concurrency")
	}

	// Build a copy of the concurrency map without job-discriminator for serialization.
	// Use len(concurrencyMap) for capacity: at most one entry (job-discriminator) will be
	// omitted, so this is a slight over-allocation that avoids a subtle negative-capacity
	// edge case if job-discriminator were the only key.
	cleanMap := make(map[string]any, len(concurrencyMap))
	for k, v := range concurrencyMap {
		if k != "job-discriminator" {
			cleanMap[k] = v
		}
	}
	// When job-discriminator is the only field, there is no user-specified workflow-level
	// group to emit; return empty so the compiler can generate the default concurrency.
	if len(cleanMap) == 0 {
		return ""
	}
	// Use a minimal temporary frontmatter containing only the concurrency key to avoid
	// copying the entire (potentially large) frontmatter map.
	return c.extractTopLevelYAMLSection(map[string]any{"concurrency": cleanMap}, "concurrency")
}
