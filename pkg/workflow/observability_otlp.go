package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
)

var otlpLog = logger.New("workflow:observability_otlp")

func extractRawObservabilityMap(rawFrontmatter map[string]any) map[string]any {
	if rawFrontmatter == nil {
		return nil
	}
	obs, ok := rawFrontmatter["observability"].(map[string]any)
	if !ok {
		return nil
	}
	return obs
}

func normalizeOTLPHeadersForEndpoint(raw any, endpoint string) string {
	return observability.NormalizeHeadersForEndpoint(raw, endpoint)
}

// isGitHubActionsExpression returns true when the value is wrapped in GitHub
// Actions expression delimiters like `${{ ... }}` after trimming surrounding
// whitespace.
func isGitHubActionsExpression(value string) bool {
	trimmed := strings.TrimSpace(value)
	return isExpression(trimmed)
}

// extractOTLPEndpointDomain parses an OTLP endpoint URL and returns its hostname.
// Returns an empty string when the endpoint is a GitHub Actions expression (which
// cannot be resolved at compile time) or when the URL is otherwise invalid.
func extractOTLPEndpointDomain(endpoint string) string {
	return observability.ExtractEndpointDomain(endpoint)
}

// getOTLPEndpointEnvValue returns the raw string endpoint value suitable for
// injecting as an environment variable in the generated GitHub Actions workflow YAML.
// Only handles the backward-compat string form of the endpoint field; object/array
// forms are handled by collectAllOTLPEndpoints via RawFrontmatter.
// Returns an empty string when no OTLP endpoint is configured or when the endpoint
// is not a plain string.
func getOTLPEndpointEnvValue(config *FrontmatterConfig) string {
	if config == nil || config.Observability == nil || config.Observability.OTLP == nil {
		return ""
	}
	if ep, ok := config.Observability.OTLP.Endpoint.(string); ok {
		return ep
	}
	return ""
}

func getOTLPGitHubApp(config *FrontmatterConfig, frontmatter map[string]any) *OTLPGitHubAppConfig {
	if config != nil && config.Observability != nil && config.Observability.OTLP != nil && config.Observability.OTLP.GitHubApp != nil {
		return config.Observability.OTLP.GitHubApp
	}
	if frontmatter == nil {
		return nil
	}
	obsAny, ok := frontmatter["observability"]
	if !ok {
		return nil
	}
	obsMap, ok := obsAny.(map[string]any)
	if !ok {
		return nil
	}
	otlpAny, ok := obsMap["otlp"]
	if !ok {
		return nil
	}
	otlpMap, ok := otlpAny.(map[string]any)
	if !ok {
		return nil
	}
	authAny, ok := otlpMap["github-app"]
	if !ok {
		return nil
	}
	authMap, ok := authAny.(map[string]any)
	if !ok {
		return nil
	}
	audience, _ := authMap["audience"].(string)
	return &OTLPGitHubAppConfig{
		Audience: audience,
	}
}

func getOTLPWorkloadIdentity(config *FrontmatterConfig, frontmatter map[string]any) *OTLPWorkloadIdentityConfig {
	if config != nil && config.Observability != nil && config.Observability.OTLP != nil && config.Observability.OTLP.WorkloadIdentity != nil {
		return config.Observability.OTLP.WorkloadIdentity
	}
	if frontmatter == nil {
		return nil
	}
	obs, _ := frontmatter["observability"].(map[string]any)
	otlp, _ := obs["otlp"].(map[string]any)
	workloadIdentity, _ := otlp["workload-identity"].(map[string]any)
	if workloadIdentity == nil {
		return nil
	}
	provider, _ := workloadIdentity["provider"].(string)
	audience, _ := workloadIdentity["audience"].(string)
	serviceAccount, _ := workloadIdentity["service-account"].(string)
	tenantID, _ := workloadIdentity["azure-tenant-id"].(string)
	clientID, _ := workloadIdentity["azure-client-id"].(string)
	cloud, _ := workloadIdentity["azure-cloud"].(string)
	return &OTLPWorkloadIdentityConfig{
		Provider:       provider,
		Audience:       audience,
		ServiceAccount: serviceAccount,
		AzureTenantID:  tenantID,
		AzureClientID:  clientID,
		AzureCloud:     cloud,
	}
}

// googleWIFAudiences derives the canonical GitHub OIDC and Google STS audiences from a
// workload identity provider value. Google's WIF inputs use three related forms:
//
//	provider resource : projects/<n>/locations/global/workloadIdentityPools/<pool>/providers/<p>
//	GitHub audience   : https://iam.googleapis.com/<provider resource>
//	STS audience      : //iam.googleapis.com/<provider resource>
//
// Users may configure any of these forms; all three are normalized to the same pair.
func googleWIFAudiences(provider string) (githubAudience string, stsAudience string) {
	return observability.GoogleWIFAudiences(provider)
}

func getOTLPGitHubAppTokenConfig(frontmatter map[string]any) *GitHubAppConfig {
	if frontmatter == nil {
		return nil
	}

	obsAny, ok := frontmatter["observability"]
	if !ok {
		return nil
	}

	obsMap, ok := obsAny.(map[string]any)
	if !ok {
		return nil
	}

	githubAppMap := extractRawOTLPGitHubAppMap(obsMap)
	if githubAppMap == nil {
		return nil
	}

	app := parseAppConfig(githubAppMap)
	if !app.HasRequiredCredentials() {
		return nil
	}

	return app
}

