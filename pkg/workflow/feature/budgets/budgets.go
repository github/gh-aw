// Package budgets owns decoding, import resolution, engine-override precedence,
// and dry-run credit-limit conversion for the six per-run engine budget and
// safeguard limits: max-turns, max-runs, max-ai-credits, max-turn-cache-misses,
// max-tool-denials, and max-tool-calls.
package budgets

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var log = logger.New("workflow:budgets")

const (
	// FieldMaxTurns is the frontmatter key for the per-run turn cap.
	FieldMaxTurns = "max-turns"

	// FieldMaxRuns is the deprecated frontmatter alias for the AWF invocation cap.
	FieldMaxRuns = "max-runs"

	// FieldMaxAICredits is the frontmatter key for the per-run AI credits budget.
	FieldMaxAICredits = "max-ai-credits"

	// FieldMaxTurnCacheMisses is the frontmatter key for consecutive cache misses.
	FieldMaxTurnCacheMisses = "max-turn-cache-misses"

	// FieldMaxToolDenials is the frontmatter key for repeated tool denials.
	FieldMaxToolDenials = "max-tool-denials"

	// FieldMaxToolCalls is the frontmatter key for aggregate tool dispatches.
	FieldMaxToolCalls = "max-tool-calls"

	// maxExactFloatInt is the largest integer magnitude (2^53) that IEEE-754
	// float64 can represent without precision loss.
	maxExactFloatInt = float64(1 << 53)
)

// errInvalidMaxAICredits intentionally omits the raw input so accidental secrets
// placed in max-ai-credits are never echoed in errors or debug logs.
var errInvalidMaxAICredits = errors.New("expected a positive integer, a K/M suffix string, a GitHub Actions expression, or -1")

// Section holds the raw frontmatter values for the six budget keys owned by this slice.
type Section struct {
	MaxTurns           any
	MaxRuns            any
	MaxAICredits       any
	MaxTurnCacheMisses any
	MaxToolDenials     any
	MaxToolCalls       any
}

// CreditLimit represents a per-run max-ai-credits limit.
// Its zero value means unset (runtime default applies). Numeric > 0 is an
// explicit per-run credit budget, Numeric == -1 explicitly disables budget
// enforcement, and Expression holds a whole GitHub Actions expression
// (with Numeric == 0).
type CreditLimit struct {
	Numeric    int64
	Expression string
}

// IsSet reports whether a numeric budget, disable sentinel, or expression was configured.
func (l CreditLimit) IsSet() bool {
	return l.Numeric != 0 || l.Expression != ""
}

// IsDisabled reports whether budget enforcement was explicitly disabled via -1.
func (l CreditLimit) IsDisabled() bool {
	return l.Numeric < 0
}

// IsExpression reports whether the limit is a GitHub Actions expression.
func (l CreditLimit) IsExpression() bool {
	return l.Expression != ""
}

// HasLimit reports whether an explicit positive budget or runtime expression is set.
func (l CreditLimit) HasLimit() bool {
	return l.Numeric > 0 || l.Expression != ""
}

// Raw returns the canonical string form of the limit (base-10 integer, "-1",
// expression, or "" when unset).
func (l CreditLimit) Raw() string {
	if l.Expression != "" {
		return l.Expression
	}
	if l.Numeric != 0 {
		return strconv.FormatInt(l.Numeric, 10)
	}
	return ""
}

// Config holds decoded or resolved per-run engine budget and safeguard limits.
// Its zero value means no budget limits were configured.
type Config struct {
	MaxTurns           string
	MaxRuns            int
	MaxAICredits       CreditLimit
	MaxTurnCacheMisses int
	MaxToolDenials     string
	MaxToolCalls       string

	zeroImportedMaxTurns       bool
	zeroImportedMaxToolDenials bool
	dryRunExpressionCredits    bool
}

// EffectiveCreditExpression returns the expression-valued per-run AI credit
// limit when activated by dry-run narrowing.
func (c Config) EffectiveCreditExpression() string {
	if c.dryRunExpressionCredits && c.MaxAICredits.IsExpression() {
		return c.MaxAICredits.Expression
	}
	return ""
}

