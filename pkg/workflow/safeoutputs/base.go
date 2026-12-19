package safeoutputs

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputsConfigLog = logger.New("workflow:safe_outputs_config")

// ParseBase parses common fields (max, github-token, github-app, staged) from a config map.
// If defaultMax is provided (> 0), it will be set as the default value for config.Max
// before parsing the max field from configMap. Supports both integer values and GitHub
// Actions expression strings (e.g. "${{ inputs.max }}").
func ParseBase(configMap map[string]any, config *model.BaseSafeOutputConfig, defaultMax int) {
	config.Authorization = ParseLocalAuthorization(configMap["authorization"])
	// Set default max if provided
	if defaultMax > 0 {
		safeOutputsConfigLog.Printf("Setting default max: %d", defaultMax)
		config.Max = new(strconv.Itoa(defaultMax))
	}

	// Parse max (this will override the default if present in configMap)
	if max, exists := configMap["max"]; exists {
		switch v := max.(type) {
		case string:
			// Accept GitHub Actions expression strings
			if conditions.IsExpression(v) {
				safeOutputsConfigLog.Printf("Parsed max as GitHub Actions expression: %s", v)
				config.Max = &v
			}
		default:
			// Convert integer/float64/etc to string via typeutil.ParseIntValue
			if maxInt, ok := typeutil.ParseIntValue(max); ok {
				safeOutputsConfigLog.Printf("Parsed max as integer: %d", maxInt)
				config.Max = new(strconv.Itoa(maxInt))
			}
		}
	}

	// Parse github-token
	if githubToken, exists := configMap["github-token"]; exists {
		if githubTokenStr, ok := githubToken.(string); ok {
			safeOutputsConfigLog.Print("Parsed custom github-token from config")
			config.GitHubToken = githubTokenStr
		}
	}

	// Parse github-app (per-handler GitHub App credentials for token minting)
	if app, exists := configMap["github-app"]; exists {
		if appMap, ok := app.(map[string]any); ok {
			safeOutputsConfigLog.Print("Parsed custom github-app from config")
			config.GitHubApp = githubapp.Parse(appMap)
		}
	}

	switch staged := configMap["staged"].(type) {
	case bool:
		value := strconv.FormatBool(staged)
		configMap["staged"] = value
		config.Staged = new(model.TemplatableBool(value))
	case string:
		if conditions.IsExpression(staged) {
			config.Staged = new(model.TemplatableBool(staged))
		} else {
			safeOutputsConfigLog.Printf("Invalid staged value: field %q must be a boolean or a GitHub Actions expression (e.g. '${{ inputs.flag }}'), got string %q", "staged", staged)
		}
	}

	// Parse samples list (hidden feature: deterministic replay samples for --use-samples).
	// Accepts either a YAML list of objects, or a single object that is auto-wrapped
	// into a one-element list. The JSON schema rejects scalar/string shapes so we
	// don't need a defensive YAML-string branch here.
	if samples, exists := configMap["samples"]; exists {
		parsed := ParseSamples(samples)
		if len(parsed) > 0 {
			safeOutputsConfigLog.Printf("Parsed %d samples entries", len(parsed))
			config.Samples = parsed
		}
	}
}

// ParseSamples normalizes a `samples` frontmatter value into a list of
// objects. Accepted shapes:
//   - YAML list of mappings: returned as-is
//   - single YAML mapping: wrapped into a one-element list
//
// Any other shape returns an empty slice — schema validation rejects those
// shapes upstream and we keep this parser strict to match.
func ParseSamples(samples any) []map[string]any {
	switch v := samples.(type) {
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			} else if mStr, ok := item.(map[string]string); ok {
				converted := make(map[string]any, len(mStr))
				for k, s := range mStr {
					converted[k] = s
				}
				out = append(out, converted)
			}
		}
		return out
	case map[string]any:
		return []map[string]any{v}
	default:
		return nil
	}
}

func ParseAuthorization(raw any) (*model.SafeOutputAuthorization, error) {
	if raw == nil {
		return nil, nil
	}
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 2 {
		return nil, errors.New("safe-output authorization must contain only endpoint and audience")
	}
	endpoint, endpointOK := m["endpoint"].(string)
	audience, audienceOK := m["audience"].(string)
	if !endpointOK || !audienceOK || strings.TrimSpace(audience) != audience || audience == "" || len(audience) > 2048 || strings.ContainsAny(audience, "\r\n") || strings.Contains(audience, "${{") {
		return nil, errors.New("safe-output authorization requires a static nonempty audience")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Opaque != "" || strings.TrimSpace(endpoint) != endpoint || strings.ContainsAny(endpoint, "\\?#") || strings.IndexFunc(endpoint, unicode.IsSpace) >= 0 || strings.Contains(endpoint, "${{") || len(endpoint) > 2048 {
		return nil, errors.New("safe-output authorization endpoint must be an absolute HTTPS URL without credentials, query, fragment, or expressions")
	}
	return &model.SafeOutputAuthorization{Endpoint: endpoint, Audience: audience}, nil
}

func ParseLocalAuthorization(raw any) *model.SafeOutputAuthorization {
	authorization, err := ParseAuthorization(raw)
	if err != nil {
		return &model.SafeOutputAuthorization{ParseError: err}
	}
	return authorization
}
