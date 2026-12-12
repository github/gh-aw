// Package modelpolicy owns decoding, import merging, policy/pricing/routing
// resolution, and dry-run adaptive-routing suppression for the top-level
// models, model-routing, and model frontmatter settings.
package modelpolicy

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/validationerror"
)

const (
	ModelsFieldName       = "models"
	ModelRoutingFieldName = "model-routing"
	ModelFieldName        = "model"

	policyAllowedKey  = "allowed"
	policyBlockedKey  = "blocked"
	providersKey      = "providers"
	defaultPricingKey = "default-ai-credits-pricing"
)

// ValidationError is a structured model-policy validation error implementing
// validationerror.ValidationError.
type ValidationError struct {
	validationerror.Payload
}

func (e *ValidationError) Error() string {
	header := fmt.Sprintf("Validation failed for field '%s'", e.Field)
	return validationerror.Format(header, e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{
		Payload: validationerror.Payload{
			Field:      field,
			Value:      value,
			Reason:     reason,
			Suggestion: suggestion,
		},
	}
}

// PricingConfig holds per-token pricing rates ($/1M tokens) used as a fallback
// for models not in the AWF built-in pricing table.
type PricingConfig struct {
	Input       float64  `yaml:"input" json:"input"`
	Output      float64  `yaml:"output" json:"output"`
	CachedInput *float64 `yaml:"cache_read,omitempty" json:"cachedInput,omitempty"`
	CacheWrite  *float64 `yaml:"cache_write,omitempty" json:"cacheWrite,omitempty"`
	Reasoning   *float64 `yaml:"reasoning,omitempty" json:"reasoning,omitempty"`
}

func clonePricingConfig(p *PricingConfig) *PricingConfig {
	if p == nil {
		return nil
	}
	out := *p
	if p.CachedInput != nil {
		v := *p.CachedInput
		out.CachedInput = &v
	}
	if p.CacheWrite != nil {
		v := *p.CacheWrite
		out.CacheWrite = &v
	}
	if p.Reasoning != nil {
		v := *p.Reasoning
		out.Reasoning = &v
	}
	return &out
}

// AutoRoutingOutcome records how the compiler handled an authored main-agent
// `model: auto` or `model: copilot/auto` value.
type AutoRoutingOutcome struct {
	// AuthoredModel is "auto" or "copilot/auto".
	AuthoredModel string
	// EngineID is the resolved engine ID (e.g. "copilot", "claude", "codex", "pi").
	EngineID string
	// FromImport is true when the effective `auto` / `copilot/auto` model came
	// from an imported file rather than the main workflow's own frontmatter.
	FromImport bool
	// Routed is true when the workflow passed both eligibility stages and was
	// normalized to model: router.
	Routed bool
	// AlreadyConfiguredRouting is true when an explicit model-routing block was
	// already configured alongside `model: auto` and continues to take effect.
	AlreadyConfiguredRouting bool
	// AddedGitHubProvider is true when copilot/auto on claude or codex inferred
	// engine.model-provider: github so routing stays on GitHub Copilot.
	AddedGitHubProvider bool
	// CanAutoFix is true when `gh aw fix` can safely rewrite the workflow in place.
	CanAutoFix bool
	// Reason explains why routing did not apply when Routed is false.
	Reason string
}

// AdaptiveSetting records the resolved model-routing.adaptive preference before
// cross-feature eligibility checks determine whether adaptive routing is active.
type AdaptiveSetting struct {
	Enabled  bool
	Explicit bool
}

// Section holds the raw frontmatter entries owned by the modelpolicy slice.
type Section struct {
	Models          any
	HasModels       bool
	ModelRouting    any
	HasModelRouting bool
	Model           any
	HasModel        bool
}

// Config holds decoded per-workflow or per-import model policy, pricing, and
// top-level routing settings. Its zero value means none were configured.
type Config struct {
	Aliases                      map[string][]string
	HasDefaultAlias              bool
	Allowed                      []string
	Blocked                      []string
	Providers                    map[string]any
	DefaultPricing               *PricingConfig
	ModelDeclared                bool
	Model                        string
	RouterDisabled               bool
	RoutingDeclared              bool
	ShortlistDeclared            bool
	Shortlist                    []string
	Adaptive                     *bool
	Warnings                     []string
	InvalidDefaultPricingWarning string

	policyErr   error
	adaptiveErr error
}

// ValidatePolicy returns any decode error in top-level models or model fields.
func (c Config) ValidatePolicy() error { return c.policyErr }

// ValidateAdaptive returns any validation error in model-routing.adaptive.
func (c Config) ValidateAdaptive() error { return c.adaptiveErr }

// Validate returns the first policy or adaptive validation error on c.
func (c Config) Validate() error {
	if c.policyErr != nil {
		return c.policyErr
	}
	return c.adaptiveErr
}

// ImportEntry pairs an imported workflow's path with its decoded Config in the
// original breadth-first import order.
type ImportEntry struct {
	Path   string
	Config Config
}

// ImportFact exposes one import's decoded top-level model and explicit router
// opt-out facts in original breadth-first import order so the engine subsystem
// can combine them with preference-only engine.model entries in one shared fold.
type ImportFact struct {
	Path           string
	ModelDeclared  bool
	Model          string
	RouterDisabled bool
}

// ResolveOptions carries external facts needed to resolve model policy settings
// without file I/O or compiler imports.
type ResolveOptions struct {
	// BuiltinAliases is the canonical read-only builtin model alias map.
	// When neither the main workflow nor any import defines aliases, Resolve
	// returns BuiltinAliases directly so callers preserve the read-only fast path.
	BuiltinAliases map[string][]string
	// RepoAdaptiveRouting is the repository-level aw.json model_routing.adaptive default.
	RepoAdaptiveRouting bool
}

// Resolved holds the resolved model policy, pricing, and routing settings for a
// compiled workflow. Its zero value means no model policy overrides were set.
type Resolved struct {
	Aliases                map[string][]string
	MainAliases            map[string][]string
	ImportedAliases        []map[string][]string
	Allowed                []string
	Blocked                []string
	Costs                  map[string]any
	DefaultPricing         *PricingConfig
	MainModelDeclared      bool
	MainModel              string
	MainHasDefaultAlias    bool
	MainRoutingDeclared    bool
	MainRouterDisabled     bool
	ImportedRouterDisabled bool
	ImportFacts            []ImportFact
	RouterShortlist        []string
	AdaptiveSetting        AdaptiveSetting
	AdaptiveRouting        bool
	AutoRouting            *AutoRoutingOutcome
	Warnings               []string

	policyErr   error
	adaptiveErr error
}

// ValidatePolicy returns any main-workflow decode error in models or model.
func (r Resolved) ValidatePolicy() error { return r.policyErr }

// ValidateAdaptive returns any main-workflow validation error in model-routing.adaptive.
func (r Resolved) ValidateAdaptive() error { return r.adaptiveErr }

// Validate returns the first policy or adaptive validation error on r.
func (r Resolved) Validate() error {
	if r.policyErr != nil {
		return r.policyErr
	}
	return r.adaptiveErr
}

// DryRun returns a copy of r with adaptive routing suppressed so dry-run
// compilations never prepare or publish routing history branches.
func (r Resolved) DryRun() Resolved {
	r.AdaptiveRouting = false
	return r
}

// DeclaresMainModelOrRoutingChoice reports whether the main workflow declares a
// top-level model, a default ("") alias, or a top-level model-routing choice
// (anything other than an adaptive-only model-routing object).
func (r Resolved) DeclaresMainModelOrRoutingChoice() bool {
	return r.MainModelDeclared || r.MainHasDefaultAlias || r.MainRoutingDeclared
}

// HasCustomAutoAlias reports whether the main workflow or any import declares
// its own `auto` alias under `models:`.
func (r Resolved) HasCustomAutoAlias() bool {
	if _, ok := r.MainAliases["auto"]; ok {
		return true
	}
	for _, imported := range r.ImportedAliases {
		if _, ok := imported["auto"]; ok {
			return true
		}
	}
	return false
}

// DeclaresRoutingChoice reports whether a raw top-level `model-routing` value
// declares a routing choice (for example `false` or an object with
// `allowed-models`). An object setting only `adaptive` observes a choice made
// elsewhere and is not itself a model choice.
func DeclaresRoutingChoice(raw any, present bool) bool {
	if !present {
		return false
	}
	if block, ok := raw.(map[string]any); ok {
		_, exists := block["allowed-models"]
		return exists
	}
	return true
}

// IsRouterDisabled reports whether a raw top-level `model-routing` value is an
// explicit boolean `false` opt-out.
func IsRouterDisabled(raw any) bool {
	enabled, ok := raw.(bool)
	return ok && !enabled
}

// DecodeTopLevelModel extracts the string value from a raw top-level `model`
// frontmatter entry, returning "" when absent or non-string.
func DecodeTopLevelModel(raw any) string {
	s, _ := raw.(string)
	return s
}

// IsAuthoredAutoModelValue reports whether model is an exact bare `auto` or
// `copilot/auto` value (no query parameters or Actions expressions).
func IsAuthoredAutoModelValue(model string) (string, bool) {
	trimmed := strings.TrimSpace(model)
	if trimmed == "auto" || trimmed == "copilot/auto" {
		return trimmed, true
	}
	return "", false
}

// KeepAutoRoutingOutcome constructs a non-routed AutoRoutingOutcome.
func KeepAutoRoutingOutcome(authored, engineID string, fromImport bool, reason string) *AutoRoutingOutcome {
	return &AutoRoutingOutcome{
		AuthoredModel: authored,
		EngineID:      engineID,
		FromImport:    fromImport,
		Routed:        false,
		Reason:        reason,
	}
}

// RoutedAutoRoutingOutcome constructs a routed AutoRoutingOutcome.
func RoutedAutoRoutingOutcome(authored, engineID string, fromImport, addedGitHubProvider, canPinLocalProvider bool) *AutoRoutingOutcome {
	return &AutoRoutingOutcome{
		AuthoredModel:       authored,
		EngineID:            engineID,
		FromImport:          fromImport,
		Routed:              true,
		AddedGitHubProvider: addedGitHubProvider,
		CanAutoFix:          !fromImport && (!addedGitHubProvider || canPinLocalProvider),
	}
}

// Decode decodes the main workflow's models, model-routing, and top-level model
// sections. Non-engine-inspection errors (invalid models/model types or
// non-boolean model-routing.adaptive) are recorded on the returned Config and
// surfaced through ValidatePolicy / ValidateAdaptive on the compilation path so
// engine-identity inspection continues to work on workflows with unrelated typos.
func Decode(section Section) Config {
	var cfg Config

	if section.HasModel {
		cfg.ModelDeclared = true
		if section.Model != nil {
			if s, ok := section.Model.(string); ok {
				cfg.Model = s
			} else {
				cfg.policyErr = fmt.Errorf("model must be a string, got %T", section.Model)
			}
		}
	}

	decodeMainModels(&cfg, section.Models)
	decodeMainModelRouting(&cfg, section.ModelRouting, section.HasModelRouting)
	return cfg
}

func decodeMainModels(cfg *Config, raw any) {
	if raw == nil {
		return
	}
	rawModels, ok := raw.(map[string]any)
	if !ok {
		if cfg.policyErr == nil {
			cfg.policyErr = fmt.Errorf("models must be an object, got %T", raw)
		}
		return
	}
	cfg.Allowed = parsePolicyListLenient(rawModels[policyAllowedKey])
	cfg.Blocked = parsePolicyListLenient(rawModels[policyBlockedKey])
	if providers, ok := rawModels[providersKey].(map[string]any); ok && len(providers) > 0 {
		normalized, ok := normalizeJSONObject(providers)
		if !ok {
			if cfg.policyErr == nil {
				cfg.policyErr = errors.New("models.providers contains a non-JSON-serializable value")
			}
		} else if len(normalized) > 0 {
			cfg.Providers = normalized
		}
	}
	if pricingObj, ok := rawModels[defaultPricingKey].(map[string]any); ok {
		cfg.DefaultPricing = decodePricingObject(pricingObj)
	}
	aliases := make(map[string][]string)
	for key, value := range rawModels {
		if isReservedModelsKey(key) {
			continue
		}
		if key == "" {
			cfg.HasDefaultAlias = true
		}
		entries := decodeMainAliasEntries(value)
		if len(entries) > 0 {
			aliases[key] = entries
		}
	}
	if len(aliases) > 0 {
		cfg.Aliases = aliases
	}
}

func decodeMainModelRouting(cfg *Config, raw any, present bool) {
	cfg.RoutingDeclared = DeclaresRoutingChoice(raw, present)
	cfg.RouterDisabled = IsRouterDisabled(raw)

	block, ok := raw.(map[string]any)
	if !ok {
		return
	}
	if list, exists := block["allowed-models"]; exists {
		cfg.ShortlistDeclared = true
		cfg.Shortlist = parseStringSlice(list, true)
	}
	if value, exists := block["adaptive"]; exists {
		enabled, ok := value.(bool)
		if !ok {
			cfg.adaptiveErr = newValidationError("model-routing.adaptive", fmt.Sprint(value), "expected a boolean", "Set adaptive to true or false.")
			return
		}
		cfg.Adaptive = &enabled
	}
}

// DecodeImport decodes models, model-routing, and top-level model settings from
// one imported Markdown document. Malformed imported values are skipped with
// warnings rather than failing compilation, matching legacy import extraction.
func DecodeImport(section Section, importPath string) Config {
	var cfg Config

	if section.HasModel {
		cfg.ModelDeclared = true
		if s, ok := section.Model.(string); ok {
			cfg.Model = s
		}
	}

	decodeImportedModels(&cfg, section.Models, section.HasModels, importPath)
	decodeImportedModelRouting(&cfg, section.ModelRouting)
	return cfg
}

func decodeImportedModels(cfg *Config, raw any, present bool, importPath string) {
	if !present || raw == nil {
		return
	}
	// Round-trip through JSON to match legacy extractFieldJSONFromMap behavior:
	// non-JSON-serializable relaxed imports are skipped silently, and numeric
	// provider pricing values preserve canonical JSON representation.
	normalized, ok := normalizeJSONValue(raw)
	if !ok {
		return
	}
	rawModels, ok := normalized.(map[string]any)
	if !ok {
		cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("import %q: models field is not a valid object; skipping invalid value", importPath))
		return
	}
	if len(rawModels) == 0 {
		return
	}
	if value, exists := rawModels[policyAllowedKey]; exists {
		cfg.Allowed = parseImportedPolicyField(value, policyAllowedKey, importPath, &cfg.Warnings)
	}
	if value, exists := rawModels[policyBlockedKey]; exists {
		cfg.Blocked = parseImportedPolicyField(value, policyBlockedKey, importPath, &cfg.Warnings)
	}
	if providers, exists := rawModels[providersKey]; exists {
		if sanitized, ok := sanitizeImportedProviders(providers, importPath, &cfg.Warnings); ok {
			cfg.Providers = sanitized
		}
	}
	if defaultPricing, exists := rawModels[defaultPricingKey]; exists {
		if pricingObj, ok := defaultPricing.(map[string]any); ok {
			cfg.DefaultPricing = decodePricingObject(pricingObj)
		} else {
			cfg.InvalidDefaultPricingWarning = fmt.Sprintf("import %q: models.default-ai-credits-pricing must be an object; skipping invalid value", importPath)
		}
	}

	aliases := make(map[string][]string)
	for key, value := range rawModels {
		if isReservedModelsKey(key) {
			continue
		}
		entries := parseStringSlice(value, true)
		if len(entries) > 0 {
			aliases[key] = entries
		}
	}
	if len(aliases) > 0 {
		cfg.Aliases = aliases
	}
}

