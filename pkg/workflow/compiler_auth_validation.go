package workflow

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/semverutil"
)

// validateGCPWIFEngineAuth returns an error when engine.auth declares
// provider=gcp with type=github-oidc but is missing one or more of the three
// required fields (workload-identity-provider, service-account, project).
// Without these fields the WIF exchange cannot succeed and GEMINI_API_KEY will
// also be absent, causing a guaranteed runtime failure that is hard to diagnose.
func validateGCPWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return nil
	}
	auth := workflowData.EngineConfig.Auth
	if auth.Type != "github-oidc" || auth.Provider != "gcp" {
		return nil
	}

	var missing []string
	if auth.GoogleWorkloadIdentityProvider == "" {
		missing = append(missing, "workload-identity-provider")
	}
	if auth.GoogleServiceAccount == "" {
		missing = append(missing, "service-account")
	}
	if auth.GoogleProject == "" {
		missing = append(missing, "project")
	}
	if len(missing) > 0 {
		return fmt.Errorf("engine.auth with provider=gcp requires the following fields: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (c *Compiler) validateWIFEngineAuth(workflowData *WorkflowData) error {
	if err := validateDatabricksOIDC(workflowData); err != nil {
		return err
	}
	if workflowData != nil && workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil &&
		!workflowData.SafeOutputs.ThreatDetection.EngineDisabled {
		engineID := c.getThreatDetectionEngineID(workflowData)
		detectionData := buildExternalDetectorWorkflowData(workflowData, engineID)
		detectionData.Model = inheritedDetectionModel(workflowData, engineID)
		if workflowData.SafeOutputs.ThreatDetection.Model != "" {
			detectionData.Model = workflowData.SafeOutputs.ThreatDetection.Model
		}
		if err := validateDatabricksOIDC(detectionData); err != nil {
			return fmt.Errorf("safe-outputs.threat-detection: %w", err)
		}
	}
	if err := validateTargetAuthSchemes(workflowData); err != nil {
		return err
	}
	if err := validateAzureWIFEngineAuth(workflowData); err != nil {
		return err
	}
	if err := validateGCPWIFEngineAuth(workflowData); err != nil {
		return err
	}
	if err := validateOpenAIWIFEngineAuthAtPath(workflowData, "engine"); err != nil {
		return err
	}
	return c.validateThreatDetectionOpenAIWIFEngineAuth(workflowData)
}

func validateDatabricksOIDC(data *WorkflowData) error {
	if data == nil || data.EngineConfig == nil {
		return nil
	}
	config := data.EngineConfig
	auth := config.Auth
	agent := getAgentConfig(data)
	if !isDatabricksOIDC(data) && effectiveDatabricksAuthProvider(data) != "databricks" {
		return nil
	}
	if !isDatabricksOIDC(data) {
		return errors.New("databricks OIDC requires engine.auth with type=github-oidc and provider=databricks")
	}
	if agent != nil {
		for _, key := range []string{"AWF_AUTH_TYPE", "AWF_AUTH_PROVIDER", "AWF_AUTH_DATABRICKS_HOST", "AWF_AUTH_OIDC_AUDIENCE", "ANTHROPIC_BASE_URL"} {
			if _, ok := agent.Env[key]; ok {
				return fmt.Errorf("sandbox.agent.env.%s cannot override Databricks OIDC configuration; use engine.env", key)
			}
		}
	}
	for key, expected := range map[string]string{"AWF_AUTH_TYPE": "github-oidc", "AWF_AUTH_PROVIDER": "databricks"} {
		if value, ok := config.Env[key]; ok && value != expected {
			return fmt.Errorf("engine.env.%s must match engine.auth for Databricks OIDC", key)
		}
	}
	hostValue, audience := auth.DatabricksHost, auth.Audience
	if value, ok := config.Env["AWF_AUTH_DATABRICKS_HOST"]; ok {
		hostValue = value
	}
	if value, ok := config.Env["AWF_AUTH_OIDC_AUDIENCE"]; ok {
		audience = value
	}
	if strings.TrimSpace(auth.DatabricksHost) == "" || strings.TrimSpace(hostValue) == "" || strings.TrimSpace(audience) == "" {
		return errors.New("engine.auth with provider=databricks requires databricks-host and audience")
	}
	if config.ID != "claude" {
		return errors.New("engine.id: auth.provider=databricks requires claude")
	}
	if NewClaudeEngine().ResolveLLMProvider(data) != LLMProviderAnthropic {
		return errors.New("engine.auth with provider=databricks requires the Anthropic inference provider")
	}
	if !isFirewallEnabled(data) {
		return errors.New("engine.auth with provider=databricks requires the firewall to be enabled")
	}
	if err := validateDatabricksURLs(auth.DatabricksHost, hostValue, config.Env["ANTHROPIC_BASE_URL"]); err != nil {
		return err
	}
	for _, arg := range customAWFArgs(data) {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--config", "--anthropic-api-target", "--anthropic-api-base-path":
			return fmt.Errorf("%s cannot be used with Databricks OIDC; configure the gateway through engine.env.ANTHROPIC_BASE_URL", name)
		}
	}
	return validateAWFFeatureVersion(data, "engine.auth", "Databricks OIDC", string(constants.AWFDatabricksOIDCMinVersion))
}

