package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsAppLog = logger.New("workflow:safe_outputs_app")

var githubExpressionWhitespaceReplacer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// ========================================
// GitHub App Configuration
// ========================================

type GitHubAppConfig = model.GitHubAppConfig

// ========================================
// App Configuration Parsing
// ========================================

// extractWrappedGitHubExpression returns the inner text for values wrapped as
// `${{ ... }}` (for example, `${{ secrets.APP_ID }}` -> `secrets.APP_ID`).
// It returns false for literals and malformed/empty wrappers.
func extractWrappedGitHubExpression(value string) (string, bool) {
	if !conditions.IsExpression(value) {
		return "", false
	}
	return conditions.StripExpressionWrapper(value), true
}

// buildGitHubExpressionNonEmptyCheck renders a non-empty check node from wrapped
// expressions (`${{ secrets.KEY }}` -> `secrets.KEY != ”`) or literals
// (`plain-value` -> `'plain-value' != ”`).
func buildGitHubExpressionNonEmptyCheck(value string) conditions.ConditionNode {
	trimmed := strings.TrimSpace(value)
	if inner, ok := extractWrappedGitHubExpression(trimmed); ok {
		return BuildNotEquals(&conditions.ExpressionNode{Expression: inner}, BuildStringLiteral(""))
	}
	return BuildNotEquals(BuildStringLiteral(strings.TrimSpace(githubExpressionWhitespaceReplacer.Replace(trimmed))), BuildStringLiteral(""))
}

// ifInvalidContextNames lists the GitHub Actions expression contexts that are not
// available in step-level 'if:' conditions. GitHub Actions allows matrix in this
// position, but still rejects secrets and jobs references.
// See: https://docs.github.com/en/actions/writing-workflows/choosing-what-your-workflow-does/evaluate-expressions-in-workflows-and-actions#contexts
var ifInvalidContextNames = map[string]struct{}{
	"jobs":    {},
	"secrets": {},
}

const (
	ignoreIfMissingAppIDEnvVar      = "GH_AW_IGNORE_IF_MISSING_APP_ID"
	ignoreIfMissingPrivateKeyEnvVar = "GH_AW_IGNORE_IF_MISSING_PRIVATE_KEY"
)

type stepEnvAssignment struct {
	Name  string
	Value string
}

type ignoreIfMissingGuard struct {
	Condition      string
	EnvAssignments []stepEnvAssignment
}

// isGitHubExpressionIdentifierChar reports whether a byte can appear in a GitHub
// Actions expression identifier token (ASCII letter, digit, or underscore).
func isGitHubExpressionIdentifierChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_'
}

// isGitHubExpressionIdentifierStart reports whether inner[i] begins an identifier
// token rather than landing in the middle of one.
func isGitHubExpressionIdentifierStart(inner string, i int) bool {
	if i >= len(inner) {
		return false
	}
	return isGitHubExpressionIdentifierChar(inner[i]) && (i == 0 || !isGitHubExpressionIdentifierChar(inner[i-1]))
}

// consumeSingleQuotedGitHubExpressionString skips over a single-quoted GitHub
// expression string literal, honoring doubled single quotes as escapes. It returns
// the first byte position after the closing quote, or len(inner) if unterminated.
func consumeSingleQuotedGitHubExpressionString(inner string, start int) int {
	i := start + 1
	for i < len(inner) {
		if inner[i] != '\'' {
			i++
			continue
		}
		if i+1 < len(inner) && inner[i+1] == '\'' {
			i += 2
			continue
		}
		return i + 1
	}
	return i
}

// containsInvalidIfContextReference returns true when the inner expression body
// contains a jobs or secrets context token anywhere outside single-quoted string
// literals, including bracket notation such as secrets['TOKEN'].
func containsInvalidIfContextReference(inner string) bool {
	for i := 0; i < len(inner); {
		if inner[i] == '\'' {
			i = consumeSingleQuotedGitHubExpressionString(inner, i)
			continue
		}

		if !isGitHubExpressionIdentifierStart(inner, i) {
			i++
			continue
		}

		start := i
		for i < len(inner) && isGitHubExpressionIdentifierChar(inner[i]) {
			i++
		}
		name := inner[start:i]
		if _, ok := ifInvalidContextNames[name]; !ok {
			continue
		}

		j := i
		for j < len(inner) && (inner[j] == ' ' || inner[j] == '\t' || inner[j] == '\n' || inner[j] == '\r') {
			j++
		}
		if j < len(inner) && (inner[j] == '.' || inner[j] == '[') {
			return true
		}
	}
	return false
}