func decodeImportedModelRouting(cfg *Config, raw any) {
	switch routing := raw.(type) {
	case bool:
		if !routing {
			cfg.RouterDisabled = true
		}
	case map[string]any:
		if list, ok := routing["allowed-models"]; ok {
			cfg.ShortlistDeclared = true
			cfg.Shortlist = parseStringSlice(list, true)
		}
		if enabled, ok := routing["adaptive"].(bool); ok {
			cfg.Adaptive = &enabled
		}
	}
}

// Resolve merges main and ordered imported model policy, pricing, alias,
// shortlist, and adaptive-routing settings using the repository's precedence rules.
func Resolve(main Config, imports []ImportEntry, opts ResolveOptions) (Resolved, error) {
	resolved := Resolved{
		MainAliases:         cloneAliasMap(main.Aliases),
		MainModelDeclared:   main.ModelDeclared,
		MainModel:           main.Model,
		MainHasDefaultAlias: main.HasDefaultAlias,
		MainRoutingDeclared: main.RoutingDeclared,
		MainRouterDisabled:  main.RouterDisabled,
		policyErr:           main.policyErr,
		adaptiveErr:         main.adaptiveErr,
	}

	var (
		importedAliases  []map[string][]string
		mergedProviders  map[string]any
		allowedSet       map[string]struct{}
		blockedSet       map[string]struct{}
		importedPricing  *PricingConfig
		importedAdaptive *bool
		shortlists       [][]string
	)
	if len(imports) > 0 {
		resolved.ImportFacts = make([]ImportFact, 0, len(imports))
	}

	for _, imp := range imports {
		cfg := imp.Config
		resolved.ImportFacts = append(resolved.ImportFacts, ImportFact{
			Path:           imp.Path,
			ModelDeclared:  cfg.ModelDeclared,
			Model:          cfg.Model,
			RouterDisabled: cfg.RouterDisabled,
		})
		if cfg.RouterDisabled {
			resolved.ImportedRouterDisabled = true
		}
		resolved.Warnings = append(resolved.Warnings, cfg.Warnings...)
		if len(cfg.Aliases) > 0 {
			importedAliases = append(importedAliases, cloneAliasMap(cfg.Aliases))
		}
		addPolicyTerms(&allowedSet, cfg.Allowed)
		addPolicyTerms(&blockedSet, cfg.Blocked)
		mergedProviders = mergeProvidersLayer(mergedProviders, cfg.Providers)
		if importedPricing == nil {
			if cfg.DefaultPricing != nil {
				importedPricing = cfg.DefaultPricing
			} else if cfg.InvalidDefaultPricingWarning != "" {
				resolved.Warnings = append(resolved.Warnings, cfg.InvalidDefaultPricingWarning)
			}
		}
		if importedAdaptive == nil && cfg.Adaptive != nil {
			v := *cfg.Adaptive
			importedAdaptive = &v
		}
		if cfg.ShortlistDeclared {
			shortlists = append(shortlists, cfg.Shortlist)
		}
	}

	if main.ShortlistDeclared {
		shortlists = append(shortlists, main.Shortlist)
	}
	shortlist, err := resolveShortlists(shortlists)
	if err != nil {
		return Resolved{}, err
	}
	resolved.RouterShortlist = shortlist
	resolved.ImportedAliases = importedAliases
	resolved.Aliases = MergeAliases(importedAliases, resolved.MainAliases, opts.BuiltinAliases)

	mergedProviders = mergeProvidersLayer(mergedProviders, main.Providers)
	if len(mergedProviders) > 0 {
		resolved.Costs = map[string]any{providersKey: mergedProviders}
	}

	addPolicyTerms(&allowedSet, main.Allowed)
	addPolicyTerms(&blockedSet, main.Blocked)
	resolved.Allowed, resolved.Blocked = finalizePolicySets(allowedSet, blockedSet)

	if main.DefaultPricing != nil {
		resolved.DefaultPricing = clonePricingConfig(main.DefaultPricing)
	} else {
		resolved.DefaultPricing = clonePricingConfig(importedPricing)
	}

	resolved.AdaptiveSetting = resolveAdaptiveSetting(main.Adaptive, importedAdaptive, opts.RepoAdaptiveRouting)
	return resolved, nil
}

