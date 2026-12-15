// Package experiments owns decoding, validation, imported broker-setting
// merging, and storage-mode resolution for the top-level experiments
// frontmatter setting.
package experiments

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:experiments")

// FieldName is the frontmatter key for A/B testing experiments.
const FieldName = "experiments"

const (
	storageReservedKey   = "storage"
	brokerURLReservedKey = "broker-url"
)

// StorageMode controls how experiment state is persisted across runs.
type StorageMode string

const (
	// StorageCache uses GitHub Actions cache to persist experiment state.
	StorageCache StorageMode = "cache"

	// StorageRepo uses a git branch (repo-memory) to persist experiment state.
	// This is the default because experiment data is valuable and repo storage is more durable.
	StorageRepo StorageMode = "repo"

	// StorageBroker delegates assignment and reporting to an OIDC-authenticated broker.
	StorageBroker StorageMode = "broker"
)

// experimentNamePattern validates experiment names as identifier-style keys.
// Experiment names must match [a-zA-Z_][a-zA-Z0-9_]* so they can be used
// as GitHub Actions step output names and in ${{ experiments.<name> }} expressions without
// bracket notation. Names that do not match are skipped with a debug log.
var experimentNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// GuardrailMetric defines a metric threshold that must not degrade during an experiment.
// If the threshold is violated the experiment should be aborted regardless of primary metric outcome.
type GuardrailMetric struct {
	// Name is the metric to guard (e.g. "success_rate", "empty_output_rate").
	Name string `json:"name"`

	// Direction declares whether lower or higher values are preferred ("min" or "max").
	Direction string `json:"direction,omitempty"`

	// Threshold is a comparison expression (e.g. ">=0.95", "==0").
	Threshold string `json:"threshold"`
}

// ContinualConfig opts an existing A/B experiment into automatic traffic ramping.
// The first declared variant remains control and the second is the candidate.
type ContinualConfig struct {
	Seed string `json:"seed"`
	Ramp []int  `json:"ramp"`
}

// Notify specifies where to post significance alerts when an experiment reaches
// statistical significance.
type Notify struct {
	// Discussion is a GitHub discussion number to post a significance comment to.
	Discussion int `json:"discussion,omitempty"`

	// Issue is a GitHub issue number to post a significance comment to.
	Issue int `json:"issue,omitempty"`
}

// DecisionConfig configures deterministic interpretation of an experiment analysis.
type DecisionConfig struct {
	// MinimumEffect is the minimum absolute improvement required for promotion.
	MinimumEffect float64 `json:"minimum_effect,omitempty"`

	// RegressionTolerance is the maximum absolute regression tolerated before rejection.
	// When omitted, MinimumEffect is used.
	RegressionTolerance *float64 `json:"regression_tolerance,omitempty"`

	// Confidence is the required evidence threshold in the open interval (0, 1).
	// Frequentist analyses require p <= 1-confidence; Bayesian analyses use probability of superiority.
	Confidence float64 `json:"confidence,omitempty"`
}

