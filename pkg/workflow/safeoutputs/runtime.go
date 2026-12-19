package safeoutputs

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

// ProtectedFiles combines the compiler's engine manifests and checkout exclusions.
type ProtectedFiles struct {
	Files, Prefixes, Exclusions []string
}

func (p ProtectedFiles) handler(source map[string]any) map[string]any {
	handlerCfg := make(map[string]any, len(source))
	for key, value := range source {
		handlerCfg[key] = aw.CloneYAMLValue(value)
	}
	excludeFiles, _ := handlerCfg["_protected_files_exclude"].([]string)
	delete(handlerCfg, "_protected_files_exclude")
	if _, hasProtectedFiles := handlerCfg["protected_files"]; hasProtectedFiles {
		excludeNames, excludePaths := splitProtectedFilesExcludes(excludeFiles)
		excludePaths = append(excludePaths, p.Exclusions...)

		handlerCfg["protected_files"] = sliceutil.Exclude(p.Files, excludeNames...)
		if len(excludePaths) > 0 {
			handlerCfg["protected_files_path_exclude"] = excludePaths
		}
		filteredPrefixes := sliceutil.Exclude(p.Prefixes, excludeNames...)
		if len(filteredPrefixes) > 0 {
			handlerCfg["protected_path_prefixes"] = filteredPrefixes
		} else {
			delete(handlerCfg, "protected_path_prefixes")
		}
		// Compute which top-level dot-folder prefixes are excluded so the runtime
		// dot-folder check can skip them.
		if dotFolderExcludes := DotFolderExcludes(excludeNames); len(dotFolderExcludes) > 0 {
			handlerCfg["protected_dot_folder_excludes"] = dotFolderExcludes
		}
	}
	return handlerCfg
}

// AgentHandler exposes collection limits and data schemas, never publishing
// credentials, trusted review settings or private continuation policy.
func (p ProtectedFiles) AgentHandler(handlerName string, source map[string]any, cfg *model.SafeOutputsConfig) map[string]any {
	handlerCfg := p.handler(source)
	stripTrustedJobHandlerKeys(handlerName, handlerCfg)
	if cfg != nil && cfg.DataEnabled && SupportsDataSchema(handlerName) {
		handlerCfg["data_enabled"] = true
		if cfg.NormalizedDataSchema != nil {
			handlerCfg["data_schema"] = cfg.NormalizedDataSchema
		} else if strings.TrimSpace(cfg.DataSchemaExpression) != "" {
			handlerCfg["data_schema"] = cfg.DataSchemaExpression
		}
	}
	return handlerCfg
}

// TrustedHandler preserves credential references and appends the publishing footer.
func (p ProtectedFiles) TrustedHandler(source map[string]any, bodyFooter string) map[string]any {
	result := p.handler(source)
	if bodyFooter != "" {
		footer, _ := result["body_footer"].(string)
		result["body_footer"] = AppendBodyFooters(footer, bodyFooter)
	}
	return result
}

func AppendBodyFooters(bodyFooters ...string) string {
	var nonEmpty []string
	for _, bodyFooter := range bodyFooters {
		if bodyFooter != "" {
			nonEmpty = append(nonEmpty, bodyFooter)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}

// DotFolderExcludes returns the subset of excludeFiles that are top-level
// dot-folder path prefixes (i.e. start with "." and end with "/").
// These are used at compile time to tell the runtime handler which specific
// dot-folders have been opted out of the general top-level-dot-folder protection.
func DotFolderExcludes(excludeFiles []string) []string {
	var result []string
	for _, f := range excludeFiles {
		// Must start with ".", end with "/", and have at least one char between
		// them (e.g. ".agents/" is valid; "./" is not).
		if len(f) > 2 && f[0] == '.' && f[len(f)-1] == '/' {
			result = append(result, f)
		}
	}
	return result
}

// stripTrustedJobHandlerKeys removes handler config the agent must not see:
// credentials, needed only by the safe_outputs job, and a routed
// request_continuation's destination and hop policy. The agent-side collector
// needs only the route to apply routed limits.
func stripTrustedJobHandlerKeys(handlerName string, handlerCfg map[string]any) {
	delete(handlerCfg, "github-token")
	delete(handlerCfg, "head-github-token")
	delete(handlerCfg, "review")
	if tools, ok := handlerCfg["tools"].(map[string]any); ok {
		for _, tool := range tools {
			if toolConfig, ok := tool.(map[string]any); ok {
				delete(toolConfig, "github-token")
			}
		}
	}
	if handlerName == "request_continuation" {
		for _, key := range []string{"max_depth", "workflow", "workflow_file", "aw_context"} {
			delete(handlerCfg, key)
		}
	}
}

func splitProtectedFilesExcludes(excludes []string) (names, paths []string) {
	for _, exclude := range excludes {
		if path, ok := strings.CutPrefix(exclude, "/"); ok {
			paths = append(paths, path)
		} else {
			names = append(names, exclude)
		}
	}
	return names, paths
}

// SanitizeAgentConfig runs only on the agent's assembled copy, including
// dynamic tools. Handler-only dependencies cannot be referenced in that job.
func SanitizeAgentConfig(config map[string]any, unresolvableJobs []string) {
	if len(unresolvableJobs) == 0 {
		return
	}
	referencesUnresolvableJob := func(expr string) bool {
		for _, path := range conditions.InterpolationReferences(expr) {
			if len(path) < 3 {
				continue
			}
			first, second := "", ""
			for index, segment := range path {
				switch index {
				case 0:
					first = segment
				case 1:
					second = segment
				}
				if index == 1 {
					break
				}
			}
			if strings.EqualFold(first, "needs") && slices.Contains(unresolvableJobs, second) {
				return true
			}
		}
		return false
	}
	fieldReferencesUnresolvableJob := func(value any) bool {
		switch v := value.(type) {
		case interface{ ExpressionText() string }:
			return referencesUnresolvableJob(v.ExpressionText())
		case string:
			return conditions.IsExpression(v) && referencesUnresolvableJob(v)
		case []string:
			return slices.ContainsFunc(v, func(item string) bool {
				return conditions.IsExpression(item) && referencesUnresolvableJob(item)
			})
		case []any:
			return slices.ContainsFunc(v, func(item any) bool {
				switch item := item.(type) {
				case interface{ ExpressionText() string }:
					return referencesUnresolvableJob(item.ExpressionText())
				case string:
					return conditions.IsExpression(item) && referencesUnresolvableJob(item)
				default:
					return false
				}
			})
		}
		return false
	}
	for _, handlerConfig := range config {
		fields, ok := handlerConfig.(map[string]any)
		if !ok {
			continue
		}
		for key, value := range fields {
			if !fieldReferencesUnresolvableJob(value) {
				continue
			}
			switch value.(type) {
			case string:
				fields[key] = ""
			default:
				fields[key] = []any{}
			}
		}
	}
}
