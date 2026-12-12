// Package network owns decoding, import resolution, and validation for the
// workflow's network setting.
package network

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"go.yaml.in/yaml/v3"
)

var log = logger.New("workflow:network")

// FieldName is the top-level frontmatter key for network configuration.
const FieldName = "network"

// Config represents network access permissions and egress policy for a workflow.
// Its zero value means no network configuration was declared.
//
// Supported frontmatter forms:
//  1. String shorthand:
//     network: defaults
//     -> Config{Allowed: ["defaults"], ExplicitlyDefined: true}
//  2. Object with allow/block lists, allowed-input, and hosted-web policy:
//     network:
//     allowed: [defaults, github, example.com]
//     -> Config{Allowed: ["defaults", "github", "example.com"], ExplicitlyDefined: true}
//  3. Empty object (deny all network access):
//     network: {}
//     -> Config{ExplicitlyDefined: true}
type Config struct {
	Allowed           []string         `yaml:"allowed,omitempty" json:"allowed,omitempty"`
	AllowedInput      bool             `yaml:"allowed-input,omitempty" json:"allowed-input,omitempty"`
	Blocked           []string         `yaml:"blocked,omitempty" json:"blocked,omitempty"`
	HostedWeb         *HostedWebPolicy `yaml:"hosted-web,omitempty" json:"hosted-web,omitempty"`
	Firewall          *FirewallConfig  `yaml:"firewall,omitempty" json:"firewall,omitempty"`
	ExplicitlyDefined bool             `yaml:"-" json:"-"`
}

// HostedWebPolicy controls provider-hosted web search and fetch tools.
// Its domain lists are deliberately independent from network.allowed because
// hosted retrieval executes outside the AWF network boundary.
type HostedWebPolicy struct {
	Enabled bool     `yaml:"-" json:"-"`
	Allowed []string `yaml:"allowed,omitempty" json:"allowed,omitempty"`
	Blocked []string `yaml:"blocked,omitempty" json:"blocked,omitempty"`
	MaxUses int      `yaml:"max-uses,omitempty" json:"max-uses,omitempty"`
}

// UnmarshalYAML accepts hosted-web: false to disable provider-hosted web tools.
// An object policy enables them.
func (p *HostedWebPolicy) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		if node.Tag == "!!bool" && node.Value == "false" {
			*p = HostedWebPolicy{}
			return nil
		}
		return errors.New("network.hosted-web must be false or an object policy")
	}
	if node.Kind != yaml.MappingNode {
		return errors.New("network.hosted-web must be false or an object policy")
	}

	type hostedWebPolicy HostedWebPolicy
	var policy hostedWebPolicy
	if err := node.Decode(&policy); err != nil {
		return err
	}
	*p = HostedWebPolicy(policy)
	p.Enabled = true
	return nil
}

// UnmarshalJSON accepts hosted-web: false to disable provider-hosted web tools.
// An object policy enables them.
func (p *HostedWebPolicy) UnmarshalJSON(data []byte) error {
	if string(data) == "false" {
		*p = HostedWebPolicy{}
		return nil
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return errors.New("network.hosted-web must be false or an object policy")
	}

	type hostedWebPolicy HostedWebPolicy
	var policy hostedWebPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return err
	}
	*p = HostedWebPolicy(policy)
	p.Enabled = true
	return nil
}

// FirewallConfig represents AWF (gh-aw-firewall) configuration for network egress control.
// These settings are specific to the AWF sandbox and do not apply to Sandbox Runtime (SRT).
type FirewallConfig struct {
	Enabled   bool     `yaml:"enabled,omitempty"`    // Enable/disable AWF (default: true for copilot when network restrictions present)
	Version   string   `yaml:"version,omitempty"`    // AWF version (empty = latest)
	Args      []string `yaml:"args,omitempty"`       // Additional arguments to pass to AWF
	LogLevel  string   `yaml:"log_level,omitempty"`  // AWF log level (default: "info")
	SSLBump   bool     `yaml:"ssl_bump,omitempty"`   // AWF-only: Enable SSL Bump for HTTPS content inspection (allows URL path filtering)
	AllowURLs []string `yaml:"allow_urls,omitempty"` // AWF-only: URL patterns to allow for HTTPS (requires SSLBump), e.g., "https://github.com/githubnext/*"
}

