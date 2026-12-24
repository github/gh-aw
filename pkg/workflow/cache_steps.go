package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/cachepolicy"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/goccy/go-yaml"
)

func cacheSteps(sink diagnosticSink, config string, pin func(string) string, verbose, readOnly, detection bool) []actions.Step {
	if config == "" {
		return nil
	}
	caches, err := parseCacheStepConfigs(config)
	if err != nil {
		if verbose {
			sink.emitDiagnostic(console.FormatWarningMessage(fmt.Sprintf("Failed to parse cache configuration: %v", err)))
		}
		return nil
	}
	var steps []actions.Step
	for i, cache := range caches {
		add := func(action string, condition conditions.ConditionNode) {
			step := actions.ActionStep{Uses: pin(action)}
			step.Name = resolveCacheStepName(cache, i, len(caches))
			if len(steps) == 0 {
				step.Comment = "Cache configuration from frontmatter processed below"
			}
			if condition != nil {
				step.If = actions.Context(RenderCondition(condition))
			}
			for _, key := range []string{"key", "path", "restore-keys", "upload-chunk-size", "fail-on-cache-miss", "lookup-only"} {
				switch v := cache[key].(type) {
				case nil:
					continue
				case []any:
					var lines strings.Builder
					for _, line := range v {
						fmt.Fprintln(&lines, line)
					}
					step.SetWith(key, actions.Literal(lines.String()))
				case bool:
					step.SetWith(key, actions.Boolean(v))
				default:
					step.SetWith(key, actions.Literal(fmt.Sprint(v)))
				}
			}
			steps = append(steps, step)
		}
		switch {
		case readOnly:
			add("actions/cache/restore", nil)
		case detection:
			trusted := cacheWriteAllowedCondition()
			add("actions/cache", trusted)
			add("actions/cache/restore", &conditions.NotNode{Child: trusted})
		default:
			add("actions/cache", nil)
		}
	}
	return steps
}

// cacheWriteAllowedCondition grants writes only for platform-write-capable events.
func cacheWriteAllowedCondition() conditions.ConditionNode {
	var terms []conditions.ConditionNode
	for _, event := range cachepolicy.WriteEvents() {
		terms = append(terms, BuildEquals(BuildPropertyAccess("github.event_name"), BuildStringLiteral(event)))
	}
	return BuildDisjunction(false, terms...)
}

func parseCacheStepConfigs(cacheYAML string) ([]map[string]any, error) {
	var topLevel map[string]any
	if err := yaml.Unmarshal([]byte(cacheYAML), &topLevel); err != nil {
		return nil, err
	}
	cacheConfig, exists := topLevel["cache"]
	if !exists {
		return nil, errors.New("no cache key found in parsed configuration")
	}
	if cacheArray, isArray := cacheConfig.([]any); isArray {
		cacheLog.Printf("Processing %d cache entries (array format)", len(cacheArray))
		return normalizeCacheStepArray(cacheArray), nil
	}
	if cacheMap, isMap := cacheConfig.(map[string]any); isMap {
		cacheLog.Print("Processing single cache entry (object format)")
		return []map[string]any{cacheMap}, nil
	}
	return nil, nil
}

func normalizeCacheStepArray(cacheArray []any) []map[string]any {
	caches := make([]map[string]any, 0, len(cacheArray))
	for _, cacheItem := range cacheArray {
		if cacheMap, ok := cacheItem.(map[string]any); ok {
			caches = append(caches, cacheMap)
		}
	}
	return caches
}

func resolveCacheStepName(cache map[string]any, idx int, total int) string {
	stepName := "Cache"
	if total > 1 {
		stepName = fmt.Sprintf("Cache %d", idx+1)
	}
	if nameStr, ok := cache["name"].(string); ok && nameStr != "" {
		return nameStr
	}
	if keyStr, ok := cache["key"].(string); ok && keyStr != "" {
		return fmt.Sprintf("Cache (%s)", keyStr)
	}
	return stepName
}

// buildCacheRestoreKeys derives the ordered list of restore-keys for a cache entry.
// The primary key (without the run_id suffix) is always included.
// For "repo" scope, a second key that also strips the workflow ID is appended to allow
// cross-workflow cache sharing.
//
// cacheKey must be the fully-formed primary key (e.g. as returned by
// computeIntegrityCacheKey) and scope is the cache entry's scope field
// ("workflow" or "repo"; empty is treated as "workflow").
func buildCacheRestoreKeys(cacheKey, scope string) []string {
	if scope == "" {
		scope = "workflow"
	}
	const runIDSuffix = "-${{ github.run_id }}"

	var keys []string
	if strings.HasSuffix(cacheKey, runIDSuffix) {
		keys = append(keys, strings.TrimSuffix(cacheKey, "${{ github.run_id }}"))
	} else {
		parts := strings.Split(cacheKey, "-")
		if len(parts) >= 2 {
			keys = append(keys, strings.Join(parts[:len(parts)-1], "-")+"-")
		}
	}

	if scope == "repo" {
		repoKey := strings.TrimSuffix(cacheKey, "${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}")
		if repoKey != cacheKey && repoKey != "" {
			keys = append(keys, repoKey)
		}
	}
	return keys
}