// Experiment represents the rich metadata for a single A/B experiment.
// The bare-array form (e.g. prompt_style: [concise, verbose]) is normalized to this
// struct with only the Variants field populated.
type Experiment struct {
	// Variants is the ordered list of variant strings for this experiment (required, >= 2).
	Variants []string `json:"variants"`

	// Description is a human-readable explanation of what the experiment tests.
	Description string `json:"description,omitempty"`

	// Hypothesis states the null and alternative hypotheses for the experiment.
	// e.g. "H0: no change in aic. H1: concise reduces tokens by >=15%"
	Hypothesis string `json:"hypothesis,omitempty"`

	// Metric names the primary metric that should be observed (e.g. "aic").
	Metric string `json:"metric,omitempty"`

	// OutcomeWindow is the maturity duration for outcome-backed metrics; empty or "auto" learns it.
	OutcomeWindow string `json:"adoption_window,omitempty"`

	// SecondaryMetrics lists additional metrics to track alongside the primary metric.
	SecondaryMetrics []string `json:"secondary_metrics,omitempty"`

	// GuardrailMetrics defines thresholds that must not degrade during the experiment.
	// If any guardrail is violated the experiment should be aborted.
	GuardrailMetrics []GuardrailMetric `json:"guardrail_metrics,omitempty"`

	// MinSamples is the minimum number of runs required per variant before
	// statistical analysis is considered reliable.
	MinSamples int `json:"min_samples,omitempty"`

	// Weight holds an optional per-variant probability weight. When provided its length
	// must equal the length of Variants. Values are relative (they need not sum to 100).
	Weight []int `json:"weight,omitempty"`

	// Issue is an optional GitHub issue number that tracks this experiment.
	Issue int `json:"issue,omitempty"`

	// StartDate is an optional ISO-8601 date (YYYY-MM-DD) before which the experiment
	// is not active. When today is before this date the control variant (first variant)
	// is used.
	StartDate string `json:"start_date,omitempty"`

	// EndDate is an optional ISO-8601 date (YYYY-MM-DD) after which the experiment is
	// no longer active. When today is after this date the control variant is used.
	EndDate string `json:"end_date,omitempty"`

	// AnalysisType declares the statistical test used by automated reporting tooling.
	// Valid values: t_test, mann_whitney, proportion_test, bayesian_ab.
	AnalysisType string `json:"analysis_type,omitempty"`

	// Decision configures deterministic interpretation of the statistical analysis.
	Decision *DecisionConfig `json:"decision,omitempty"`

	// Tags are free-form labels for filtering experiments in dashboards.
	Tags []string `json:"tags,omitempty"`

	// Notify specifies where to post significance alerts when the experiment concludes.
	Notify *Notify `json:"notify,omitempty"`

	// Continual enables deterministic control/candidate assignment and automatic traffic ramping.
	Continual *ContinualConfig `json:"continual,omitempty"`
}

// Config holds decoded or resolved workflow experiments settings.
// Its zero value means no experiments or broker settings were configured.
type Config struct {
	// Experiments holds decoded A/B experiment definitions keyed by name.
	Experiments map[string]*Experiment

	// Storage is the persistence mode ("repo", "cache", or "broker").
	// Empty when unset; EffectiveStorage defaults an empty value to StorageRepo.
	Storage StorageMode

	// BrokerURL is the optional literal HTTPS broker endpoint.
	BrokerURL string

	// DryRunSuppressed disables persistent broker reporting and cache writes
	// while retaining ephemeral local variant picking for dry runs.
	DryRunSuppressed bool

	storageSet           bool
	brokerURLSet         bool
	brokerURLInvalidType bool
}

// DryRun returns a copy of c with persistent experiment storage suppressed.
func (c Config) DryRun() Config {
	if len(c.Experiments) == 0 {
		return c
	}
	c.DryRunSuppressed = true
	return c
}

// Variants derives the simple name -> variants map from Experiments.
// Returns nil when no experiments are declared.
func (c Config) Variants() map[string][]string {
	if len(c.Experiments) == 0 {
		return nil
	}
	result := make(map[string][]string, len(c.Experiments))
	for name, cfg := range c.Experiments {
		result[name] = cfg.Variants
	}
	return result
}

// EffectiveStorage returns the resolved storage mode, defaulting to StorageRepo
// when Storage is empty or unrecognized.
func (c Config) EffectiveStorage() StorageMode {
	switch c.Storage {
	case StorageCache, StorageRepo, StorageBroker:
		return c.Storage
	default:
		return StorageRepo
	}
}

// Decode decodes a workflow's experiments section into typed values without
// running cross-field or semantic validation (call Resolve / Validate /
// ValidateMetricReferences for compiler validation). Absent or nil values
// return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	rawMap, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("experiments must be an object, got %T", section)
	}
	if rawMap == nil {
		return Config{}, nil
	}

	cfg := decodeBrokerSettings(rawMap)

	var decoded map[string]*Experiment
	for name, val := range rawMap {
		if name == storageReservedKey || name == brokerURLReservedKey {
			continue
		}
		if !experimentNamePattern.MatchString(name) {
			log.Printf("Skipping experiment %q: name must match [a-zA-Z_][a-zA-Z0-9_]*", name)
			continue
		}
		exp := decodeExperiment(name, val)
		if exp != nil {
			if decoded == nil {
				decoded = make(map[string]*Experiment, len(rawMap))
			}
			decoded[name] = exp
		}
	}
	cfg.Experiments = decoded
	return cfg, nil
}

