package workflow

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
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

// workflowEnvHasKey reports whether the given top-level key is already defined in a
// workflow's raw `env:` block text. Used to avoid emitting a duplicate YAML mapping key
// (which would produce an invalid workflow) when the compiler injects OTLP env vars that
// a user may have already defined in their own env: block.
func workflowEnvHasKey(env, key string) bool {
	if env == "" {
		return false
	}
	pattern := `(?m)^\s*` + regexp.QuoteMeta(key) + `:`
	matched, err := regexp.MatchString(pattern, env)
	return err == nil && matched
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

// isOTLPHeadersPresent returns true when OTEL_EXPORTER_OTLP_HEADERS or
// GH_AW_OTLP_ALL_HEADERS has been injected into the workflow-level env block.
// This indicates that header masking is needed so that authentication tokens in
// the header value do not leak into GitHub Actions runner logs.
func isOTLPHeadersPresent(data *WorkflowData) bool {
	if data == nil || data.DryRun {
		return false
	}
	return strings.Contains(data.Env, "OTEL_EXPORTER_OTLP_HEADERS") ||
		strings.Contains(data.Env, "GH_AW_OTLP_ALL_HEADERS")
}

// generateOTLPHeadersMaskStep returns a GitHub Actions step that runs
// mask_otlp_headers.sh to issue the ::add-mask:: workflow command for the
// OTEL_EXPORTER_OTLP_HEADERS environment variable. Masking the value causes the
// GitHub Actions runner to replace any subsequent occurrence of it in the job
// logs with "***", preventing authentication tokens from leaking even when runner
// debug logging is enabled.
//
// The script performs three levels of masking:
//  1. The entire OTEL_EXPORTER_OTLP_HEADERS value (comma-separated header pairs).
//  2. Each individual header value extracted from the pairs, so that a token
//     appearing without its header name prefix is also redacted.
//  3. For Authorization-style "Bearer <token>" credentials, the raw token after
//     stripping the "Bearer " scheme prefix, so it is masked even when it appears
//     without the scheme (e.g. in downstream tool logs).
//
// When GH_AW_OTLP_ALL_HEADERS is set (multi-endpoint case), the same masking
// logic is applied to all headers from all endpoints.
func generateOTLPHeadersMaskStep() string {
	var sb strings.Builder
	sb.WriteString("      - name: Mask OTLP telemetry headers\n")
	sb.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/mask_otlp_headers.sh\"\n")
	return sb.String()
}

// isOTLPDefaultCredentialsCheckNeeded returns true when the OTLP endpoint comes
// from the enterprise default environment (vars.GH_AW_DEFAULT_OTLP_ENDPOINT /
// secrets.GH_AW_DEFAULT_OTLP_HEADERS) rather than from workflow frontmatter. In
// that case a runtime check validates that credentials accompany a configured
// endpoint.
func isOTLPDefaultCredentialsCheckNeeded(data *WorkflowData) bool {
	return data != nil && data.OTLPUsesEnterpriseDefaults
}

// generateOTLPDefaultCredentialsCheckStep returns a GitHub Actions step that runs
// check_otlp_default_credentials.sh. The script is a no-op when the enterprise
// default endpoint variable is empty and fails the job when the endpoint is set
// without the matching headers secret.
func generateOTLPDefaultCredentialsCheckStep() string {
	var sb strings.Builder
	sb.WriteString("      - name: Check OTLP telemetry configuration\n")
	sb.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/check_otlp_default_credentials.sh\"\n")
	return sb.String()
}

// isOTLPAttributesPresent returns true when GH_AW_OTLP_ATTRIBUTES has been
// injected into the workflow-level env block.  This indicates that attribute
// value masking is needed so that user-supplied values do not leak into
// GitHub Actions runner logs.
func isOTLPAttributesPresent(data *WorkflowData) bool {
	if data == nil || data.DryRun {
		return false
	}
	return strings.Contains(data.Env, "GH_AW_OTLP_ATTRIBUTES")
}

func getOTLPResourceAttributes(workflowData *WorkflowData) map[string]string {
	resolved := resolvedObservability(workflowData)
	if resolved.IsSuppressed() || resolved.IsDisabled() {
		return nil
	}
	return resolved.ResourceAttributes
}

func validateOTLPResourceAttributes(workflowData *WorkflowData) error {
	return resolvedObservability(workflowData).ValidateResourceAttributes()
}