func effectiveDatabricksAuthProvider(data *WorkflowData) string {
	provider, ok := parseEnvYAMLSection(data.Env)["AWF_AUTH_PROVIDER"].(string)
	if !ok {
		provider = ""
	}
	config := data.EngineConfig
	if value, ok := config.Env["AWF_AUTH_PROVIDER"]; ok {
		provider = value
	} else if config.Auth != nil && config.Auth.Provider != "" {
		provider = config.Auth.Provider
	}
	if agent := getAgentConfig(data); agent != nil {
		if value, ok := agent.Env["AWF_AUTH_PROVIDER"]; ok {
			provider = value
		}
	}
	return provider
}

func validateDatabricksURLs(declaredHost, effectiveHost, base string) error {
	var host *url.URL
	for _, value := range []string{declaredHost, effectiveHost} {
		parsed, err := parseDatabricksHTTPSURL(value)
		if err != nil || strings.Contains(value, "${{") || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.Contains(value, "#") {
			return errors.New("declared and effective engine.auth.databricks-host must be a literal HTTPS workspace origin without credentials, path, query, or fragment")
		}
		host = parsed
	}
	if strings.TrimSpace(base) == "" {
		return errors.New("engine.auth with provider=databricks requires engine.env.ANTHROPIC_BASE_URL")
	}
	if strings.Contains(base, "${{") || strings.ContainsAny(base, "`\\") {
		return errors.New("engine.env.ANTHROPIC_BASE_URL must be a literal URL without backticks or backslashes for Databricks OIDC")
	}
	target, err := parseDatabricksHTTPSURL(base)
	if err != nil || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" || strings.Contains(base, "#") ||
		!strings.EqualFold(host.Hostname(), target.Hostname()) || httpsPort(host) != httpsPort(target) {
		return errors.New("engine.env.ANTHROPIC_BASE_URL must have the same HTTPS origin as engine.auth.databricks-host and no query or fragment")
	}
	return nil
}

func parseDatabricksHTTPSURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("invalid HTTPS URL")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("invalid HTTPS port")
		}
	}
	return u, nil
}

func httpsPort(u *url.URL) string {
	if u.Port() == "" {
		return "443"
	}
	return u.Port()
}