// DecodeImport decodes only importable broker settings (storage and broker-url)
// from an imported workflow's experiments section. Non-map values in relaxed
// non-workflow Markdown imports are ignored. Broker URL validation is deferred
// to Resolve so shadowed imported URLs do not block compilation.
func DecodeImport(section any) (Config, error) {
	rawMap, ok := section.(map[string]any)
	if !ok || rawMap == nil {
		return Config{}, nil
	}
	return decodeBrokerSettings(rawMap), nil
}

func decodeBrokerSettings(rawMap map[string]any) Config {
	var cfg Config
	if storageRaw, exists := rawMap[storageReservedKey]; exists {
		cfg.storageSet = true
		if s, ok := storageRaw.(string); ok {
			mode := StorageMode(s)
			switch mode {
			case StorageCache, StorageRepo, StorageBroker:
				cfg.Storage = mode
			default:
				log.Printf("Unknown experiments storage %q; falling back to %q", s, StorageRepo)
			}
		}
	}
	if brokerRaw, exists := rawMap[brokerURLReservedKey]; exists {
		cfg.brokerURLSet = true
		brokerURL, ok := brokerRaw.(string)
		if !ok || brokerURL == "" {
			cfg.brokerURLInvalidType = true
		} else {
			cfg.BrokerURL = brokerURL
		}
	}
	return cfg
}

// Resolve merges decoded main experiments settings with ordered imported broker
// settings and validates the winning broker-url. Imports contribute only
// storage: broker (when the first import declaring storage selects broker and
// the main workflow does not set storage) and the first imported broker-url
// (when the main workflow does not set broker-url). Experiment definitions come
// only from the main workflow.
func Resolve(main Config, imports []Config) (Config, error) {
	resolved := Config{
		Experiments:          main.Experiments,
		Storage:              main.Storage,
		BrokerURL:            main.BrokerURL,
		storageSet:           main.storageSet,
		brokerURLSet:         main.brokerURLSet,
		brokerURLInvalidType: main.brokerURLInvalidType,
	}

	var importedStorageSet bool
	var importedBrokerStorage bool
	for _, imp := range imports {
		if !importedStorageSet && imp.storageSet {
			importedStorageSet = true
			if imp.Storage == StorageBroker {
				importedBrokerStorage = true
			}
		}
		if !resolved.brokerURLSet && imp.brokerURLSet {
			resolved.BrokerURL = imp.BrokerURL
			resolved.brokerURLSet = true
			resolved.brokerURLInvalidType = imp.brokerURLInvalidType
		}
	}

	if !resolved.storageSet && importedBrokerStorage {
		resolved.Storage = StorageBroker
		resolved.storageSet = true
	}

	if resolved.storageSet || resolved.brokerURLSet || len(resolved.Experiments) > 0 {
		resolved.Storage = resolved.EffectiveStorage()
	}

	if resolved.brokerURLSet && (resolved.brokerURLInvalidType || resolved.BrokerURL == "") {
		return Config{}, errors.New("experiments.broker-url must be a non-empty string")
	}
	if err := ValidateBrokerURL(resolved.BrokerURL); err != nil {
		return Config{}, err
	}
	return resolved, nil
}

// ValidateBrokerURL verifies that a broker endpoint is a literal HTTPS URL
// without credentials, fragments, whitespace, or expression tokens.
func ValidateBrokerURL(value string) error {
	if value == "" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.ContainsAny(value, " \t\r\n\\#$") {
		return errors.New("experiments.broker-url must be a literal HTTPS URL without credentials or expressions")
	}
	return nil
}

// Validate checks self-contained experiment rules (broker URL, adoption window,
// continual ramp, and metric reference syntax).
func (c Config) Validate() error {
	return c.validate(false, nil, nil)
}

// ValidateMetricReferences validates self-contained experiment rules plus
// cross-feature eval and grader references against declared ID sets.
func (c Config) ValidateMetricReferences(evalIDs, graderIDs map[string]struct{}) error {
	return c.validate(true, evalIDs, graderIDs)
}