// Options supplies compiler-owned external facts for resolving network settings.
type Options struct {
	// Strict enables strict-mode checks (such as rejecting standalone "*").
	Strict bool
	// IsKnownEcosystem reports whether a single-word identifier is a known
	// ecosystem name. When nil, ecosystem/domain validation is skipped in Resolve.
	IsKnownEcosystem func(string) bool
	// ValidEcosystems returns the sorted list of known ecosystem identifiers for
	// error suggestions.
	ValidEcosystems func() []string
	// FailFast stops domain validation on the first error when true.
	FailFast bool
}

// Clone returns a deep copy of c so callers can safely modify slices or nested
// structs without mutating shared state.
func (c Config) Clone() Config {
	result := c
	result.Allowed = slices.Clone(c.Allowed)
	result.Blocked = slices.Clone(c.Blocked)
	if c.HostedWeb != nil {
		hw := *c.HostedWeb
		hw.Allowed = slices.Clone(c.HostedWeb.Allowed)
		hw.Blocked = slices.Clone(c.HostedWeb.Blocked)
		result.HostedWeb = &hw
	}
	if c.Firewall != nil {
		fw := *c.Firewall
		fw.Args = slices.Clone(c.Firewall.Args)
		fw.AllowURLs = slices.Clone(c.Firewall.AllowURLs)
		result.Firewall = &fw
	}
	return result
}

// WithAddedAllowedDomains returns a copy of c with domains appended to a fresh
// Allowed slice without mutating the caller's slice.
func (c Config) WithAddedAllowedDomains(domains ...string) Config {
	if len(domains) == 0 {
		return c
	}
	allowed := make([]string, 0, len(c.Allowed)+len(domains))
	allowed = append(allowed, c.Allowed...)
	allowed = append(allowed, domains...)
	c.Allowed = allowed
	return c
}

// ApplyDefault returns a deep copy of cfg when it was explicitly defined, or
// the implicit default policy (Allowed: ["defaults"]) otherwise.
func ApplyDefault(cfg Config) Config {
	if cfg.ExplicitlyDefined {
		return cfg.Clone()
	}
	return Config{Allowed: []string{"defaults"}}
}

// Decode decodes a workflow's network section into a Config.
// Absent or nil sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	if s, ok := section.(string); ok {
		log.Printf("Network permissions string format: %s", s)
		if s == "defaults" {
			return Config{
				Allowed:           []string{"defaults"},
				ExplicitlyDefined: true,
			}, nil
		}
		return Config{}, fmt.Errorf("network string shorthand must be %q, got %q", "defaults", s)
	}

	raw, ok := section.(map[string]any)
	if !ok {
		return Config{}, fmt.Errorf("network must be %q or an object, got %T", "defaults", section)
	}

	return decodeObject(raw, false)
}

// DecodeImport preserves the previous JSON import decoder's null handling.
func DecodeImport(section any) (Config, error) {
	if section == nil {
		return Config{ExplicitlyDefined: true}, nil
	}
	raw, ok := section.(map[string]any)
	if !ok || len(raw) == 0 {
		return Config{}, nil
	}
	return decodeObject(raw, true)
}