// generateOTLPAttributesMaskStep returns a GitHub Actions step that runs
// mask_otlp_attributes.sh to issue the ::add-mask:: workflow command for every
// value in the GH_AW_OTLP_ATTRIBUTES JSON object.  Masking the values prevents
// user-supplied custom span attribute values (e.g. session IDs, user IDs) from
// appearing in plaintext in GitHub Actions runner logs.
func generateOTLPAttributesMaskStep() string {
	var sb strings.Builder
	sb.WriteString("      - name: Mask OTLP custom attribute values\n")
	sb.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/mask_otlp_attributes.sh\"\n")
	return sb.String()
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

func appendObservabilityAllowedDomains(workflowData *WorkflowData, resolved observability.Resolved) {
	domains := resolved.AllowedDomains()
	if len(domains) == 0 {
		return
	}
	if workflowData.NetworkPermissions == nil {
		workflowData.NetworkPermissions = &NetworkPermissions{}
	}
	workflowData.NetworkPermissions.Allowed = append(workflowData.NetworkPermissions.Allowed, domains...)
	for _, domain := range domains {
		otlpLog.Printf("Added OTLP domain to network allowlist: %s", domain)
	}
}

// allowOTLPEndpointDomains appends the statically resolvable OTLP endpoint
// hostnames (and workload identity hosts when applicable) to the workflow
// firewall allowlist.
func allowOTLPEndpointDomains(workflowData *WorkflowData, _ []otlpEndpointEntry) {
	appendObservabilityAllowedDomains(workflowData, resolvedObservability(workflowData))
}

// buildOTLPHeaderEnvLines returns the workflow env: lines carrying OTLP header values.
// OTEL_EXPORTER_OTLP_HEADERS holds the first endpoint headers (backward compat) and
// GH_AW_OTLP_ALL_HEADERS holds all endpoint headers comma-joined (used for masking).
// existingEnv is the workflow's user-defined env: block (before OTLP injection); keys
// already present there are skipped to avoid emitting a duplicate YAML mapping key.
func buildOTLPHeaderEnvLines(resolved observability.Resolved, existingEnv string) string {
	var lines string
	if firstHeaders := resolved.Endpoints[0].Headers; firstHeaders != "" {
		if workflowEnvHasKey(existingEnv, "OTEL_EXPORTER_OTLP_HEADERS") {
			otlpLog.Printf("Skipping OTEL_EXPORTER_OTLP_HEADERS injection: already defined by user")
		} else {
			lines += "\n  OTEL_EXPORTER_OTLP_HEADERS: " + firstHeaders
			otlpLog.Printf("Injected OTEL_EXPORTER_OTLP_HEADERS env var")
		}
	}
	if allHeaders := resolved.AllHeaders(); allHeaders != "" && len(resolved.Endpoints) > 1 {
		if workflowEnvHasKey(existingEnv, "GH_AW_OTLP_ALL_HEADERS") {
			otlpLog.Printf("Skipping GH_AW_OTLP_ALL_HEADERS injection: already defined by user")
		} else {
			lines += "\n  GH_AW_OTLP_ALL_HEADERS: " + allHeaders
			otlpLog.Printf("Injected GH_AW_OTLP_ALL_HEADERS env var for %d endpoints", len(resolved.Endpoints))
		}
	}
	return lines
}