func (c Config) validate(checkTargets bool, evalIDs, graderIDs map[string]struct{}) error {
	if c.brokerURLSet && (c.brokerURLInvalidType || c.BrokerURL == "") {
		return errors.New("experiments.broker-url must be a non-empty string")
	}
	if err := ValidateBrokerURL(c.BrokerURL); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(c.Experiments)) {
		exp := c.Experiments[name]
		if exp == nil {
			continue
		}
		if err := validateExperiment(name, exp, checkTargets, evalIDs, graderIDs); err != nil {
			return err
		}
	}
	return nil
}

func validateExperiment(
	name string,
	exp *Experiment,
	checkTargets bool,
	evalIDs, graderIDs map[string]struct{},
) error {
	if exp.OutcomeWindow != "" && exp.OutcomeWindow != "auto" {
		window, err := time.ParseDuration(exp.OutcomeWindow)
		if err != nil || window <= 0 {
			return fmt.Errorf("experiments.%s.adoption_window: invalid value %q. Expected \"auto\" or a positive Go duration. Example: adoption_window: 72h", name, exp.OutcomeWindow)
		}
	}
	if exp.Continual != nil {
		if len(exp.Variants) != 2 {
			return fmt.Errorf("experiments.%s.continual: exactly two variants are required (control, candidate)", name)
		}
		if err := validateContinualRamp(name, exp.Continual); err != nil {
			return err
		}
	}
	if err := validateMetricRef(name, "metric", exp.Metric, checkTargets, evalIDs, graderIDs); err != nil {
		return err
	}
	for _, metric := range exp.SecondaryMetrics {
		if err := validateMetricRef(name, "secondary_metrics", metric, checkTargets, evalIDs, graderIDs); err != nil {
			return err
		}
	}
	for _, guardrail := range exp.GuardrailMetrics {
		if err := validateMetricRef(name, "guardrail_metrics", guardrail.Name, checkTargets, evalIDs, graderIDs); err != nil {
			return err
		}
	}
	return nil
}

func validateContinualRamp(name string, cfg *ContinualConfig) error {
	previous := 0
	for _, percentage := range cfg.Ramp {
		if percentage <= previous || percentage > 100 {
			return fmt.Errorf("experiments.%s.continual.ramp: expected strictly increasing percentages in range 1..100, for example [10,25,50]", name)
		}
		previous = percentage
	}
	return nil
}

func validateMetricRef(
	experimentName, field, metric string,
	checkTargets bool,
	evalIDs, graderIDs map[string]struct{},
) error {
	if strings.HasPrefix(strings.TrimSpace(metric), "outcome:") {
		return fmt.Errorf("experiments.%s.%s: outcome: metrics have been removed; use adoption:accepted or adoption:zero_touch", experimentName, field)
	}
	if kind, referencesOutcome := ParseMetricOutcomeReference(metric); referencesOutcome && kind == "" {
		return fmt.Errorf("experiments.%s.%s: unknown adoption metric %q. Expected adoption:accepted or adoption:zero_touch. Example: metric: adoption:accepted", experimentName, field, metric)
	}
	if referencedEvalID, referencesEval := ParseMetricEvalReference(metric); referencesEval {
		if referencedEvalID == "" {
			return fmt.Errorf("experiments.%s.%s: expected eval reference format eval:<question_id>; provide a declared eval question id", experimentName, field)
		}
		if checkTargets {
			if _, ok := evalIDs[referencedEvalID]; !ok {
				if len(evalIDs) == 0 {
					return fmt.Errorf("experiments.%s.%s: references eval %q but no evals are declared", experimentName, field, referencedEvalID)
				}
				return fmt.Errorf("experiments.%s.%s: references unknown eval %q", experimentName, field, referencedEvalID)
			}
		}
	}
	if referencedGraderID, referencesGrader := ParseMetricGraderReference(metric); referencesGrader {
		if referencedGraderID == "" {
			return fmt.Errorf("experiments.%s.%s: expected grader reference format grader:<grader_id>; provide a declared grader id", experimentName, field)
		}
		if checkTargets {
			if _, ok := graderIDs[referencedGraderID]; !ok {
				if len(graderIDs) == 0 {
					return fmt.Errorf("experiments.%s.%s: references grader %q but no graders are declared", experimentName, field, referencedGraderID)
				}
				return fmt.Errorf("experiments.%s.%s: references unknown grader %q", experimentName, field, referencedGraderID)
			}
		}
	}
	return nil
}