func hasOTLPGitHubOIDCAuth(config *FrontmatterConfig, frontmatter map[string]any) bool {
	if getOTLPWorkloadIdentity(config, frontmatter) != nil {
		return true
	}
	if getOTLPGitHubAppTokenConfig(frontmatter) != nil {
		return false
	}

	return getOTLPGitHubApp(config, frontmatter) != nil
}

// normalizeOTLPIfMissingMode returns a validated if-missing mode.
// Empty string means "unset/default (error)".
func normalizeOTLPIfMissingMode(mode string) string {
	return observability.NormalizeIfMissingMode(mode)
}

// getOTLPIfMissingMode returns observability.otlp.if-missing mode.
// Returns empty string when unset or invalid.
func getOTLPIfMissingMode(config *FrontmatterConfig, frontmatter map[string]any) string {
	if config != nil && config.Observability != nil && config.Observability.OTLP != nil {
		if mode := normalizeOTLPIfMissingMode(config.Observability.OTLP.IfMissing); mode != "" {
			return mode
		}
	}
	if frontmatter == nil {
		return ""
	}
	obsAny, ok := frontmatter["observability"]
	if !ok {
		return ""
	}
	obsMap, ok := obsAny.(map[string]any)
	if !ok {
		return ""
	}
	otlpAny, ok := obsMap["otlp"]
	if !ok {
		return ""
	}
	otlpMap, ok := otlpAny.(map[string]any)
	if !ok {
		return ""
	}
	if v, ok := otlpMap["if-missing"].(string); ok {
		if mode := normalizeOTLPIfMissingMode(v); mode != "" {
			return mode
		}
		if strings.TrimSpace(v) != "" {
			otlpLog.Printf("Ignoring invalid observability.otlp.if-missing value %q (expected one of: error, warn, ignore)", v)
		}
	}
	return ""
}

// otlpEndpointEntry is the wire format used when encoding the GH_AW_OTLP_ENDPOINTS
// environment variable as a JSON array.
type otlpEndpointEntry = observability.ResolvedEndpoint

// collectOTLPCustomAttributes reads the `observability.otlp.attributes` map from
// a raw frontmatter map and returns it as a map[string]string.
func collectOTLPCustomAttributes(frontmatter map[string]any) map[string]string {
	if frontmatter == nil {
		return nil
	}
	cfg, err := observability.Decode(frontmatter["observability"])
	if err != nil {
		return nil
	}
	return cfg.Attributes
}

// collectOTLPResourceAttributes reads the
// `observability.otlp.resource-attributes` map from a raw frontmatter map and
// returns it as a map[string]string.
func collectOTLPResourceAttributes(frontmatter map[string]any) map[string]string {
	if frontmatter == nil {
		return nil
	}
	cfg, err := observability.Decode(frontmatter["observability"])
	if err != nil {
		return nil
	}
	return cfg.ResourceAttributes
}

// encodeOTLPCustomAttributes serialises a map[string]string of custom OTLP span
// attributes to a compact JSON string suitable for use as the GH_AW_OTLP_ATTRIBUTES
// environment variable.
func encodeOTLPCustomAttributes(attrs map[string]string) string {
	return observability.EncodeAttributes(attrs)
}

// collectAllOTLPEndpoints reads the `observability.otlp.endpoint` field from the raw
// frontmatter and returns all configured endpoint entries via the observability slice.
func collectAllOTLPEndpoints(frontmatter map[string]any) []otlpEndpointEntry {
	if frontmatter == nil {
		return nil
	}
	cfg, err := observability.Decode(frontmatter["observability"])
	if err != nil || len(cfg.Endpoints) == 0 {
		return nil
	}
	resolved, err := observability.Resolve(cfg, nil, nil)
	if err != nil || resolved.UsesEnterpriseDefaults {
		return nil
	}
	return resolved.Endpoints
}

// encodeOTLPEndpoints serialises a slice of otlpEndpointEntry values to a compact
// JSON string suitable for use as the GH_AW_OTLP_ENDPOINTS environment variable.
func encodeOTLPEndpoints(entries []otlpEndpointEntry) string {
	return observability.EncodeEndpoints(entries)
}

// extractRawOTLPGitHubAppMap returns observability.otlp.github-app as a
// shallow-copied map when present and valid.
func extractRawOTLPGitHubAppMap(obs map[string]any) map[string]any {
	if obs == nil {
		return nil
	}
	otlpAny, ok := obs["otlp"]
	if !ok {
		return nil
	}
	otlpMap, ok := otlpAny.(map[string]any)
	if !ok {
		return nil
	}
	githubAppAny, ok := otlpMap["github-app"]
	if !ok {
		return nil
	}
	githubAppMap, ok := githubAppAny.(map[string]any)
	if !ok {
		return nil
	}
	copied := make(map[string]any, len(githubAppMap))
	maps.Copy(copied, githubAppMap)
	return copied
}

func allOTLPHeaders(entries []otlpEndpointEntry) string {
	return observability.AllHeaders(entries)
}

func isOTLPDisabled(frontmatter map[string]any) bool {
	enabled, ok := extractRawObservabilityMap(frontmatter)["otlp"].(bool)
	return ok && !enabled
}
