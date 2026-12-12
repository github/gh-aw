// Package dailyaicredits owns decoding, import resolution, validation, and
// dry-run conversion for the top-level max-daily-ai-credits guardrail.
package dailyaicredits

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

var log = logger.New("workflow:daily_ai_credits")

const (
	// FieldName is the frontmatter key for the daily AI Credits guardrail.
	FieldName = "max-daily-ai-credits"

	// BackendRepoMemory selects the git-backed repo-memory ledger backend.
	BackendRepoMemory = "repo-memory"
)

// Config holds decoded per-document max-daily-ai-credits settings before
// import merging and default expansion. Its zero value means absent or null.
type Config struct {
	Present            bool
	Value              string
	Disabled           bool
	Backend            string
	BackendSet         bool
	ContinueOnError    bool
	ContinueOnErrorSet bool
	GitHubApp          *githubapp.Config
}

// Resolved holds effective daily AI Credits guardrail settings for compilation.
// Its zero value leaves the guardrail wiring enabled with no explicit limit.
type Resolved struct {
	Limit           string
	Explicit        bool
	Disabled        bool
	Backend         string
	ContinueOnError bool
	GitHubApp       *githubapp.Config
}

// DryRunOverride carries a per-run max-ai-credits override derived from the
// daily guardrail during dry-run compilation.
type DryRunOverride struct {
	Set     bool
	Numeric int64
	Raw     string
}

// GuardrailEnabled reports whether compiler guardrail wiring should be emitted.
// The guardrail is enabled by default unless explicitly disabled in the main
// workflow or suppressed for dry-run.
func (r Resolved) GuardrailEnabled() bool {
	return !r.Disabled
}

// HasLimit reports whether a non-empty runtime threshold is resolved.
func (r Resolved) HasLimit() bool {
	return strings.TrimSpace(r.Limit) != ""
}

// UsesRepoMemory reports whether the resolved guardrail uses the repo-memory
// ledger backend.
func (r Resolved) UsesRepoMemory() bool {
	return r.Backend == BackendRepoMemory
}

// Validate checks cross-setting constraints on the resolved guardrail.
func (r Resolved) Validate(hasRepoMemory bool) error {
	if r.UsesRepoMemory() && !hasRepoMemory {
		return fmt.Errorf("%s backend %q requires tools.repo-memory", FieldName, BackendRepoMemory)
	}
	return nil
}

// DryRun returns the suppressed guardrail state for dry-run compilation and
// any per-run credit limit override that should bound the dry-run agent.
func (r Resolved) DryRun(hasPerRunLimit, perRunDisabled bool) (Resolved, DryRunOverride) {
	suppressed := Resolved{Disabled: true}
	if !r.HasLimit() || hasPerRunLimit {
		return suppressed, DryRunOverride{}
	}
	if !r.Explicit {
		if !perRunDisabled {
			return suppressed, DryRunOverride{}
		}
		return suppressed, DryRunOverride{
			Set:     true,
			Numeric: constants.DefaultMaxAICredits,
			Raw:     strconv.FormatInt(constants.DefaultMaxAICredits, 10),
		}
	}
	limit := strings.TrimSpace(r.Limit)
	if isExpression(limit) {
		return suppressed, DryRunOverride{
			Set: true,
			Raw: limit,
		}
	}
	return suppressed, DryRunOverride{
		Set:     true,
		Numeric: parseNumericLimit(limit),
		Raw:     limit,
	}
}

// Decode decodes a workflow's max-daily-ai-credits section (scalar number,
// K/M-suffixed numeric string, -1 disable sentinel, Actions expression, or
// object form) and validates its shape and field values.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	if rawMap, ok := section.(map[string]any); ok {
		return decodeMap(rawMap)
	}
	value, disabled, err := decodeLimitValue(section)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Present:  true,
		Value:    value,
		Disabled: disabled,
	}, nil
}

