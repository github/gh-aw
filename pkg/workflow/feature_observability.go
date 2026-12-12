package workflow

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
)

var otlpLog = logger.New("workflow:observability_otlp")

const (
	// otlpOIDCMintStepID is the step ID of the GitHub OIDC token mint step used for OTLP export auth.
	otlpOIDCMintStepID = "mint-otlp-oidc-token"
	// otlpWIFExchangeStepID is the step ID of the workload identity token exchange step.
	otlpWIFExchangeStepID = "exchange-otlp-workload-identity-token"
)

func (c *Compiler) resolveObservability(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	var rootMetadata map[string]any
	if frontmatter != nil {
		mainSection = frontmatter["observability"]
		rootMetadata, _ = frontmatter["metadata"].(map[string]any)
	}

	mainCfg, err := observability.Decode(mainSection)
	if err != nil {
		return err
	}
	var importedCfgs []observability.Config
	if mainCfg.State != observability.StateDisabled {
		importedCfgs, err = decodeImportedSections(importsResult, "observability", decodeImportedObservability)
		if err != nil {
			return err
		}
	}
	resolved, err := observability.Resolve(mainCfg, importedCfgs, rootMetadata)
	if err != nil {
		return err
	}

	workflowData.Slices.Observability = resolved
	return nil
}

func decodeImportedObservability(section any) (observability.Config, error) {
	// Shared markdown can use a non-object observability key unrelated to OTLP.
	obs, ok := section.(map[string]any)
	if !ok {
		return observability.Config{}, nil
	}
	if otlp, ok := obs["otlp"].(map[string]any); ok {
		if _, exists := otlp["workload-identity"]; exists {
			// Workload identity belongs to the main workflow and is never inherited.
			otlp = maps.Clone(otlp)
			delete(otlp, "workload-identity")
			obs = maps.Clone(obs)
			obs["otlp"] = otlp
		}
	}
	return observability.Decode(obs)
}

// resolvedObservability returns the slice, with a fallback for readers invoked
// directly without first running the compiler's settings and validation phases.
func resolvedObservability(data *WorkflowData) observability.Resolved {
	if data == nil {
		return observability.Resolved{}
	}
	if data.Slices.Observability.IsResolved() {
		return data.Slices.Observability
	}
	resolved, err := resolveObservabilityFromData(data)
	if err != nil {
		otlpLog.Printf("Cannot resolve observability from workflow data: %v", err)
		return observability.Resolved{}
	}
	return resolved
}

func resolveObservabilityFromData(data *WorkflowData) (observability.Resolved, error) {
	if data.DryRun {
		return (observability.Resolved{}).DryRun(), nil
	}
	cfg, err := observability.Decode(data.RawFrontmatter["observability"])
	if err != nil {
		return observability.Resolved{}, err
	}
	metadata, _ := data.RawFrontmatter["metadata"].(map[string]any)
	return observability.Resolve(cfg, nil, metadata)
}

func hasOTLPGitHubOIDCAuth(data *WorkflowData) bool {
	return resolvedObservability(data).HasGitHubOIDCAuth()
}

func requiresOTLPUserIDTokenPermission(data *WorkflowData) bool {
	return resolvedObservability(data).RequiresUserIDTokenPermission()
}

func observabilitySecretsSerializationExpressions(workflowData *WorkflowData) []string {
	resolved := resolvedObservability(workflowData)
	if resolved.IsSuppressed() || resolved.IsDisabled() {
		return nil
	}
	var found []string
	scan := func(s string) {
		found = append(found, findSecretsSerializationExpressions(s)...)
	}
	for _, ep := range resolved.Endpoints {
		scan(ep.URL)
		scan(ep.Headers)
		scan(ep.MetricsURL)
		scan(ep.MetricsHeaders)
	}
	for _, v := range resolved.Attributes {
		scan(v)
	}
	for _, v := range resolved.ResourceAttributes {
		scan(v)
	}
	if app := resolved.GitHubApp; app != nil {
		scan(app.Audience)
		if cred := app.Credentials; cred != nil {
			scan(cred.AppID)
			scan(cred.PrivateKey)
			scan(cred.Owner)
			for _, repo := range cred.Repositories {
				scan(repo)
			}
			for _, perm := range cred.Permissions {
				scan(perm)
			}
		}
	}
	if wi := resolved.WorkloadIdentity; wi != nil {
		scan(wi.Provider)
		scan(wi.Audience)
		scan(wi.ServiceAccount)
		scan(wi.AzureTenantID)
		scan(wi.AzureClientID)
		scan(wi.AzureCloud)
	}
	return found
}