func decodeObject(raw map[string]any, imported bool) (Config, error) {
	log.Printf("Network permissions object format with %d fields", len(raw))
	cfg := Config{ExplicitlyDefined: true}

	if allowedVal, exists := raw["allowed"]; exists && allowedVal != nil {
		allowed, err := decodeStringSlice("network.allowed", allowedVal)
		if err != nil {
			return Config{}, err
		}
		cfg.Allowed = allowed
		log.Printf("Decoded %d allowed domains", len(cfg.Allowed))
	}

	if allowedInputVal, exists := raw["allowed-input"]; exists && allowedInputVal != nil {
		b, ok := allowedInputVal.(bool)
		if !ok {
			return Config{}, fmt.Errorf("network.allowed-input: expected boolean, got %s", describeValueType(allowedInputVal))
		}
		cfg.AllowedInput = b
	}

	if blockedVal, exists := raw["blocked"]; exists && blockedVal != nil {
		blocked, err := decodeStringSlice("network.blocked", blockedVal)
		if err != nil {
			return Config{}, err
		}
		cfg.Blocked = blocked
		log.Printf("Decoded %d blocked domains", len(cfg.Blocked))
	}

	if hostedWebVal, exists := raw["hosted-web"]; exists && (!imported || hostedWebVal != nil) {
		policy, err := decodeHostedWeb(hostedWebVal)
		if err != nil {
			return Config{}, err
		}
		cfg.HostedWeb = policy
	}

	// Legacy network.firewall is ignored during extraction (replaced by sandbox.agent).
	return cfg, nil
}

// Resolve merges network settings from the main workflow and ordered imports
// without mutating any input, applies the implicit "defaults" allowlist when
// main did not define network, and validates strict-mode, domain/ecosystem,
// and firewall rules according to opts.
func Resolve(main Config, imports []Config, opts Options) (Config, error) {
	result := ApplyDefault(main)

	domainSet := make(map[string]struct{}, len(result.Allowed))
	for _, domain := range result.Allowed {
		domainSet[domain] = struct{}{}
	}

	mergedAny := false
	for _, imp := range imports {
		if !imp.ExplicitlyDefined {
			continue
		}
		mergedAny = true
		mergeImportedConfig(&result, imp, domainSet)
	}

	if mergedAny {
		slices.Sort(result.Allowed)
		if result.HostedWeb != nil {
			slices.Sort(result.HostedWeb.Allowed)
			slices.Sort(result.HostedWeb.Blocked)
		}
		log.Printf("Merged network permissions with %d allowed domains", len(result.Allowed))
	}

	if opts.Strict {
		if err := result.ValidateStrict(); err != nil {
			return Config{}, err
		}
	}
	if opts.IsKnownEcosystem != nil {
		if err := result.ValidateAllowedDomains(opts.IsKnownEcosystem, opts.ValidEcosystems, opts.FailFast); err != nil {
			return Config{}, err
		}
	}
	if result.Firewall != nil {
		if err := result.ValidateFirewall(); err != nil {
			return Config{}, err
		}
	}

	return result, nil
}

func mergeImportedConfig(result *Config, imported Config, domainSet map[string]struct{}) {
	for _, domain := range imported.Allowed {
		if _, exists := domainSet[domain]; !exists {
			result.Allowed = append(result.Allowed, domain)
			domainSet[domain] = struct{}{}
		}
	}
	result.Blocked = appendUniqueDomains(result.Blocked, imported.Blocked)
	result.ExplicitlyDefined = true
	mergeHostedWebPolicy(result, imported.HostedWeb)
}

// mergeHostedWebPolicy combines enabled imported domain lists with the top-level
// policy. An explicit top-level disablement and its scalar settings take precedence.
func mergeHostedWebPolicy(cfg *Config, imported *HostedWebPolicy) {
	if imported == nil {
		return
	}
	if cfg.HostedWeb == nil {
		if !imported.Enabled {
			return
		}
		policy := *imported
		policy.Allowed = slices.Clone(imported.Allowed)
		policy.Blocked = slices.Clone(imported.Blocked)
		cfg.HostedWeb = &policy
		return
	}
	// Object policies are normalized to Enabled during decoding; only
	// hosted-web: false is disabled. An explicit top-level disablement must not be
	// re-enabled by an import, and an imported disablement does not override an
	// enabled top-level policy.
	if !cfg.HostedWeb.Enabled || !imported.Enabled {
		return
	}

	cfg.HostedWeb.Allowed = appendUniqueDomains(cfg.HostedWeb.Allowed, imported.Allowed)
	cfg.HostedWeb.Blocked = appendUniqueDomains(cfg.HostedWeb.Blocked, imported.Blocked)
}