// buildOTLPPayloadEnvLines returns the workflow env: lines carrying the encoded OTLP
// endpoint list, the resolved if-missing policy, and the custom span attributes.
// JSON values are single-quoted so YAML parsers do not interpret a leading '[' or '{'
// as a collection node rather than a plain string.
// existingEnv is the workflow's user-defined env: block (before OTLP injection); keys
// already present there are skipped to avoid emitting a duplicate YAML mapping key.
func buildOTLPPayloadEnvLines(resolved observability.Resolved, existingEnv string) string {
	var lines string
	if !workflowEnvHasKey(existingEnv, "GH_AW_OTLP_LOGS_ENABLED") {
		lines += "\n  GH_AW_OTLP_LOGS_ENABLED: ${{ vars.GH_AW_OTLP_LOGS_ENABLED }}"
	}
	if !workflowEnvHasKey(existingEnv, "GH_AW_OTLP_LOGS_MAX_BYTES") {
		lines += "\n  GH_AW_OTLP_LOGS_MAX_BYTES: ${{ vars.GH_AW_OTLP_LOGS_MAX_BYTES }}"
	}
	if encoded := resolved.EncodeEndpoints(); encoded != "" {
		if workflowEnvHasKey(existingEnv, "GH_AW_OTLP_ENDPOINTS") {
			otlpLog.Printf("Skipping GH_AW_OTLP_ENDPOINTS injection: already defined by user")
		} else {
			lines += "\n  GH_AW_OTLP_ENDPOINTS: '" + escapeYAMLSingleQuoted(encoded) + "'"
			otlpLog.Printf("Injected GH_AW_OTLP_ENDPOINTS env var")
		}
	}
	if ifMissingMode := resolved.EffectiveIfMissing; ifMissingMode == "warn" || ifMissingMode == "ignore" {
		if workflowEnvHasKey(existingEnv, "GH_AW_OTLP_IF_MISSING") {
			otlpLog.Printf("Skipping GH_AW_OTLP_IF_MISSING injection: already defined by user")
		} else {
			lines += "\n  GH_AW_OTLP_IF_MISSING: " + ifMissingMode
			otlpLog.Printf("Injected GH_AW_OTLP_IF_MISSING env var (%s)", ifMissingMode)
		}
	}
	if encoded := resolved.EncodeAttributes(); encoded != "" {
		if workflowEnvHasKey(existingEnv, "GH_AW_OTLP_ATTRIBUTES") {
			otlpLog.Printf("Skipping GH_AW_OTLP_ATTRIBUTES injection: already defined by user")
		} else {
			lines += "\n  GH_AW_OTLP_ATTRIBUTES: '" + escapeYAMLSingleQuoted(encoded) + "'"
			otlpLog.Printf("Injected GH_AW_OTLP_ATTRIBUTES env var (%d custom attributes)", len(resolved.Attributes))
		}
	}
	return lines
}

func isOTLPDisabled(frontmatter map[string]any) bool {
	enabled, ok := extractRawObservabilityMap(frontmatter)["otlp"].(bool)
	return ok && !enabled
}

func (c *Compiler) injectOTLPConfig(workflowData *WorkflowData) {
	resolved := resolvedObservability(workflowData)
	if resolved.IsSuppressed() {
		return
	}
	if resolved.IsDisabled() {
		injectLocalOTLPMetricsDefault(workflowData)
		return
	}
	if len(resolved.Endpoints) == 0 {
		return
	}
	workflowData.OTLPUsesEnterpriseDefaults = resolved.UsesEnterpriseDefaults

	otlpLog.Printf("Injecting OTLP configuration: %d endpoint(s)", len(resolved.Endpoints))

	// 1. Add all static OTLP endpoint domains to the firewall allowlist.
	appendObservabilityAllowedDomains(workflowData, resolved)

	firstEndpoint := resolved.Endpoints[0].URL
	firstHeaders := resolved.Endpoints[0].Headers
	serviceName := otelServiceName(workflowData)

	otlpEnvLines := buildOTLPConfigEnvLines(workflowData, resolved, firstEndpoint, serviceName)

	if otlpEnvLines == "" {
		otlpLog.Printf("No OTLP env vars injected: all keys already defined by user")
	} else if workflowData.Env == "" {
		workflowData.Env = "env:\n" + otlpEnvLines
	} else {
		workflowData.Env = workflowData.Env + "\n" + otlpEnvLines
	}
	otlpLog.Printf("Injected OTEL env vars into workflow env block")

	// Store the resolved values so downstream code (mcp_gateway_config,
	// mcp_setup_generator) can use workflowData fields as the single source of truth.
	workflowData.OTLPEndpoint = firstEndpoint
	workflowData.OTLPHeaders = firstHeaders
	workflowData.OTLPEndpoints = resolved.EncodeEndpoints()
}

func injectLocalOTLPMetricsDefault(workflowData *WorkflowData) {
	existingEnv := workflowData.Env
	if workflowEnvHasKey(existingEnv, compilerenv.OTLPMetrics) {
		return
	}
	metricsLine := fmt.Sprintf("  %s: ${{ vars.%s || 'true' }}", compilerenv.OTLPMetrics, compilerenv.OTLPMetrics)
	if workflowData.Env == "" {
		workflowData.Env = "env:\n" + metricsLine
	} else {
		workflowData.Env += "\n" + metricsLine
	}
}