func validateTargetAuthSchemes(data *WorkflowData) error {
	for _, provider := range []string{"openai", "anthropic"} {
		if target := extractAPITargetConfig(data, provider); target != nil && target.AuthScheme != "" {
			if err := validateAWFFeatureVersion(data, "sandbox.agent.targets."+provider+".auth-scheme", "static authentication schemes", string(constants.AWFDatabricksOIDCMinVersion)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Compiler) validateThreatDetectionOpenAIWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.SafeOutputs == nil || workflowData.SafeOutputs.ThreatDetection == nil ||
		workflowData.SafeOutputs.ThreatDetection.EngineDisabled {
		return nil
	}
	engineID := c.getThreatDetectionEngineID(workflowData)
	detectionData := buildExternalDetectorWorkflowData(workflowData, engineID)
	detectionData.Model = inheritedDetectionModel(workflowData, engineID)
	if workflowData.SafeOutputs.ThreatDetection.Model != "" {
		detectionData.Model = workflowData.SafeOutputs.ThreatDetection.Model
	}
	if err := validateOpenAIWIFEngineAuthAtPath(detectionData, "safe-outputs.threat-detection.engine"); err != nil {
		return err
	}
	return nil
}

func validateOpenAIWIFEngineAuthAtPath(workflowData *WorkflowData, engineConfigPath string) error {
	if workflowData == nil || workflowData.EngineConfig == nil {
		return nil
	}
	auth := resolveOpenAIWIFAuth(workflowData.EngineConfig)
	if auth == nil {
		return nil
	}

	var missing []string
	if auth.OpenAIIdentityProviderID == "" {
		missing = append(missing, "identity-provider-id")
	}
	if auth.ServiceAccountID == "" {
		missing = append(missing, "service-account-id")
	}
	if auth.Audience == "" {
		missing = append(missing, "audience")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s.auth with provider=openai requires the following fields: %s", engineConfigPath, strings.Join(missing, ", "))
	}
	if workflowData.EngineConfig.ID != "codex" {
		return fmt.Errorf("%s.id: auth.provider=openai requires codex", engineConfigPath)
	}
	if !isFirewallEnabled(workflowData) {
		return fmt.Errorf("%s.auth with provider=openai requires the firewall to be enabled", engineConfigPath)
	}
	if NewCodexEngine().ResolveLLMProvider(workflowData) != LLMProviderOpenAI {
		return fmt.Errorf("%s.auth with provider=openai requires the OpenAI inference provider", engineConfigPath)
	}
	if err := validateOpenAIWIFVersionSupport(workflowData, engineConfigPath); err != nil {
		return err
	}
	return nil
}

func validateOpenAIWIFVersionSupport(workflowData *WorkflowData, engineConfigPath string) error {
	return validateAWFFeatureVersion(workflowData, engineConfigPath+".auth", "OpenAI WIF", string(constants.AWFOpenAIWIFMinVersion))
}

func validateAWFFeatureVersion(workflowData *WorkflowData, configPath, feature, minVersion string) error {
	firewallConfig := getFirewallConfig(workflowData)
	configuredVersion := ""
	if firewallConfig != nil {
		configuredVersion = firewallConfig.Version
	}
	effectiveVersion := configuredVersion
	if effectiveVersion == "" {
		effectiveVersion = string(constants.DefaultFirewallVersion)
	}
	if !isFullSemanticVersion(effectiveVersion) || semverutil.Compare(effectiveVersion, minVersion) < 0 {
		return NewValidationError(
			configPath,
			effectiveVersion,
			fmt.Sprintf("%s requires AWF %s or newer", feature, minVersion),
			fmt.Sprintf("The effective AWF version is %s. Set sandbox.agent.version or network.firewall.version to %s or newer.", effectiveVersion, minVersion),
		)
	}

	if agentConfig := getAgentConfig(workflowData); agentConfig != nil {
		if image, ok := agentConfig.Images[awfImageRoleAPIProxy]; ok {
			imageTag, found := imageReferenceTag(image)
			if !found || !isFullSemanticVersion(imageTag) || semverutil.Compare(imageTag, minVersion) < 0 {
				return NewValidationError(
					"sandbox.agent.images.api-proxy",
					image,
					fmt.Sprintf("%s requires an API proxy image tagged %s or newer", feature, minVersion),
					fmt.Sprintf("The API proxy image tag %q does not establish support for %s. Use a digest-pinned image with a semantic version tag of %s or newer.", imageTag, feature, minVersion),
				)
			}
		}
	}
	for _, arg := range customAWFArgs(workflowData) {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--image-tag", "--image-registry", "--build-local", "--config":
			return fmt.Errorf("%s cannot be used with %s because it can override the validated API proxy image", name, feature)
		}
	}
	return nil
}

func isFullSemanticVersion(version string) bool {
	version = strings.TrimPrefix(version, "v")
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return false
			}
		}
	}
	return semverutil.IsValid(version)
}

func validateAzureWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return nil
	}
	auth := workflowData.EngineConfig.Auth
	if auth.Type != "github-oidc" || auth.Provider != "azure" {
		return nil
	}

	var missing []string
	if auth.AzureTenantID == "" {
		missing = append(missing, "azure-tenant-id")
	}
	if auth.AzureClientID == "" {
		missing = append(missing, "azure-client-id")
	}
	if len(missing) > 0 {
		return fmt.Errorf("engine.auth with provider=azure requires the following fields: %s", strings.Join(missing, ", "))
	}
	return nil
}

func validateOTLPWorkloadIdentity(workflowData *WorkflowData) error {
	workloadIdentity := getOTLPWorkloadIdentity(workflowData.ParsedFrontmatter, workflowData.RawFrontmatter)
	if workloadIdentity == nil {
		return nil
	}
	if !strings.EqualFold(strings.TrimSpace(workloadIdentity.Provider), "google") {
		return errors.New("observability.otlp.workload-identity.provider must be google. Example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: google\n      audience: my-audience")
	}
	if strings.TrimSpace(workloadIdentity.Audience) == "" {
		return errors.New("observability.otlp.workload-identity.audience is required. Example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: google\n      audience: my-audience")
	}
	if getOTLPGitHubAppTokenConfig(workflowData.RawFrontmatter) != nil {
		return errors.New("observability.otlp.workload-identity cannot be combined with GitHub App credentials; use one authentication method only. Example:\n\nobservability:\n  otlp:\n    workload-identity:\n      provider: google\n      audience: my-audience")
	}
	return nil
}