// combineGitHubIfExpressions accepts either wrapped `${{ ... }}` conditions or raw
// inner expression fragments and normalizes them into one wrapped if-expression.
func combineGitHubIfExpressions(expressions ...string) string {
	var parts []string
	for _, expression := range expressions {
		trimmed := strings.TrimSpace(expression)
		if trimmed == "" {
			continue
		}
		if inner, ok := extractWrappedGitHubExpression(trimmed); ok {
			parts = append(parts, inner)
			continue
		}
		parts = append(parts, trimmed)
	}
	if len(parts) == 0 {
		return ""
	}
	return wrapGitHubExpression(strings.Join(parts, " && "))
}

func appendStepEnvAssignments(steps []string, assignments []stepEnvAssignment) []string {
	if len(assignments) == 0 {
		return steps
	}
	steps = append(steps, "        env:\n")
	for _, assignment := range assignments {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", assignment.Name, assignment.Value))
	}
	return steps
}

// buildIgnoreIfMissingCondition returns a GitHub Actions if-expression that requires
// all GitHub App credential inputs that can be checked in an if: condition to be non-empty.
// Values referencing the secrets or jobs contexts are routed through step-local env
// aliases so the guard can still check them through the supported env context.
func buildIgnoreIfMissingCondition(app *GitHubAppConfig) ignoreIfMissingGuard {
	var checks []conditions.ConditionNode
	guard := ignoreIfMissingGuard{}
	for _, credential := range []struct {
		value   string
		envName string
	}{
		{value: app.AppID, envName: ignoreIfMissingAppIDEnvVar},
		{value: app.PrivateKey, envName: ignoreIfMissingPrivateKeyEnvVar},
	} {
		if app.WorkloadFederation && credential.envName == ignoreIfMissingPrivateKeyEnvVar {
			continue
		}
		trimmed := strings.TrimSpace(credential.value)
		if inner, ok := extractWrappedGitHubExpression(trimmed); ok {
			if containsInvalidIfContextReference(inner) {
				safeOutputsAppLog.Printf("Rewriting %q in ignore-if-missing condition through env.%s: context not valid in if: expressions", inner, credential.envName)
				guard.EnvAssignments = append(guard.EnvAssignments, stepEnvAssignment{
					Name:  credential.envName,
					Value: trimmed,
				})
				checks = append(checks, BuildNotEquals(&conditions.ExpressionNode{Expression: "env." + credential.envName}, BuildStringLiteral("")))
				continue
			}
		}
		checks = append(checks, buildGitHubExpressionNonEmptyCheck(credential.value))
	}
	if len(checks) == 0 {
		return guard
	}
	condition := checks[0]
	for i := 1; i < len(checks); i++ {
		condition = BuildAnd(condition, checks[i])
	}
	guard.Condition = wrapGitHubExpression(RenderCondition(condition))
	return guard
}

// ========================================
// App Configuration Merging
// ========================================

// mergeAppFromIncludedConfigs merges app configuration from included safe-outputs configurations
// If the top-level workflow has an app configured, it takes precedence
// Otherwise, the first app configuration found in included configs is used
func (c *Compiler) mergeAppFromIncludedConfigs(topSafeOutputs *SafeOutputsConfig, includedConfigs []string) (*GitHubAppConfig, error) {
	safeOutputsAppLog.Printf("Merging app configuration: included_configs=%d", len(includedConfigs))
	// If top-level workflow already has app configured, use it (no merge needed)
	if topSafeOutputs != nil && topSafeOutputs.GitHubApp != nil {
		safeOutputsAppLog.Print("Using top-level app configuration")
		return topSafeOutputs.GitHubApp, nil
	}

	// Otherwise, find the first app configuration in included configs
	for _, configJSON := range includedConfigs {
		if configJSON == "" || configJSON == "{}" {
			continue
		}

		// Parse the safe-outputs configuration
		var safeOutputsConfig map[string]any
		if err := json.Unmarshal([]byte(configJSON), &safeOutputsConfig); err != nil {
			continue // Skip invalid JSON
		}

		// Extract app from the safe-outputs.github-app field
		if appData, exists := safeOutputsConfig["github-app"]; exists {
			if appMap, ok := appData.(map[string]any); ok {
				appConfig := safeoutputs.ParseAppConfig(appMap)

				// Return first valid app configuration found
				if appConfig.HasRequiredCredentials() {
					safeOutputsAppLog.Print("Found valid app configuration in included config")
					return appConfig, nil
				}
			}
		}
	}

	safeOutputsAppLog.Print("No app configuration found in included configs")
	return nil, nil
}