func appendUniqueDomains(domains, additions []string) []string {
	if len(domains) == 0 && len(additions) == 0 {
		return nil
	}
	result := make([]string, 0, len(domains)+len(additions))
	seen := make(map[string]struct{}, len(domains)+len(additions))
	for _, candidates := range [][]string{domains, additions} {
		for _, domain := range candidates {
			if _, exists := seen[domain]; !exists {
				result = append(result, domain)
				seen[domain] = struct{}{}
			}
		}
	}
	return result
}

func decodeHostedWeb(raw any) (*HostedWebPolicy, error) {
	switch value := raw.(type) {
	case bool:
		if !value {
			return &HostedWebPolicy{}, nil
		}
		return nil, fmt.Errorf("network.hosted-web must be false or an object policy; got boolean %t", value)
	case map[string]any:
		policy := &HostedWebPolicy{Enabled: true}
		if allowedVal, exists := value["allowed"]; exists && allowedVal != nil {
			allowed, err := decodeStringSlice("network.hosted-web.allowed", allowedVal)
			if err != nil {
				return nil, err
			}
			policy.Allowed = allowed
		}
		if blockedVal, exists := value["blocked"]; exists && blockedVal != nil {
			blocked, err := decodeStringSlice("network.hosted-web.blocked", blockedVal)
			if err != nil {
				return nil, err
			}
			policy.Blocked = blocked
		}
		if maxUsesVal, exists := value["max-uses"]; exists && maxUsesVal != nil {
			maxUses, err := decodeInt("network.hosted-web.max-uses", maxUsesVal)
			if err != nil {
				return nil, err
			}
			policy.MaxUses = maxUses
		}
		return policy, nil
	default:
		return nil, fmt.Errorf("network.hosted-web must be false or an object policy; got %s", describeHostedWebValue(raw))
	}
}

func decodeStringSlice(fieldPath string, value any) ([]string, error) {
	switch items := value.(type) {
	case []string:
		if items == nil {
			return nil, nil
		}
		return slices.Clone(items), nil
	case []any:
		result := make([]string, 0, len(items))
		for i, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%s[%d]: expected string, got %s", fieldPath, i, describeValueType(item))
			}
			result = append(result, s)
		}
		return result, nil
	default:
		return nil, fmt.Errorf("%s: expected array of strings, got %s", fieldPath, describeValueType(value))
	}
}

func decodeInt(fieldPath string, value any) (int, error) {
	switch v := value.(type) {
	case int:
		return v, nil
	case int64:
		if v < math.MinInt || v > math.MaxInt {
			return 0, fmt.Errorf("%s: integer value %d out of range", fieldPath, v)
		}
		return int(v), nil
	case uint64:
		if v > math.MaxInt {
			return 0, fmt.Errorf("%s: integer value %d out of range", fieldPath, v)
		}
		return int(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < math.MinInt || v > math.MaxInt {
			return 0, fmt.Errorf("%s: expected integer, got number", fieldPath)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("%s: expected integer, got %s", fieldPath, describeValueType(value))
	}
}

func describeHostedWebValue(value any) string {
	switch v := value.(type) {
	case bool:
		return fmt.Sprintf("boolean %t", v)
	case string:
		return fmt.Sprintf("string %q", v)
	case []any:
		return "array"
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%T", value)
	}
}

func describeValueType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case int, int64, uint64, float64:
		return "number"
	case []any, []string:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", value)
	}
}