// MergeAliases merges model alias definitions across three layers:
// builtinAliases (lowest) -> importedModels (first import wins per key) -> mainModels (highest).
// When both importedModels and mainModels are empty, builtinAliases is returned
// directly without copying to preserve the shared read-only fast path.
func MergeAliases(importedModels []map[string][]string, mainModels map[string][]string, builtinAliases map[string][]string) map[string][]string {
	if len(importedModels) == 0 && len(mainModels) == 0 {
		return builtinAliases
	}

	merged := make(map[string][]string, len(builtinAliases)+len(mainModels))
	maps.Copy(merged, builtinAliases)
	for _, importedMap := range slices.Backward(importedModels) {
		maps.Copy(merged, importedMap)
	}
	maps.Copy(merged, mainModels)
	for k, v := range merged {
		merged[k] = slices.Clone(v)
	}
	return merged
}

func resolveShortlists(shortlists [][]string) ([]string, error) {
	if len(shortlists) > 1 {
		return nil, newValidationError(
			"model-routing.allowed-models",
			"",
			"more than one top-level router shortlist is configured",
			"Declare allowed-models once, in the workflow or in one of its imports.",
		)
	}
	if len(shortlists) == 1 {
		if len(shortlists[0]) == 0 {
			return nil, newValidationError(
				"model-routing.allowed-models",
				"",
				"the router shortlist is empty",
				"Specify at least one candidate model or alias.",
			)
		}
		return slices.Clone(shortlists[0]), nil
	}
	return nil, nil
}