// Resolve merges decoded main and ordered imported configurations into a
// Resolved guardrail state.
//
// Precedence matches existing compiler behavior:
//   - Limit, backend, and continue-on-error each come from main when set,
//     otherwise from the first non-null import that sets max-daily-ai-credits.
//   - github-app comes only from main.
//   - -1 in main removes guardrail wiring (Disabled=true), whereas -1 from an
//     import clears the limit while keeping guardrail wiring enabled.
//   - When no limit or disable is set anywhere, the runtime default expression
//     is used with Explicit=false.
func Resolve(main Config, imports []Config) Resolved {
	var firstImport Config
	for _, imp := range imports {
		if imp.Present {
			firstImport = imp
			break
		}
	}

	resolved := Resolved{
		Disabled:  main.Disabled,
		GitHubApp: cloneGitHubApp(main.GitHubApp),
	}

	switch {
	case main.Disabled:
		log.Print("Resolved max-daily-ai-credits disable from workflow frontmatter")
		resolved.Explicit = true
	case main.Value != "":
		log.Print("Resolved max-daily-ai-credits from workflow frontmatter")
		resolved.Limit = main.Value
		resolved.Explicit = true
	case firstImport.Disabled:
		log.Print("Resolved max-daily-ai-credits disable from imported config")
		resolved.Explicit = true
	case firstImport.Value != "":
		log.Print("Resolved max-daily-ai-credits from imported config")
		resolved.Limit = firstImport.Value
		resolved.Explicit = true
	default:
		log.Print("No frontmatter or imported max-daily-ai-credits value; falling back to runtime default")
		resolved.Limit = compilerenv.BuildDefaultMaxDailyAICreditsExpression(constants.DefaultMaxDailyAICredits)
	}

	if main.BackendSet {
		resolved.Backend = main.Backend
	} else if firstImport.BackendSet {
		resolved.Backend = firstImport.Backend
	}

	if main.ContinueOnErrorSet {
		resolved.ContinueOnError = main.ContinueOnError
	} else if firstImport.ContinueOnErrorSet {
		resolved.ContinueOnError = firstImport.ContinueOnError
	}

	return resolved
}

func decodeMap(rawMap map[string]any) (Config, error) {
	rawValue, hasValue := rawMap["value"]
	if !hasValue {
		return Config{}, fmt.Errorf("%s object form requires a 'value' field", FieldName)
	}
	value, disabled, err := decodeLimitValue(rawValue)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Present:  true,
		Value:    value,
		Disabled: disabled,
	}

	if rawBackend, ok := rawMap["backend"].(string); ok {
		backend := strings.TrimSpace(rawBackend)
		switch backend {
		case "", BackendRepoMemory:
		default:
			return Config{}, fmt.Errorf("%s backend must be %q, got %q", FieldName, BackendRepoMemory, backend)
		}
		cfg.Backend = backend
		cfg.BackendSet = true
	}

	if continueOnError, ok := rawMap["continue-on-error"].(bool); ok {
		cfg.ContinueOnError = continueOnError
		cfg.ContinueOnErrorSet = true
	}

	if appMap, ok := rawMap["github-app"].(map[string]any); ok {
		app := githubapp.Parse(appMap)
		if (app.AppID != "" && app.PrivateKey != "") || app.IgnoreIfMissing {
			cfg.GitHubApp = app
		}
	}

	return cfg, nil
}

func decodeLimitValue(raw any) (string, bool, error) {
	if val, ok := typeutil.ParseIntValue(raw); ok {
		if val < -1 {
			return "", false, fmt.Errorf("%s must be -1 (disable) or a positive integer, got %d", FieldName, val)
		}
		if val == -1 {
			return "", true, nil
		}
		if val > 0 {
			return strconv.Itoa(val), false, nil
		}
		return "", false, nil
	}

	rawStr, ok := raw.(string)
	if !ok {
		return "", false, nil
	}

	trimmed := strings.TrimSpace(rawStr)
	if trimmed == "" {
		return "", false, nil
	}
	if trimmed == "-1" {
		return "", true, nil
	}
	if normalized, ok := typeutil.NormalizeInt64KMSuffix(trimmed); ok {
		return normalized, false, nil
	}
	if isExpression(trimmed) {
		return trimmed, false, nil
	}
	return "", false, nil
}

func isExpression(source string) bool {
	spans, err := actionslanguageservice.ExtractExpressions(source)
	return err == nil && len(spans) == 1 && spans[0].Start == 0 && spans[0].End == len(source)
}

func parseNumericLimit(raw string) int64 {
	if raw == "-1" {
		return -1
	}
	if parsed, ok := typeutil.ParseInt64KMSuffix(raw); ok {
		return parsed
	}
	return 0
}

func cloneGitHubApp(app *githubapp.Config) *githubapp.Config {
	if app == nil {
		return nil
	}
	cp := *app
	if app.Repositories != nil {
		cp.Repositories = slices.Clone(app.Repositories)
	}
	if app.Permissions != nil {
		cp.Permissions = maps.Clone(app.Permissions)
	}
	return &cp
}