// Options carries engine-level overrides that participate in budget resolution
// without importing engine config types into the slice.
type Options struct {
	// EngineMaxTurns is the deprecated engine.max-turns value from the selected
	// engine object (main or imported). Main top-level max-turns takes precedence
	// over EngineMaxTurns, which takes precedence over imported top-level max-turns.
	EngineMaxTurns string
}

// DailyCreditFallback carries the resolved daily AI credit guardrail limit into
// DryRun without importing the dailyaicredits slice.
type DailyCreditFallback struct {
	Limit    string
	Explicit bool
}

// DecodeError identifies which budget frontmatter key failed decoding.
type DecodeError struct {
	Field string
	Cause error
}

func (e *DecodeError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Cause.Error())
}

func (e *DecodeError) Unwrap() error {
	return e.Cause
}

// Decode decodes all six per-run budget settings from section.
func Decode(section Section) (Config, error) {
	var cfg Config
	var err error

	if cfg.MaxTurns, err = DecodeMaxTurns(section.MaxTurns); err != nil {
		return Config{}, err
	}
	if cfg.MaxRuns, err = decodeMaxRuns(section.MaxRuns); err != nil {
		return Config{}, err
	}
	if cfg.MaxAICredits, err = DecodeCreditLimit(section.MaxAICredits); err != nil {
		return Config{}, err
	}
	if cfg.MaxTurnCacheMisses, err = decodePositiveInt(section.MaxTurnCacheMisses, FieldMaxTurnCacheMisses); err != nil {
		return Config{}, err
	}
	if cfg.MaxToolDenials, err = decodeIntOrExpression(section.MaxToolDenials, FieldMaxToolDenials, true); err != nil {
		return Config{}, err
	}
	if cfg.MaxToolCalls, err = decodeIntOrExpression(section.MaxToolCalls, FieldMaxToolCalls, false); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// DecodeImport decodes each budget field independently, ignoring non-matching
// values so relaxed non-workflow Markdown imports preserve legacy nonfatal
// behavior while schema-enforced workflow imports are validated at import time.
func DecodeImport(section Section) Config {
	var cfg Config
	if v, err := DecodeMaxTurns(section.MaxTurns); err == nil {
		cfg.MaxTurns = v
		cfg.zeroImportedMaxTurns = section.MaxTurns != nil && v == ""
	}
	if v, err := decodeMaxRuns(section.MaxRuns); err == nil {
		cfg.MaxRuns = v
	}
	if v, err := DecodeCreditLimit(section.MaxAICredits); err == nil {
		cfg.MaxAICredits = v
	}
	if v, err := decodePositiveInt(section.MaxTurnCacheMisses, FieldMaxTurnCacheMisses); err == nil {
		cfg.MaxTurnCacheMisses = v
	}
	if v, err := decodeIntOrExpression(section.MaxToolDenials, FieldMaxToolDenials, true); err == nil {
		cfg.MaxToolDenials = v
		cfg.zeroImportedMaxToolDenials = section.MaxToolDenials != nil && v == ""
	}
	if v, err := decodeIntOrExpression(section.MaxToolCalls, FieldMaxToolCalls, false); err == nil {
		cfg.MaxToolCalls = v
	}
	return cfg
}

// DecodeMaxTurns decodes a single max-turns value (also used for the deprecated
// engine.max-turns alias). Zero is valid per the templatable_integer schema and
// resolves to "" (unset).
func DecodeMaxTurns(raw any) (string, error) {
	return decodeIntOrExpression(raw, FieldMaxTurns, true)
}

// DecodeCreditLimit decodes a single max-ai-credits value: a positive int64,
// -1 (or "-1") to disable enforcement, a positive K/M-suffixed string, or a
// whole GitHub Actions expression. Errors and debug logs redact the raw input.
func DecodeCreditLimit(raw any) (CreditLimit, error) {
	if raw == nil {
		return CreditLimit{}, nil
	}

	switch v := raw.(type) {
	case int:
		return validateNumericCreditLimit(int64(v))
	case int64:
		return validateNumericCreditLimit(v)
	case uint64:
		if v == 0 || v > math.MaxInt64 {
			log.Print("Rejecting AI Credits limit: out-of-range unsigned integer")
			return CreditLimit{}, &DecodeError{Field: FieldMaxAICredits, Cause: errInvalidMaxAICredits}
		}
		return CreditLimit{Numeric: int64(v)}, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < -maxExactFloatInt || v > maxExactFloatInt {
			log.Print("Rejecting AI Credits limit: non-integer or out-of-range float")
			return CreditLimit{}, &DecodeError{Field: FieldMaxAICredits, Cause: errInvalidMaxAICredits}
		}
		return validateNumericCreditLimit(int64(v))
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "-1" {
			log.Print("Parsed AI Credits limit sentinel -1 (unlimited)")
			return CreditLimit{Numeric: -1}, nil
		}
		if actionslanguageservice.IsWholeExpression(trimmed) {
			return CreditLimit{Expression: trimmed}, nil
		}
		if parsed, ok := typeutil.ParseInt64KMSuffix(trimmed); ok {
			log.Print("Normalized AI Credits limit")
			return CreditLimit{Numeric: parsed}, nil
		}
		log.Print("Rejecting AI Credits limit: not a valid positive value")
		return CreditLimit{}, &DecodeError{Field: FieldMaxAICredits, Cause: errInvalidMaxAICredits}
	default:
		log.Printf("Rejecting AI Credits limit: unsupported type %T", raw)
		return CreditLimit{}, &DecodeError{Field: FieldMaxAICredits, Cause: errInvalidMaxAICredits}
	}
}

// Resolve merges decoded main and ordered imported budget configurations with
// any engine-level overrides.
//
// Precedence matches existing compiler behavior:
//   - max-turns: main top-level, then engine.max-turns (opts.EngineMaxTurns),
//     then the first import that sets max-turns.
//   - max-runs: positive integer from main top-level max-turns (not expressions,
//     engine.max-turns, or imported max-turns), then main max-runs, then the
//     first import that sets a positive integer max-runs.
//   - max-ai-credits, max-turn-cache-misses, max-tool-denials, max-tool-calls:
//     main workflow wins, then the first import that sets each field.
func Resolve(main Config, imports []Config, opts Options) Config {
	resolved := Config{
		MaxTurns:           main.MaxTurns,
		MaxRuns:            parsePositiveBase10(main.MaxTurns),
		MaxAICredits:       main.MaxAICredits,
		MaxTurnCacheMisses: main.MaxTurnCacheMisses,
		MaxToolDenials:     main.MaxToolDenials,
		MaxToolCalls:       main.MaxToolCalls,
	}

	if resolved.MaxTurns == "" && opts.EngineMaxTurns != "" {
		resolved.MaxTurns = opts.EngineMaxTurns
	}
	if resolved.MaxRuns == 0 {
		resolved.MaxRuns = main.MaxRuns
	}

	// An imported zero retains the default but still claims the first import slot.
	var zeroImportedMaxTurns, zeroImportedMaxToolDenials bool
	for _, imp := range imports {
		if resolved.MaxTurns == "" && !zeroImportedMaxTurns {
			resolved.MaxTurns = imp.MaxTurns
			zeroImportedMaxTurns = imp.zeroImportedMaxTurns
		}
		if resolved.MaxRuns == 0 && imp.MaxRuns > 0 {
			resolved.MaxRuns = imp.MaxRuns
		}
		if !resolved.MaxAICredits.IsSet() && imp.MaxAICredits.IsSet() {
			resolved.MaxAICredits = imp.MaxAICredits
		}
		if resolved.MaxTurnCacheMisses == 0 && imp.MaxTurnCacheMisses > 0 {
			resolved.MaxTurnCacheMisses = imp.MaxTurnCacheMisses
		}
		if resolved.MaxToolDenials == "" && !zeroImportedMaxToolDenials {
			resolved.MaxToolDenials = imp.MaxToolDenials
			zeroImportedMaxToolDenials = imp.zeroImportedMaxToolDenials
		}
		if resolved.MaxToolCalls == "" && imp.MaxToolCalls != "" {
			resolved.MaxToolCalls = imp.MaxToolCalls
		}
	}

	return resolved
}

// WithDefaultMaxTurns returns a copy of c with defaultMaxTurns applied when
// MaxTurns is unset and defaultMaxTurns is non-empty.
func (c Config) WithDefaultMaxTurns(defaultMaxTurns string) Config {
	if c.MaxTurns == "" && defaultMaxTurns != "" {
		c.MaxTurns = defaultMaxTurns
	}
	return c
}

// DryRun converts an active daily AI credit guardrail into a per-run budget
// override for dry-run compilation when no positive or expression per-run
// max-ai-credits is set. It returns the updated Config and whether MaxAICredits
// was overridden.
func (c Config) DryRun(daily DailyCreditFallback) (Config, bool) {
	limit := strings.TrimSpace(daily.Limit)
	if limit == "" || c.MaxAICredits.HasLimit() {
		c.dryRunExpressionCredits = c.MaxAICredits.IsExpression()
		return c, false
	}
	if !daily.Explicit {
		if !c.MaxAICredits.IsDisabled() {
			return c, false
		}
		c.MaxAICredits = CreditLimit{Numeric: constants.DefaultMaxAICredits}
		return c, true
	}
	if actionslanguageservice.IsWholeExpression(limit) {
		c.MaxAICredits = CreditLimit{Expression: limit}
		c.dryRunExpressionCredits = true
		return c, true
	}
	if parsed, ok := typeutil.ParseInt64KMSuffix(limit); ok {
		c.MaxAICredits = CreditLimit{Numeric: parsed}
		return c, true
	}
	return c, false
}

func validateNumericCreditLimit(v int64) (CreditLimit, error) {
	if v > 0 || v == -1 {
		return CreditLimit{Numeric: v}, nil
	}
	log.Print("Rejecting AI Credits limit: numeric value must be positive or -1")
	return CreditLimit{}, &DecodeError{Field: FieldMaxAICredits, Cause: errInvalidMaxAICredits}
}

func decodeMaxRuns(raw any) (int, error) {
	value, err := decodeIntOrExpression(raw, FieldMaxRuns, false)
	if err != nil || value == "" || actionslanguageservice.IsWholeExpression(value) {
		return 0, err
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, &DecodeError{Field: FieldMaxRuns, Cause: errors.New("expected a positive integer or a GitHub Actions expression")}
	}
	return parsed, nil
}

func decodeIntOrExpression(raw any, field string, allowZero bool) (string, error) {
	if raw == nil {
		return "", nil
	}
	minValue := 1
	if allowZero {
		minValue = 0
	}
	if rawStr, ok := raw.(string); ok {
		trimmed := strings.TrimSpace(rawStr)
		if actionslanguageservice.IsWholeExpression(trimmed) {
			return trimmed, nil
		}
		if parsed, err := strconv.Atoi(trimmed); err == nil && parsed >= minValue {
			if parsed == 0 {
				return "", nil
			}
			return strconv.Itoa(parsed), nil
		}
		return "", &DecodeError{
			Field: field,
			Cause: fmt.Errorf("expected a %s integer or a GitHub Actions expression", intAdjective(allowZero)),
		}
	}

	parsed, err := slicedecode.Int(raw, field)
	if err != nil {
		return "", &DecodeError{Field: field, Cause: err}
	}
	if parsed < minValue {
		return "", &DecodeError{
			Field: field,
			Cause: fmt.Errorf("must be a %s integer, got %d", intAdjective(allowZero), parsed),
		}
	}
	if parsed == 0 {
		return "", nil
	}
	return strconv.Itoa(parsed), nil
}

func decodePositiveInt(raw any, field string) (int, error) {
	if raw == nil {
		return 0, nil
	}
	if rawStr, ok := raw.(string); ok {
		trimmed := strings.TrimSpace(rawStr)
		if parsed, err := strconv.Atoi(trimmed); err == nil && parsed >= 1 {
			return parsed, nil
		}
		return 0, &DecodeError{Field: field, Cause: errors.New("expected a positive integer")}
	}
	parsed, err := slicedecode.Int(raw, field)
	if err != nil {
		return 0, &DecodeError{Field: field, Cause: err}
	}
	if parsed < 1 {
		return 0, &DecodeError{Field: field, Cause: fmt.Errorf("must be a positive integer, got %d", parsed)}
	}
	return parsed, nil
}

func parsePositiveBase10(value string) int {
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return 0
	}
	return parsed
}

func intAdjective(allowZero bool) string {
	if allowZero {
		return "non-negative"
	}
	return "positive"
}