func resolveAdaptiveSetting(mainAdaptive, importedAdaptive *bool, repoDefault bool) AdaptiveSetting {
	if mainAdaptive != nil {
		return AdaptiveSetting{Enabled: *mainAdaptive, Explicit: true}
	}
	if importedAdaptive != nil {
		return AdaptiveSetting{Enabled: *importedAdaptive, Explicit: true}
	}
	return AdaptiveSetting{Enabled: repoDefault}
}

func addPolicyTerms(target *map[string]struct{}, terms []string) {
	for _, model := range terms {
		if model == "" {
			continue
		}
		if *target == nil {
			*target = make(map[string]struct{}, len(terms))
		}
		(*target)[model] = struct{}{}
	}
}

func finalizePolicySets(allowedSet, blockedSet map[string]struct{}) ([]string, []string) {
	if len(allowedSet) == 0 && len(blockedSet) == 0 {
		return nil, nil
	}
	allowed := make([]string, 0, len(allowedSet))
	for model := range allowedSet {
		allowed = append(allowed, model)
	}
	blocked := make([]string, 0, len(blockedSet))
	for model := range blockedSet {
		blocked = append(blocked, model)
	}
	allowed = FilterAllowedConflicts(allowed, blockedSet)
	slices.Sort(allowed)
	slices.Sort(blocked)
	return allowed, blocked
}