// ========================================
// GitHub App Token Steps Generation
// ========================================

type appTokenMintOptions struct {
	prGate                      string
	replay                      replayGate
	name, id                    string
	fallbackRepoExpr            string // Short repository name, not the owner/repo slug.
	ownerSourceRepository       string
	conditions                  []string
	optionalOwner, optionalMint bool
}

func (opts appTokenMintOptions) checkoutCondition(guard string) string {
	if opts.prGate == "" {
		return opts.replay.condition(guard)
	}
	if guard == "" {
		return opts.prGate
	}
	return combineGitHubIfExpressions("("+opts.prGate+")", "("+conditions.StripExpressionWrapper(guard)+")")
}

func (c *compilation) buildGitHubAppTokenMintStepForRepository(jobName string, app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string) []string {
	return c.buildGitHubAppTokenMintStepForJob(jobName, app, permissions, fallbackRepoExpr, ownerSourceRepository, "Generate GitHub App token", "safe-outputs-app-token")
}

func appTokenPermissionFields(app *GitHubAppConfig, permissions *Permissions) map[string]string {
	if permissions == nil {
		permissions = tokenperms.NewContentsRead()
	}
	permissionFields := convertPermissionsToAppTokenFields(permissions)
	for key, val := range app.Permissions {
		scope := tokenperms.ParseScope(key)
		if scope == "" {
			safeOutputsAppLog.Printf("Skipping unknown permission scope %q in github-app.permissions", key)
			continue
		}
		level := strings.ToLower(strings.TrimSpace(val))
		if scope == PermissionRepositoryAdvisories && level == string(PermissionNone) {
			// Omit the denied scope from the explicit token permission set, including
			// any inferred grant. The installation API does not accept "none".
			delete(permissionFields, "permission-repository-advisories")
			continue
		}
		tempPerms := tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{scope: PermissionLevel(level)})
		maps.Copy(permissionFields, convertPermissionsToAppTokenFields(tempPerms))
	}
	if len(permissionFields) == 0 {
		permissionFields["permission-contents"] = "none"
	}
	return permissionFields
}

func appendGitHubAppTokenRepositoryInput(steps []string, app *GitHubAppConfig, fallbackRepoExpr string) []string {
	if len(app.Repositories) == 1 {
		for _, repository := range app.Repositories {
			if repository == "*" {
				safeOutputsAppLog.Print("Using org-wide GitHub App token (repositories: *)")
			} else {
				steps = append(steps, fmt.Sprintf("          repositories: %s\n", repository))
			}
		}
	} else if len(app.Repositories) > 1 {
		steps = append(steps, "          repositories: |-\n")
		for _, repository := range app.Repositories {
			steps = append(steps, fmt.Sprintf("            %s\n", repository))
		}
	} else {
		repoExpr := fallbackRepoExpr
		if repoExpr == "" {
			repoExpr = "${{ github.event.repository.name }}"
		}
		steps = append(steps, fmt.Sprintf("          repositories: %s\n", repoExpr))
	}
	return steps
}

func (c *compilerInputs) buildGitHubAppTokenMintStepWithMeta(app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string, stepName string, stepID string, stepConditions ...string) []string {
	return c.renderAppTokenMint(app, permissions, appTokenMintOptions{
		name: stepName, id: stepID, fallbackRepoExpr: fallbackRepoExpr, ownerSourceRepository: ownerSourceRepository, conditions: stepConditions,
	})
}