func (c *Compiler) generateOTLPOIDCMintStep(data *WorkflowData) []string {
	lines, _ := c.generateOTLPOIDCMintStepForJob("", data)
	return lines
}

func (c *Compiler) generateOTLPOIDCMintStepForJob(jobName string, data *WorkflowData) ([]string, string) { //nolint:largefunc // Step assembly for OTLP auth forms is centralized in the slice adapter.
	resolved := resolvedObservability(data)

	if app := resolved.GitHubAppCredentials(); app != nil {
		otlpLog.Print("Generating OTLP GitHub App token mint step before setup")
		return c.buildGitHubAppTokenMintStepForJob(jobName, app, nil, "", "", "Mint OTLP GitHub App token", otlpOIDCMintStepID), otlpOIDCMintStepID
	}

	workloadIdentity := resolved.ActiveWorkloadIdentity()
	githubApp := resolved.ActiveGitHubAppOIDC()
	if workloadIdentity == nil && githubApp == nil {
		return nil, ""
	}

	if workloadIdentity != nil && strings.EqualFold(strings.TrimSpace(workloadIdentity.Provider), "azure") {
		lines := []string{
			"      - name: Exchange OTLP workload identity token\n",
			fmt.Sprintf("        id: %s\n", otlpWIFExchangeStepID),
			fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
			"        env:\n",
		}
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_TENANT_ID", workloadIdentity.AzureTenantID))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_CLIENT_ID", workloadIdentity.AzureClientID))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_CLOUD", workloadIdentity.AzureCloud))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_AUDIENCE", workloadIdentity.Audience))
		lines = append(lines, "        with:\n", "          script: |\n")
		return append(lines, FormatJavaScriptForYAML(getExchangeOTLPAzureWorkloadIdentityScript())...), otlpWIFExchangeStepID
	}

	otlpLog.Print("Generating OTLP OIDC token mint step before setup")
	var audience string
	var stsAudience string
	if workloadIdentity != nil {
		audience, stsAudience = observability.GoogleWIFAudiences(workloadIdentity.Audience)
	} else {
		audience = strings.TrimSpace(githubApp.Audience)
	}
	lines := []string{
		"      - name: Mint OTLP OIDC token\n",
		fmt.Sprintf("        id: %s\n", otlpOIDCMintStepID),
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        with:\n",
		"          script: |\n",
		"            const audience = (process.env.GH_AW_OTLP_OIDC_AUDIENCE || '').trim();\n",
		"            const token = audience ? await core.getIDToken(audience) : await core.getIDToken();\n",
		"            core.setSecret(token);\n",
		"            core.setOutput('token', token);\n",
	}

	if audience != "" {
		lines = append(lines, "        env:\n")
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_OIDC_AUDIENCE", audience))
	}

	if workloadIdentity != nil {
		otlpLog.Print("Generating Google OTLP workload identity token exchange step before setup")
		lines = append(lines,
			"      - name: Exchange OTLP workload identity token\n",
			fmt.Sprintf("        id: %s\n", otlpWIFExchangeStepID),
			fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
			"        env:\n",
			fmt.Sprintf("          GH_AW_OTLP_OIDC_TOKEN: ${{ steps.%s.outputs.token }}\n", otlpOIDCMintStepID),
		)
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_AUDIENCE", stsAudience))
		if serviceAccount := strings.TrimSpace(workloadIdentity.ServiceAccount); serviceAccount != "" {
			lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_SERVICE_ACCOUNT", serviceAccount))
		}
		lines = append(lines,
			"        with:\n",
			"          script: |\n",
		)
		return append(lines, FormatJavaScriptForYAML(getExchangeOTLPWorkloadIdentityScript())...), otlpWIFExchangeStepID
	}

	return lines, otlpOIDCMintStepID
}

// isOTLPEnabled returns true when OTLP has been configured in the workflow (including
// imported frontmatter). It checks whether injectOTLPConfig has already written the
// OTEL_EXPORTER_OTLP_ENDPOINT env var into workflowData.Env, which is the authoritative
// result of OTLP detection after all frontmatter (main + imports) has been processed.
func isOTLPEnabled(data *WorkflowData) bool {
	if data == nil || data.DryRun || data.Slices.Observability.IsSuppressed() {
		return false
	}
	return strings.Contains(data.Env, "OTEL_EXPORTER_OTLP_ENDPOINT") || strings.Contains(data.Env, "GH_AW_OTLP_ENDPOINTS")
}