// FilterAllowedConflicts removes entries from allowed that conflict with any
// entry in blockedSet, matching exact names and bidirectional glob patterns.
func FilterAllowedConflicts(allowed []string, blockedSet map[string]struct{}) []string {
	if len(allowed) == 0 || len(blockedSet) == 0 {
		return allowed
	}
	filtered := make([]string, 0, len(allowed))
	for _, model := range allowed {
		if modelConflictsWithBlocked(model, blockedSet) {
			continue
		}
		filtered = append(filtered, model)
	}
	return filtered
}

func modelConflictsWithBlocked(model string, blockedSet map[string]struct{}) bool {
	for blocked := range blockedSet {
		if blocked == model {
			return true
		}
		if modelPolicyPatternMatches(blocked, model) {
			return true
		}
		if modelPolicyPatternMatches(model, blocked) {
			return true
		}
	}
	return false
}

func modelPolicyPatternMatches(pattern, value string) bool {
	if pattern == value {
		return true
	}
	if !strings.ContainsAny(pattern, "*?") {
		return false
	}
	re := "^" + regexp.QuoteMeta(pattern) + "$"
	re = strings.ReplaceAll(re, `\*`, ".*")
	re = strings.ReplaceAll(re, `\?`, ".")
	matched, err := regexp.MatchString(re, value)
	return err == nil && matched
}