// ParseMetricEvalReference returns the referenced eval question ID when metric
// declares an eval-backed success metric.
// Supported forms:
//   - eval:<id>
//   - evals.<id>
//   - evals.<id>.<suffix> (suffix reserved for future derived metrics)
func ParseMetricEvalReference(metric string) (string, bool) {
	trimmed := strings.TrimSpace(metric)
	if trimmed == "" {
		return "", false
	}
	if rest, ok := strings.CutPrefix(trimmed, "eval:"); ok {
		return strings.TrimSpace(rest), true
	}
	if rest, ok := strings.CutPrefix(trimmed, "evals."); ok {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return "", true
		}
		id, _, _ := strings.Cut(rest, ".")
		return id, true
	}
	return "", false
}

// ParseMetricGraderReference returns the referenced grader ID when metric
// declares a grader-backed metric.
// Supported forms:
//   - grader:<id>
//   - graders.<id>
//   - graders.<id>.<suffix> (suffix reserved for future derived metrics)
func ParseMetricGraderReference(metric string) (string, bool) {
	trimmed := strings.TrimSpace(metric)
	if trimmed == "" {
		return "", false
	}
	if rest, ok := strings.CutPrefix(trimmed, "grader:"); ok {
		return strings.TrimSpace(rest), true
	}
	if rest, ok := strings.CutPrefix(trimmed, "graders."); ok {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return "", true
		}
		id, _, _ := strings.Cut(rest, ".")
		return id, true
	}
	return "", false
}

// ParseMetricOutcomeReference returns the adoption kind for a supported
// adoption:<kind> metric. An unrecognized kind retains the prefix match with an empty kind.
func ParseMetricOutcomeReference(metric string) (string, bool) {
	kind, ok := strings.CutPrefix(strings.TrimSpace(metric), "adoption:")
	if !ok {
		return "", false
	}
	switch strings.TrimSpace(kind) {
	case "accepted":
		return "accepted", true
	case "zero_touch":
		return "zero_touch", true
	default:
		return "", true
	}
}

func decodeExperiment(name string, val any) *Experiment {
	switch v := val.(type) {
	case []string, []any:
		variants := extractStringSlice(v)
		if len(variants) >= 2 {
			return &Experiment{Variants: variants}
		}
	case map[string]any:
		return decodeExperimentObject(name, v)
	}
	return nil
}

func decodeExperimentObject(name string, raw map[string]any) *Experiment {
	varRaw, ok := raw["variants"]
	if !ok {
		log.Printf("Skipping experiment %q: object form requires 'variants' field", name)
		return nil
	}
	exp := &Experiment{Variants: extractStringSlice(varRaw)}
	if len(exp.Variants) < 2 {
		log.Printf("Skipping experiment %q: must have at least 2 variants", name)
		return nil
	}
	applyExperimentMetadata(exp, raw)
	return exp
}

func applyExperimentMetadata(exp *Experiment, raw map[string]any) {
	if d, ok := raw["description"].(string); ok {
		exp.Description = d
	}
	if m, ok := raw["metric"].(string); ok {
		exp.Metric = m
	}
	if window, ok := raw["adoption_window"].(string); ok {
		exp.OutcomeWindow = window
	}
	if sd, ok := raw["start_date"].(string); ok {
		exp.StartDate = sd
	}
	if ed, ok := raw["end_date"].(string); ok {
		exp.EndDate = ed
	}
	if n, ok := extractNonNegativeInt(raw["issue"]); ok {
		exp.Issue = n
	}
	if weightRaw, ok := raw["weight"]; ok {
		exp.Weight = extractIntSlice(weightRaw)
	}
	if h, ok := raw["hypothesis"].(string); ok {
		exp.Hypothesis = h
	}
	if smRaw, ok := raw["secondary_metrics"]; ok {
		exp.SecondaryMetrics = extractStringSlice(smRaw)
	}
	if gmRaw, ok := raw["guardrail_metrics"]; ok {
		exp.GuardrailMetrics = extractGuardrailMetrics(gmRaw)
	}
	if n, ok := extractNonNegativeInt(raw["min_samples"]); ok {
		exp.MinSamples = n
	}
	if at, ok := raw["analysis_type"].(string); ok {
		exp.AnalysisType = at
	}
	if decisionRaw, ok := raw["decision"].(map[string]any); ok {
		exp.Decision = extractDecisionConfig(decisionRaw)
	}
	if tagsRaw, ok := raw["tags"]; ok {
		exp.Tags = extractStringSlice(tagsRaw)
	}
	if notifyRaw, ok := raw["notify"].(map[string]any); ok {
		exp.Notify = extractNotify(notifyRaw)
	}
	if continualRaw, ok := raw["continual"].(map[string]any); ok {
		exp.Continual = extractContinualConfig(continualRaw)
	}
}

