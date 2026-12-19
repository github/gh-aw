// This file resolves model policy rules and domain lists used by the AWF
// configuration file. See awf_config_build.go for how these values are applied.

package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var awfConfigPolicyLog = logger.New("workflow:awf_config_policy")

// splitDomainList splits a comma-separated domain string into a deduplicated
// slice. Empty entries are ignored. The order of the original list is preserved for
// non-duplicate entries; this keeps the allow-list deterministic.
func splitDomainList(domains string) []string {
	var result []string
	seen := make(map[string]struct {
	})
	for d := range strings.SplitSeq(domains, ",") {
		d = strings.TrimSpace(d)
		if d != "" && !setutil.Contains(seen, d) {
			seen[d] = struct {
			}{}
			result = append(result, d)
		}
	}
	return result
}

// resolveModelPolicyForAWFConfig applies policy precedence independently per list:
// allowed rules are narrowed using intersection with env policy, while blocked
// rules are widened using union with env policy.
func resolveModelPolicyForAWFConfig(input engineInput) ([]string, []string) {
	workflowData := engineSettings(input)
	envAllowed, hasAllowedOverride := compilerenv.ResolvePolicyModelsAllowed()
	envBlocked, hasBlockedOverride := compilerenv.ResolvePolicyModelsBlocked()
	var allowed []string
	var blocked []string
	if workflowData != nil {
		allowed = workflowData.ModelPolicy().Allowed
		blocked = workflowData.ModelPolicy().Blocked
	}
	awfConfigPolicyLog.Printf("Resolving model policy: workflow_allowed=%d, workflow_blocked=%d, env_allowed_override=%t, env_blocked_override=%t", len(allowed), len(blocked), hasAllowedOverride, hasBlockedOverride)
	if hasAllowedOverride {
		allowed = intersectModelPolicyRules(allowed, envAllowed)
	}
	if hasBlockedOverride {
		blocked = unionModelPolicyRules(blocked, envBlocked)
	}
	for _, rule := range blocked {
		if strings.ContainsAny(rule, "?[\\") || conditions.ContainsExpression(rule) {
			// AWF supports only * globs; an unchecked block must not be lost.
			awfConfigPolicyLog.Print("Unsupported model block pattern; denying all models")
			blocked = unionModelPolicyRules(blocked, []string{"*"})
			break
		}
	}
	if hasAllowedOverride && len(envAllowed) > 0 && len(allowed) == 0 {
		// An empty intersection denies all models, but AWF treats no allow rules as unrestricted.
		blocked = unionModelPolicyRules(blocked, []string{"*"})
	}
	if len(allowed) > 0 && len(blocked) > 0 {
		// Only identical rules are redundant. Let AWF evaluate glob overlaps and
		// keep the original restriction if removing duplicates would erase it.
		blockedSet := make(map[string]struct{}, len(blocked))
		for _, rule := range blocked {
			blockedSet[rule] = struct{}{}
		}
		filtered := slices.DeleteFunc(slices.Clone(allowed), func(rule string) bool {
			return setutil.Contains(blockedSet, rule)
		})
		if len(filtered) > 0 {
			allowed = filtered
		}
	}
	awfConfigPolicyLog.Printf("Resolved model policy: allowed=%d, blocked=%d", len(allowed), len(blocked))
	return allowed, blocked
}

func intersectModelPolicyRules(local, override []string) []string {
	if len(override) == 0 {
		return append([]string(nil), local...)
	}
	// No local allow-list means no workflow restriction; keep the env allow-list.
	if len(local) == 0 {
		return append([]string(nil), override...)
	}
	var result []string
	for _, envRule := range override {
		for _, localRule := range local {
			if rule, ok := intersectModelPolicyRule(localRule, envRule); ok {
				result = appendUnique(result, rule)
			}
		}
	}
	return result
}

// intersectModelPolicyRule emits only intersections representable by one AWF rule.
// Unknown or partially overlapping patterns are conservatively omitted.
func intersectModelPolicyRule(a, b string) (string, bool) {
	if strings.HasPrefix(a, "/") || strings.HasPrefix(b, "/") {
		return "", false
	}
	if a == b {
		return b, true
	}
	if conditions.ContainsExpression(a) || conditions.ContainsExpression(b) {
		return "", false
	}
	// Go's case folding differs from JavaScript's, so infer coverage only
	// for printable ASCII.
	for _, r := range a + b {
		if r < 0x20 || r > 0x7e {
			return "", false
		}
	}
	if strings.EqualFold(a, b) {
		return b, true
	}
	ap, am := splitModelPolicyRule(a)
	bp, bm := splitModelPolicyRule(b)
	provider := ap
	if provider == "" {
		provider = bp
	} else if bp != "" {
		canonical := func(p string) string {
			p = strings.ToLower(p)
			if slices.Contains(copilotModelPolicyProviders, p) {
				return "github-copilot"
			}
			if p == "google" {
				return "gemini"
			}
			return p
		}
		if strings.ContainsAny(ap+bp, "*?[\\") || canonical(ap) != canonical(bp) {
			return "", false
		}
	}
	if strings.ContainsAny(provider, "*?[\\") {
		return "", false
	}
	var model string
	switch {
	case strings.EqualFold(am, bm):
		model = bm
	case !strings.ContainsAny(am+bm, "?[\\") && modelPatternCovers(am, bm):
		model = bm
	case !strings.ContainsAny(am+bm, "?[\\") && modelPatternCovers(bm, am):
		model = am
	default:
		return "", false
	}
	if provider != "" {
		return qualifiedModelID(provider, model), true
	}
	return model, true
}

func unionModelPolicyRules(local, override []string) []string {
	result := make([]string, 0)
	seen := make(map[string]struct{})
	for _, model := range local {
		if _, ok := seen[model]; ok {
			continue
		}
		seen[model] = struct{}{}
		result = append(result, model)
	}
	for _, model := range override {
		if _, ok := seen[model]; ok {
			continue
		}
		seen[model] = struct{}{}
		result = append(result, model)
	}
	return result
}