func mergeProvidersLayer(acc, overlay map[string]any) map[string]any {
	if len(overlay) == 0 {
		return acc
	}
	if acc == nil {
		return maps.Clone(overlay)
	}
	for providerName, overlayProviderAny := range overlay {
		overlayProvider, ok := overlayProviderAny.(map[string]any)
		if !ok {
			acc[providerName] = overlayProviderAny
			continue
		}
		baseProvider, _ := acc[providerName].(map[string]any)
		baseModels, _ := baseProvider["models"].(map[string]any)
		overlayModels, _ := overlayProvider["models"].(map[string]any)

		mergedProvider := make(map[string]any, len(baseProvider)+len(overlayProvider))
		maps.Copy(mergedProvider, baseProvider)
		for k, v := range overlayProvider {
			if k != "models" {
				mergedProvider[k] = v
			}
		}
		mergedModels := make(map[string]any, len(baseModels)+len(overlayModels))
		maps.Copy(mergedModels, baseModels)
		maps.Copy(mergedModels, overlayModels)
		mergedProvider["models"] = mergedModels
		acc[providerName] = mergedProvider
	}
	return acc
}

func normalizeJSONValue(raw any) (any, bool) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	var normalized any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return nil, false
	}
	return normalized, true
}

func normalizeJSONObject(raw map[string]any) (map[string]any, bool) {
	normalized, ok := normalizeJSONValue(raw)
	if !ok {
		return nil, false
	}
	obj, ok := normalized.(map[string]any)
	return obj, ok
}