func (c *compilerInputs) renderAppTokenMint(app *GitHubAppConfig, permissions *Permissions, opts appTokenMintOptions) []string {
	return renderAppTokenMint(app, permissions, opts, c.federatedAppTokenPin)
}

func renderAppTokenMint(app *GitHubAppConfig, permissions *Permissions, opts appTokenMintOptions, federatedPin func() string) []string {
	safeOutputsAppLog.Printf("Building GitHub App token mint step: owner=%s, repos=%d", app.Owner, len(app.Repositories))
	owner, steps := resolveGitHubAppOwner(app, opts)
	steps = append(steps, fmt.Sprintf("      - name: %s\n", opts.name))
	condition := strings.Join(opts.conditions, " && ")
	if len(opts.conditions) > 1 {
		condition = combineGitHubIfExpressions(opts.conditions...)
	}
	// Preserve the existing field order for optional review and projector steps.
	if opts.optionalMint && opts.replay == "" && condition != "" {
		if app.ShouldIgnoreMissingKey() {
			condition = "(" + conditions.StripExpressionWrapper(condition) + ")"
		} else {
			steps = append(steps, fmt.Sprintf("        if: %s\n", condition))
			condition = ""
		}
	}
	if opts.optionalMint && opts.optionalOwner {
		steps = append(steps, "        continue-on-error: true\n")
	}
	if (opts.prGate != "" || opts.replay != "") && !app.ShouldIgnoreMissingKey() {
		steps = append(steps, "        if: "+opts.checkoutCondition(condition)+"\n")
		condition = ""
	}
	steps = append(steps, fmt.Sprintf("        id: %s\n", opts.id))
	if opts.optionalMint && !opts.optionalOwner {
		steps = append(steps, "        continue-on-error: true\n")
	}
	if app.ShouldIgnoreMissingKey() {
		guard := buildIgnoreIfMissingCondition(app)
		steps = appendStepEnvAssignments(steps, guard.EnvAssignments)
		if condition == "" {
			condition = guard.Condition
		} else if guard.Condition != "" {
			condition = combineGitHubIfExpressions(condition, "("+conditions.StripExpressionWrapper(guard.Condition)+")")
		}
		condition = opts.checkoutCondition(condition)
	}
	if condition != "" {
		steps = append(steps, fmt.Sprintf("        if: %s\n", condition))
	}
	steps = appendAppTokenInputs(steps, app, owner, opts.fallbackRepoExpr, federatedPin)

	permissionFields := appTokenPermissionFields(app, permissions)
	keys := sliceutil.SortedKeys(permissionFields)

	for _, key := range keys {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", key, permissionFields[key]))
	}

	return steps
}