func buildOTLPConfigEnvLines(workflowData *WorkflowData, resolved observability.Resolved, endpoint, serviceName string) string {
	existingEnv := workflowData.Env
	var envKeyLines []string
	addEnvLine := func(key, line string) {
		if workflowEnvHasKey(existingEnv, key) {
			otlpLog.Printf("Skipping %s injection: already defined by user", key)
			return
		}
		envKeyLines = append(envKeyLines, line)
	}
	addEnvLine("OTEL_EXPORTER_OTLP_ENDPOINT", "  OTEL_EXPORTER_OTLP_ENDPOINT: "+endpoint)
	addEnvLine(compilerenv.OTLPProtocol, fmt.Sprintf("  %s: ${{ vars.%s }}", compilerenv.OTLPProtocol, compilerenv.OTLPProtocol))
	addEnvLine(compilerenv.OTLPMetrics, fmt.Sprintf("  %s: ${{ vars.%s || 'true' }}", compilerenv.OTLPMetrics, compilerenv.OTLPMetrics))
	addEnvLine("OTEL_SERVICE_NAME", "  OTEL_SERVICE_NAME: "+serviceName)
	addEnvLine("OTEL_RESOURCE_ATTRIBUTES", "  OTEL_RESOURCE_ATTRIBUTES: '"+escapeYAMLSingleQuoted(otelResourceAttributes(workflowData))+"'")
	otlpEnvLines := strings.Join(envKeyLines, "\n")
	otlpEnvLines += buildOTLPHeaderEnvLines(resolved, existingEnv)
	otlpEnvLines += buildOTLPPayloadEnvLines(resolved, existingEnv)
	return strings.TrimPrefix(otlpEnvLines, "\n")
}

func otelServiceName(workflowData *WorkflowData) string {
	const defaultServiceName = "gh-aw"
	if workflowData == nil {
		return defaultServiceName
	}

	// Prefer the file-based WorkflowID to avoid collisions across workflows that
	// may share display names; fall back to workflow Name when WorkflowID is
	// unavailable (for workflow_call-only contexts).
	workflowIDOrName := strings.TrimSpace(workflowData.WorkflowID)
	if workflowIDOrName == "" {
		workflowIDOrName = workflowData.Name
	}

	// SanitizeWorkflowName lowercases the workflow identifier and converts
	// separators/special characters (spaces, slashes, etc.) to hyphens so the
	// service suffix is stable and backend-friendly.
	sanitizedWorkflowName := SanitizeWorkflowName(workflowIDOrName)
	if sanitizedWorkflowName == "" {
		return defaultServiceName
	}

	return defaultServiceName + "." + sanitizedWorkflowName
}

// encodeOTELResourceAttributeValue applies RFC 3986 percent-encoding to the
// UTF-8 bytes used in OTEL_RESOURCE_ATTRIBUTES keys/values.
func encodeOTELResourceAttributeValue(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func formatOTELResourceAttribute(key, value string) string {
	trimmedKey := canonicalOTelAttributeName(strings.TrimSpace(key))
	trimmedValue := strings.TrimSpace(value)
	if strings.Contains(trimmedValue, "${{") {
		return encodeOTELResourceAttributeValue(trimmedKey) + "=" + trimmedValue
	}
	return encodeOTELResourceAttributeValue(trimmedKey) + "=" + encodeOTELResourceAttributeValue(trimmedValue)
}

func otelResourceAttributes(workflowData *WorkflowData) string {
	workflowNameAttrValue := "unknown"
	if workflowData != nil {
		if workflowName := strings.TrimSpace(workflowData.Name); workflowName != "" {
			workflowNameAttrValue = workflowName
		}
	}

	attrs := []string{
		formatOTELResourceAttribute(OTelAttrWorkflowName, workflowNameAttrValue),
		formatOTELResourceAttribute(OTelAttrRepository, "${{ github.repository }}"),
		formatOTELResourceAttribute(OTelAttrRunID, "${{ github.run_id }}"),
		formatOTELResourceAttribute(OTelAttrGitHubRunID, "${{ github.run_id }}"),
	}
	if engineID := ResolveEngineID(workflowData); engineID != "" {
		attrs = append(attrs, formatOTELResourceAttribute(OTelAttrEngineID, engineID))
	}
	resourceAttrs := getOTLPResourceAttributes(workflowData)
	if len(resourceAttrs) > 0 {
		keys := sliceutil.SortedKeys(resourceAttrs)
		for _, key := range keys {
			attrs = append(attrs, formatOTELResourceAttribute(key, resourceAttrs[key]))
		}
	}
	return strings.Join(attrs, ",")
}