func extractNotify(raw map[string]any) *Notify {
	notify := &Notify{}
	hasNotify := false
	if n, ok := extractNonNegativeInt(raw["discussion"]); ok {
		notify.Discussion = n
		hasNotify = true
	}
	if n, ok := extractNonNegativeInt(raw["issue"]); ok {
		notify.Issue = n
		hasNotify = true
	}
	if !hasNotify {
		return nil
	}
	return notify
}

func extractDecisionConfig(raw map[string]any) *DecisionConfig {
	cfg := &DecisionConfig{}
	configured := false
	if value, ok := extractNonNegativeFloat(raw["minimum_effect"]); ok {
		cfg.MinimumEffect = value
		configured = true
	}
	if value, ok := extractNonNegativeFloat(raw["regression_tolerance"]); ok {
		cfg.RegressionTolerance = &value
		configured = true
	}
	if value, ok := extractFloat(raw["confidence"]); ok && value > 0 && value < 1 {
		cfg.Confidence = value
		configured = true
	}
	if !configured {
		return nil
	}
	return cfg
}

func extractContinualConfig(raw map[string]any) *ContinualConfig {
	seed, ok := raw["seed"].(string)
	ramp := extractIntSlice(raw["ramp"])
	if !ok || seed == "" || len(ramp) == 0 {
		return nil
	}
	return &ContinualConfig{Seed: seed, Ramp: ramp}
}

func extractGuardrailMetrics(raw any) []GuardrailMetric {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	var result []GuardrailMetric
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, ok := m["name"].(string)
		if !ok || name == "" {
			continue
		}
		direction, _ := m["direction"].(string)
		threshold := extractGuardrailThreshold(m["threshold"])
		if threshold == "" {
			continue
		}
		result = append(result, GuardrailMetric{
			Name:      name,
			Direction: direction,
			Threshold: threshold,
		})
	}
	return result
}

func extractGuardrailThreshold(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	default:
		return ""
	}
}

func extractStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		var result []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	default:
		return nil
	}
}

func extractNonNegativeInt(raw any) (int, bool) {
	switch n := raw.(type) {
	case int:
		if n < 0 {
			return 0, false
		}
		return n, true
	case int64:
		if n < 0 || n > math.MaxInt {
			return 0, false
		}
		return int(n), true
	case uint64:
		if n > uint64(math.MaxInt) {
			return 0, false
		}
		return int(n), true
	case float64:
		if n < 0 || n > float64(math.MaxInt) || n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	}
	return 0, false
}

func extractIntSlice(raw any) []int {
	switch v := raw.(type) {
	case []int:
		return slices.Clone(v)
	case []any:
		var result []int
		for _, item := range v {
			switch n := item.(type) {
			case int:
				result = append(result, n)
			case int64:
				result = append(result, int(n))
			case uint64:
				result = append(result, int(n))
			case float64:
				result = append(result, int(n))
			}
		}
		return result
	default:
		return nil
	}
}

func extractNonNegativeFloat(raw any) (float64, bool) {
	value, ok := extractFloat(raw)
	return value, ok && value >= 0
}

func extractFloat(raw any) (float64, bool) {
	var value float64
	switch number := raw.(type) {
	case float64:
		value = number
	case float32:
		value = float64(number)
	case int:
		value = float64(number)
	case int64:
		value = float64(number)
	case uint64:
		value = float64(number)
	default:
		return 0, false
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}