// convertPermissionsToAppTokenFields converts job Permissions to permission-* action inputs
// This follows GitHub's recommendation for explicit permission control
// Note: This maps all permissions (both GitHub Actions and GitHub App-only) to their
// corresponding permission-* fields in actions/create-github-app-token.
// Some GitHub Actions permissions (like 'models', 'id-token', 'attestations', 'copilot-requests')
// don't have corresponding GitHub App permissions and are skipped.
//
// For GitHub Actions permissions (actions, checks, contents, …) we use Get() so that shorthand
// permissions like "read-all" are correctly expanded.
// For GitHub App-only permissions (administration, members, organization-secrets, …) we use
// GetExplicit() so that only scopes the user actually declared are forwarded — a "read-all"
// shorthand must never accidentally grant broad GitHub App-only permissions.
func convertPermissionsToAppTokenFields(permissions *Permissions) map[string]string {
	fields := make(map[string]string)

	// Map GitHub Actions permissions to GitHub App permissions
	// See: https://github.com/actions/create-github-app-token#permissions

	// GitHub Actions permissions that also exist in GitHub App
	if level, ok := permissions.Get(PermissionActions); ok {
		fields["permission-actions"] = string(level)
	}
	if level, ok := permissions.Get(PermissionChecks); ok {
		fields["permission-checks"] = string(level)
	}
	if level, ok := permissions.Get(PermissionContents); ok {
		fields["permission-contents"] = string(level)
	}
	if level, ok := permissions.Get(PermissionDeployments); ok {
		fields["permission-deployments"] = string(level)
	}
	if level, ok := permissions.Get(PermissionIssues); ok {
		fields["permission-issues"] = string(level)
	}
	if level, ok := permissions.Get(PermissionPackages); ok {
		fields["permission-packages"] = string(level)
	}
	if level, ok := permissions.Get(PermissionPages); ok {
		fields["permission-pages"] = string(level)
	}
	if level, ok := permissions.Get(PermissionPullRequests); ok {
		fields["permission-pull-requests"] = string(level)
	}
	if level, ok := permissions.Get(PermissionSecurityEvents); ok {
		fields["permission-security-events"] = string(level)
	}
	if level, ok := permissions.Get(PermissionStatuses); ok {
		fields["permission-statuses"] = string(level)
	}
	if level, ok := permissions.Get(PermissionVulnerabilityAlerts); ok {
		fields["permission-vulnerability-alerts"] = string(level)
	}
	// "permission-discussions" is a declared input in actions/create-github-app-token v3+.
	// Crucially, when ANY permission-* input is specified the action scopes the token to ONLY those
	// permissions (returning undefined → inherit-all only when zero permission-* inputs are present).
	// Since the compiler always emits other permission-* fields, omitting permission-discussions causes
	// the minted token to lack discussions access even when the GitHub App installation has that permission.
	if level, ok := permissions.Get(PermissionDiscussions); ok {
		fields["permission-discussions"] = string(level)
	}

	// GitHub App-only permissions (not available in GitHub Actions GITHUB_TOKEN).
	// Use GetExplicit() so that shorthand permissions like "read-all" do not accidentally
	// expand into broad GitHub App-only grants that the user never declared.
	// Repository-level
	if level, ok := permissions.GetExplicit(PermissionAdministration); ok {
		fields["permission-administration"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionEnvironments); ok {
		fields["permission-environments"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionGitSigning); ok {
		fields["permission-git-signing"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionWorkflows); ok {
		fields["permission-workflows"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionRepositoryHooks); ok {
		fields["permission-repository-hooks"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionSingleFile); ok {
		fields["permission-single-file"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionCodespaces); ok {
		fields["permission-codespaces"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionRepositoryCustomProperties); ok {
		fields["permission-repository-custom-properties"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionSecretScanningAlerts); ok && level != PermissionNone {
		fields["permission-secret-scanning-alerts"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionRepositoryAdvisories); ok && level != PermissionNone {
		// The pinned action reads every INPUT_PERMISSION-* environment variable,
		// including inputs not yet declared in its action.yml.
		fields["permission-repository-advisories"] = string(level)
	}
	// Organization-level
	if level, ok := permissions.GetExplicit(PermissionOrganizationProj); ok {
		fields["permission-organization-projects"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionMembers); ok {
		fields["permission-members"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationAdministration); ok {
		fields["permission-organization-administration"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionTeamDiscussions); ok {
		fields["permission-team-discussions"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationHooks); ok {
		fields["permission-organization-hooks"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationMembers); ok {
		fields["permission-organization-members"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationPackages); ok {
		fields["permission-organization-packages"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationSelfHostedRunners); ok {
		fields["permission-organization-self-hosted-runners"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationCustomOrgRoles); ok {
		fields["permission-organization-custom-org-roles"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationCustomProperties); ok {
		fields["permission-organization-custom-properties"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationCustomRepositoryRoles); ok {
		fields["permission-organization-custom-repository-roles"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationAnnouncementBanners); ok {
		fields["permission-organization-announcement-banners"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationEvents); ok {
		fields["permission-organization-events"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationPlan); ok {
		fields["permission-organization-plan"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationUserBlocking); ok {
		fields["permission-organization-user-blocking"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationPersonalAccessTokenReqs); ok {
		fields["permission-organization-personal-access-token-requests"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationPersonalAccessTokens); ok {
		fields["permission-organization-personal-access-tokens"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationCopilot); ok {
		fields["permission-organization-copilot"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionOrganizationCodespaces); ok {
		fields["permission-organization-codespaces"] = string(level)
	}
	// User-level
	if level, ok := permissions.GetExplicit(PermissionEmailAddresses); ok {
		fields["permission-email-addresses"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionCodespacesLifecycleAdmin); ok {
		fields["permission-codespaces-lifecycle-admin"] = string(level)
	}
	if level, ok := permissions.GetExplicit(PermissionCodespacesMetadata); ok {
		fields["permission-codespaces-metadata"] = string(level)
	}

	// Note: The following GitHub Actions permissions do NOT have GitHub App equivalents
	// and are therefore not mapped to permission-* fields:
	// - models: no GitHub App permission for AI model access
	// - id-token: not applicable to GitHub Apps (OIDC-specific)
	// - attestations: no GitHub App permission for this
	// - copilot-requests: GitHub Actions-specific Copilot authentication token
	// - metadata: GitHub App metadata permission is automatically included (read-only)

	return fields
}

// ========================================
// Activation Token Steps Generation
// ========================================

// v3.5+ falls back to OIDC when a configured key secret resolves empty.
// Keep key-based mints fail-closed even in jobs with other OIDC consumers.
var privateKeyAppTokenPin, privateKeyAppTokenPinErr = actionpins.ResolveActionPin(appTokenAction, privateKeyAppTokenVersion, &actionpins.PinContext{StrictMode: true, EnforcePinned: true})

// federatedAppTokenPin stays fixed for a build. wireCreateTokenJobs recognizes these
// mints by reference, and a cache update between jobs must not hide one from its checks.
func (c *compilerInputs) federatedAppTokenPin() string {
	if c.federatedMintPin == "" {
		c.federatedMintPin = c.getActionPin(appTokenAction)
	}
	return c.federatedMintPin
}

func (c *compilerInputs) appendAppTokenInputs(steps []string, app *GitHubAppConfig, owner, fallbackRepoExpr string) []string {
	return appendAppTokenInputs(steps, app, owner, fallbackRepoExpr, c.federatedAppTokenPin)
}

func appendAppTokenInputs(steps []string, app *GitHubAppConfig, owner, fallbackRepoExpr string, federatedPin func() string) []string {
	pin := privateKeyAppTokenPin
	if app.WorkloadFederation {
		pin = federatedPin()
	}
	steps = append(steps, fmt.Sprintf("        uses: %s\n", pin))
	steps = append(steps, "        with:\n")
	steps = append(steps, fmt.Sprintf("          client-id: %s\n", app.AppID))
	if !app.WorkloadFederation {
		steps = append(steps, fmt.Sprintf("          private-key: %s\n", app.PrivateKey))
	}
	steps = append(steps, "          skip-token-revoke: false\n")
	if owner == "" {
		owner = "${{ github.repository_owner }}"
	}
	steps = append(steps, fmt.Sprintf("          owner: %s\n", owner))
	steps = appendGitHubAppTokenRepositoryInput(steps, app, fallbackRepoExpr)
	return append(steps, "          github-api-url: ${{ github.api_url }}\n")
}

// buildActivationAppTokenMintStep generates the step to mint a GitHub App installation access token
// for use in the pre-activation (reaction) and activation (status comment) jobs.
func (c *compilerInputs) buildActivationAppTokenMintStep(app *GitHubAppConfig, permissions *Permissions) []string {
	safeOutputsAppLog.Printf("Building activation GitHub App token mint step: owner=%s", app.Owner)
	var steps []string

	steps = append(steps, "      - name: Generate GitHub App token for activation\n")
	steps = append(steps, "        id: activation-app-token\n")
	if app.ShouldIgnoreMissingKey() {
		guard := buildIgnoreIfMissingCondition(app)
		steps = appendStepEnvAssignments(steps, guard.EnvAssignments)
		if guard.Condition != "" {
			steps = append(steps, fmt.Sprintf("        if: %s\n", guard.Condition))
		}
	}
	steps = c.appendAppTokenInputs(steps, app, app.Owner, "")

	// Add permission-* fields automatically computed from job permissions
	if permissions != nil {
		permissionFields := convertPermissionsToAppTokenFields(permissions)

		keys := sliceutil.SortedKeys(permissionFields)

		for _, key := range keys {
			steps = append(steps, fmt.Sprintf("          %s: %s\n", key, permissionFields[key]))
		}
	}

	return steps
}
