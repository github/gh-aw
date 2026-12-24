package workflow

import (
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/model"
	"maps"
	"net/url"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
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

func resolveObservability(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (observability.Resolved, error) {
	var mainSection any
	var rootMetadata map[string]any
	if frontmatter != nil {
		mainSection = frontmatter["observability"]
		rootMetadata, _ = frontmatter["metadata"].(map[string]any)
	}

	mainCfg, err := observability.Decode(mainSection)
	if err != nil {
		return observability.Resolved{}, err
	}
	var importedCfgs []observability.Config
	if mainCfg.State != observability.StateDisabled {
		importedCfgs, err = decodeImportedSections(importsResult, "observability", decodeImportedObservability)
		if err != nil {
			return observability.Resolved{}, err
		}
	}
	return observability.Resolve(mainCfg, importedCfgs, rootMetadata)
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

// resolvedObservability returns the resolved observability slice, or the zero
// value when workflowData is nil or observability has not been resolved.
func resolvedObservability(data *WorkflowData) observability.Resolved {
	if data == nil {
		return observability.Resolved{}
	}
	return data.Observability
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
		scan(app.AppID)
		scan(app.PrivateKey)
		scan(app.Owner)
		for _, repo := range app.Repositories {
			scan(repo)
		}
		for _, perm := range app.Permissions {
			scan(perm)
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

func (refs jobActionRefs) generateOTLPOIDCMintStepForJob(appTokens *appTokenOrigins, jobName string, resolved observability.Resolved) ([]actions.Step, string, bool) {
	if app := resolved.GitHubAppCredentials(); app != nil {
		otlpLog.Print("Generating OTLP GitHub App token mint step before setup")
		return refs.buildGitHubAppTokenMintStepForJob(appTokens, jobName, app, nil, "", "", "Mint OTLP GitHub App token", otlpOIDCMintStepID), otlpOIDCMintStepID, false
	}

	workloadIdentity := resolved.ActiveWorkloadIdentity()
	githubApp := resolved.ActiveGitHubAppOIDC()
	if workloadIdentity == nil && githubApp == nil {
		return nil, "", false
	}

	pin := refs.Pin("actions/github-script")
	exchange := func(script string) actions.ActionStep {
		var source strings.Builder
		for line := range strings.SplitSeq(removeJavaScriptComments(script), "\n") {
			if strings.TrimSpace(line) != "" {
				source.WriteString(line)
				source.WriteByte('\n')
			}
		}
		step := actions.GitHubScript(pin, source.String())
		step.ID = otlpWIFExchangeStepID
		step.Name = "Exchange OTLP workload identity token"
		return step
	}
	if workloadIdentity != nil && strings.EqualFold(strings.TrimSpace(workloadIdentity.Provider), "azure") {
		step := exchange(getExchangeOTLPAzureWorkloadIdentityScript())
		step.SetEnv("GH_AW_OTLP_AZURE_TENANT_ID", actions.Literal(workloadIdentity.AzureTenantID))
		step.SetEnv("GH_AW_OTLP_AZURE_CLIENT_ID", actions.Literal(workloadIdentity.AzureClientID))
		step.SetEnv("GH_AW_OTLP_AZURE_CLOUD", actions.Literal(workloadIdentity.AzureCloud))
		step.SetEnv("GH_AW_OTLP_WIF_AUDIENCE", actions.Literal(workloadIdentity.Audience))
		return []actions.Step{step}, otlpWIFExchangeStepID, true
	}
	otlpLog.Print("Generating OTLP OIDC token mint step before setup")
	var audience string
	var stsAudience string
	if workloadIdentity != nil {
		audience, stsAudience = observability.GoogleWIFAudiences(workloadIdentity.Audience)
	} else {
		audience = strings.TrimSpace(githubApp.Audience)
	}
	mint := actions.GitHubScript(pin, `const audience = (process.env.GH_AW_OTLP_OIDC_AUDIENCE || '').trim();
const token = audience ? await core.getIDToken(audience) : await core.getIDToken();
core.setSecret(token);
core.setOutput('token', token);
`)
	mint.ID = otlpOIDCMintStepID
	mint.Name = "Mint OTLP OIDC token"
	if audience != "" {
		mint.SetEnv("GH_AW_OTLP_OIDC_AUDIENCE", actions.Literal(audience))
	}
	if workloadIdentity == nil {
		return []actions.Step{mint}, otlpOIDCMintStepID, true
	}
	step := exchange(getExchangeOTLPWorkloadIdentityScript())
	step.SetEnv("GH_AW_OTLP_OIDC_TOKEN", actions.Literal("${{ steps."+otlpOIDCMintStepID+".outputs.token }}"))
	step.SetEnv("GH_AW_OTLP_WIF_AUDIENCE", actions.Literal(stsAudience))
	if account := strings.TrimSpace(workloadIdentity.ServiceAccount); account != "" {
		step.SetEnv("GH_AW_OTLP_WIF_SERVICE_ACCOUNT", actions.Literal(account))
	}
	return []actions.Step{mint, step}, otlpWIFExchangeStepID, true
}

// isOTLPEnabled returns true when OTLP has been configured in the workflow (including
// imported frontmatter). It checks whether resolveOTLPConfig has already written the
// OTEL_EXPORTER_OTLP_ENDPOINT env var into workflowData.Env, which is the authoritative
// result of OTLP detection after all frontmatter (main + imports) has been processed.
func isOTLPEnabled(data *WorkflowData) bool {
	if data == nil || data.Observability.IsSuppressed() {
		return false
	}
	return strings.Contains(data.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT") || strings.Contains(data.Env.YAML, "GH_AW_OTLP_ENDPOINTS")
}

func isOTLPLocalTelemetryEnabled(data *WorkflowData) bool {
	if data == nil || data.Observability.IsSuppressed() {
		return false
	}
	return isOTLPEnabled(data) || resolvedObservability(data).IsDisabled()
}

func observabilityPrimaryEndpoint(data *WorkflowData) observability.ResolvedEndpoint {
	if !isOTLPEnabled(data) || !workflowEnvHasKey(data.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT") {
		return observability.ResolvedEndpoint{}
	}
	return data.Observability.PrimaryEndpoint()
}

// isOTLPDefaultCredentialsCheckNeeded returns true when the OTLP endpoint comes
// from the enterprise default environment (vars.GH_AW_DEFAULT_OTLP_ENDPOINT /
// secrets.GH_AW_DEFAULT_OTLP_HEADERS) rather than from workflow frontmatter. In
// that case a runtime check validates that credentials accompany a configured
// endpoint.
func isOTLPDefaultCredentialsCheckNeeded(data *WorkflowData) bool {
	return isOTLPEnabled(data) && data.Observability.NeedsDefaultCredentialsCheck()
}

// generateOTLPDefaultCredentialsCheckStep returns a GitHub Actions step that runs
// check_otlp_default_credentials.sh. The script is a no-op when the enterprise
// default endpoint variable is empty and fails the job when the endpoint is set
// without the matching headers secret.
func generateOTLPDefaultCredentialsCheckStep() actions.RunStep {
	return actions.RunStep{StepOptions: actions.StepOptions{Name: "Check OTLP telemetry configuration"}, Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/check_otlp_default_credentials.sh\""}
}

// isOTLPHeadersPresent returns true when OTEL_EXPORTER_OTLP_HEADERS or
// GH_AW_OTLP_ALL_HEADERS has been injected into the workflow-level env block.
// This indicates that header masking is needed so that authentication tokens in
// the header value do not leak into GitHub Actions runner logs.
func isOTLPHeadersPresent(data *WorkflowData) bool {
	if data == nil || data.Observability.IsSuppressed() {
		return false
	}
	return strings.Contains(data.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS") ||
		strings.Contains(data.Env.YAML, "GH_AW_OTLP_ALL_HEADERS")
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
func generateOTLPHeadersMaskStep() actions.RunStep {
	return actions.RunStep{StepOptions: actions.StepOptions{Name: "Mask OTLP telemetry headers"}, Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/mask_otlp_headers.sh\""}
}

// isOTLPAttributesPresent returns true when GH_AW_OTLP_ATTRIBUTES has been
// injected into the workflow-level env block. This indicates that attribute
// value masking is needed so that user-supplied values do not leak into
// GitHub Actions runner logs.
func isOTLPAttributesPresent(data *WorkflowData) bool {
	if data == nil || data.Observability.IsSuppressed() {
		return false
	}
	return strings.Contains(data.Env.YAML, "GH_AW_OTLP_ATTRIBUTES")
}

// generateOTLPAttributesMaskStep returns a GitHub Actions step that runs
// mask_otlp_attributes.sh to issue the ::add-mask:: workflow command for every
// value in the GH_AW_OTLP_ATTRIBUTES JSON object. Masking the values prevents
// user-supplied custom span attribute values (e.g. session IDs, user IDs) from
// appearing in plaintext in GitHub Actions runner logs.
func generateOTLPAttributesMaskStep() actions.RunStep {
	return actions.RunStep{StepOptions: actions.StepOptions{Name: "Mask OTLP custom attribute values"}, Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/mask_otlp_attributes.sh\""}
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

func observabilityNetwork(network NetworkPermissions, resolved observability.Resolved) NetworkPermissions {
	domains := resolved.AllowedDomains()
	if len(domains) == 0 {
		return network
	}
	for _, domain := range domains {
		otlpLog.Printf("Added OTLP domain to network allowlist: %s", domain)
	}
	return network.WithAddedAllowedDomains(domains...)
}

func resolveOTLPConfig(data *WorkflowData) (model.WorkflowEnv, NetworkPermissions) {
	resolved := resolvedObservability(data)
	defaults := otlpEnvDefaults(data, resolved)
	if len(defaults) == 0 {
		return data.Env, data.Network
	}
	return withWorkflowEnvDefaults(data.Env, defaults), observabilityNetwork(data.Network, resolved)
}

func otlpEnvDefaults(data *WorkflowData, resolved observability.Resolved) []workflowEnvDefault {
	metrics := workflowEnvDefault{compilerenv.OTLPMetrics, fmt.Sprintf("${{ vars.%s || 'true' }}", compilerenv.OTLPMetrics)}
	if resolved.IsDisabled() {
		return []workflowEnvDefault{metrics}
	}
	primary := resolved.PrimaryEndpoint()
	if primary.URL == "" {
		return nil
	}

	defaults := []workflowEnvDefault{
		{"OTEL_EXPORTER_OTLP_ENDPOINT", primary.URL},
		{compilerenv.OTLPProtocol, fmt.Sprintf("${{ vars.%s }}", compilerenv.OTLPProtocol)},
		metrics,
		{"OTEL_SERVICE_NAME", otelServiceName(data)},
		{"OTEL_RESOURCE_ATTRIBUTES", "'" + escapeYAMLSingleQuoted(otelResourceAttributes(data)) + "'"},
	}
	if primary.Headers != "" {
		defaults = append(defaults, workflowEnvDefault{"OTEL_EXPORTER_OTLP_HEADERS", primary.Headers})
	}
	if headers := resolved.AllHeaders(); headers != "" && len(resolved.Endpoints) > 1 {
		defaults = append(defaults, workflowEnvDefault{"GH_AW_OTLP_ALL_HEADERS", headers})
	}
	defaults = append(defaults,
		workflowEnvDefault{"GH_AW_OTLP_LOGS_ENABLED", "${{ vars.GH_AW_OTLP_LOGS_ENABLED }}"},
		workflowEnvDefault{"GH_AW_OTLP_LOGS_MAX_BYTES", "${{ vars.GH_AW_OTLP_LOGS_MAX_BYTES }}"},
	)
	// Quote JSON so YAML treats collections as strings.
	if encoded := resolved.EncodeEndpoints(); encoded != "" {
		defaults = append(defaults, workflowEnvDefault{"GH_AW_OTLP_ENDPOINTS", "'" + escapeYAMLSingleQuoted(encoded) + "'"})
	}
	if mode := resolved.EffectiveIfMissing; mode == "warn" || mode == "ignore" {
		defaults = append(defaults, workflowEnvDefault{"GH_AW_OTLP_IF_MISSING", mode})
	}
	if encoded := resolved.EncodeAttributes(); encoded != "" {
		defaults = append(defaults, workflowEnvDefault{"GH_AW_OTLP_ATTRIBUTES", "'" + escapeYAMLSingleQuoted(encoded) + "'"})
	}
	return defaults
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
		workflowIDOrName = workflowData.DisplayName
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
		if workflowName := strings.TrimSpace(workflowData.DisplayName); workflowName != "" {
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