func isReservedModelsKey(key string) bool {
	return key == providersKey || key == defaultPricingKey || isPolicyKey(key)
}

func isPolicyKey(key string) bool {
	return key == policyAllowedKey || key == policyBlockedKey
}

func decodeMainAliasEntries(value any) []string {
	switch v := value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		var entries []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				entries = append(entries, s)
			}
		}
		return entries
	default:
		return nil
	}
}

func parseStringSlice(value any, keepEmpty bool) []string {
	switch values := value.(type) {
	case []string:
		if keepEmpty {
			if len(values) == 0 {
				return nil
			}
			return slices.Clone(values)
		}
		result := make([]string, 0, len(values))
		for _, s := range values {
			if s != "" {
				result = append(result, s)
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case []any:
		result := make([]string, 0, len(values))
		for _, v := range values {
			if s, ok := v.(string); ok {
				if s == "" && !keepEmpty {
					continue
				}
				result = append(result, s)
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	default:
		return nil
	}
}

func parsePolicyListLenient(value any) []string {
	switch values := value.(type) {
	case []string:
		return parseStringSlice(values, false)
	case []any:
		return parseStringSlice(values, false)
	default:
		return nil
	}
}

func parseImportedPolicyField(value any, fieldName, importPath string, warnings *[]string) []string {
	switch values := value.(type) {
	case []string:
		result := make([]string, 0, len(values))
		for _, s := range values {
			if s == "" {
				*warnings = append(*warnings, fmt.Sprintf("import %q: models.%s contains an empty string entry; skipping invalid entry", importPath, fieldName))
				continue
			}
			result = append(result, s)
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case []any:
		result := make([]string, 0, len(values))
		for _, v := range values {
			s, ok := v.(string)
			if !ok {
				*warnings = append(*warnings, fmt.Sprintf("import %q: models.%s contains a non-string entry; skipping invalid entry", importPath, fieldName))
				continue
			}
			if s == "" {
				*warnings = append(*warnings, fmt.Sprintf("import %q: models.%s contains an empty string entry; skipping invalid entry", importPath, fieldName))
				continue
			}
			result = append(result, s)
		}
		if len(result) == 0 {
			return nil
		}
		return result
	default:
		*warnings = append(*warnings, fmt.Sprintf("import %q: models.%s must be an array; skipping invalid value", importPath, fieldName))
		return nil
	}
}

func sanitizeImportedProviders(providers any, importPath string, warnings *[]string) (map[string]any, bool) {
	providerMap, ok := providers.(map[string]any)
	if !ok || len(providerMap) == 0 {
		*warnings = append(*warnings, fmt.Sprintf("import %q: models.providers must be a non-empty object; skipping invalid value", importPath))
		return nil, false
	}
	sanitized := make(map[string]any, len(providerMap))
	for _, providerName := range slices.Sorted(maps.Keys(providerMap)) {
		if isPolicyKey(providerName) {
			*warnings = append(*warnings, fmt.Sprintf("import %q: models.providers.%s is reserved for policy and ignored in cost data", importPath, providerName))
			continue
		}
		sanitized[providerName] = providerMap[providerName]
	}
	if len(sanitized) == 0 {
		*warnings = append(*warnings, fmt.Sprintf("import %q: models.providers must contain at least one non-policy provider key", importPath))
		return nil, false
	}
	return sanitized, true
}

func decodePricingObject(pricingObj map[string]any) *PricingConfig {
	if pricingObj == nil {
		return nil
	}
	var input, output float64
	if v, ok := toFloat64(pricingObj["input"]); ok {
		input = v
	}
	if v, ok := toFloat64(pricingObj["output"]); ok {
		output = v
	}
	var cachedInput *float64
	if v, ok := toFloat64(pricingObj["cache_read"]); ok {
		cachedInput = &v
	}
	var cacheWrite *float64
	if v, ok := toFloat64(pricingObj["cache_write"]); ok {
		cacheWrite = &v
	}
	var reasoning *float64
	if v, ok := toFloat64(pricingObj["reasoning"]); ok {
		reasoning = &v
	}
	return &PricingConfig{
		Input:       input,
		Output:      output,
		CachedInput: cachedInput,
		CacheWrite:  cacheWrite,
		Reasoning:   reasoning,
	}
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	default:
		return 0, false
	}
}

func cloneAliasMap(src map[string][]string) map[string][]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}