func isOTLPLocalTelemetryEnabled(data *WorkflowData) bool {
	if data == nil || data.DryRun || data.Slices.Observability.IsSuppressed() {
		return false
	}
	return isOTLPEnabled(data) || resolvedObservability(data).IsDisabled()
}

func observabilityPrimaryEndpoint(data *WorkflowData) observability.ResolvedEndpoint {
	if !isOTLPEnabled(data) || !workflowEnvHasKey(data.Env, "OTEL_EXPORTER_OTLP_ENDPOINT") {
		return observability.ResolvedEndpoint{}
	}
	return data.Slices.Observability.PrimaryEndpoint()
}

// isOTLPDefaultCredentialsCheckNeeded returns true when the OTLP endpoint comes
// from the enterprise default environment (vars.GH_AW_DEFAULT_OTLP_ENDPOINT /
// secrets.GH_AW_DEFAULT_OTLP_HEADERS) rather than from workflow frontmatter. In
// that case a runtime check validates that credentials accompany a configured
// endpoint.
func isOTLPDefaultCredentialsCheckNeeded(data *WorkflowData) bool {
	return isOTLPEnabled(data) && data.Slices.Observability.NeedsDefaultCredentialsCheck()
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

// isOTLPHeadersPresent returns true when OTEL_EXPORTER_OTLP_HEADERS or
// GH_AW_OTLP_ALL_HEADERS has been injected into the workflow-level env block.
// This indicates that header masking is needed so that authentication tokens in
// the header value do not leak into GitHub Actions runner logs.
func isOTLPHeadersPresent(data *WorkflowData) bool {
	if data == nil || data.DryRun || data.Slices.Observability.IsSuppressed() {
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

// isOTLPAttributesPresent returns true when GH_AW_OTLP_ATTRIBUTES has been
// injected into the workflow-level env block. This indicates that attribute
// value masking is needed so that user-supplied values do not leak into
// GitHub Actions runner logs.
func isOTLPAttributesPresent(data *WorkflowData) bool {
	if data == nil || data.DryRun || data.Slices.Observability.IsSuppressed() {
		return false
	}
	return strings.Contains(data.Env, "GH_AW_OTLP_ATTRIBUTES")
}

// generateOTLPAttributesMaskStep returns a GitHub Actions step that runs
// mask_otlp_attributes.sh to issue the ::add-mask:: workflow command for every
// value in the GH_AW_OTLP_ATTRIBUTES JSON object. Masking the values prevents
// user-supplied custom span attribute values (e.g. session IDs, user IDs) from
// appearing in plaintext in GitHub Actions runner logs.
func generateOTLPAttributesMaskStep() string {
	var sb strings.Builder
	sb.WriteString("      - name: Mask OTLP custom attribute values\n")
	sb.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/mask_otlp_attributes.sh\"\n")
	return sb.String()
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

func validateOTLPWorkloadIdentity(workflowData *WorkflowData) error {
	return resolvedObservability(workflowData).ValidateWorkloadIdentity()
}

func validateOTLPMetricsURLs(data *WorkflowData) error {
	return resolvedObservability(data).ValidateMetricsURLs()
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

// buildOTLPHeaderEnvLines returns the workflow env: lines carrying OTLP header values.
// OTEL_EXPORTER_OTLP_HEADERS holds the first endpoint headers (backward compat) and
// GH_AW_OTLP_ALL_HEADERS holds all endpoint headers comma-joined (used for masking).
// existingEnv is the workflow's user-defined env: block (before OTLP injection); keys
// already present there are skipped to avoid emitting a duplicate YAML mapping key.
func buildOTLPHeaderEnvLines(resolved observability.Resolved, existingEnv string) string {
	var lines string
	if firstHeaders := resolved.PrimaryEndpoint().Headers; firstHeaders != "" {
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

func (c *Compiler) injectOTLPConfig(workflowData *WorkflowData) {
	resolved := resolvedObservability(workflowData)
	if workflowData != nil && !workflowData.Slices.Observability.IsResolved() && resolved.IsResolved() {
		workflowData.Slices.Observability = resolved
	}
	if resolved.IsSuppressed() {
		return
	}
	if resolved.IsDisabled() {
		injectLocalOTLPMetricsDefault(workflowData)
		return
	}
	firstEndpoint := resolved.PrimaryEndpoint().URL
	if firstEndpoint == "" {
		return
	}

	otlpLog.Printf("Injecting OTLP configuration: %d endpoint(s)", len(resolved.Endpoints))

	// 1. Add all static OTLP endpoint domains to the firewall allowlist.
	appendObservabilityAllowedDomains(workflowData, resolved)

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
