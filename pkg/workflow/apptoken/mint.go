package apptoken

import (
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

const Action = "actions/create-github-app-token"
const PrivateKeyVersion = "v3.4.0"

var safeOutputsAppLog = logger.New("workflow:safe_outputs_app")

var WhitespaceReplacer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// ExtractExpression returns the inner text for values wrapped as
// `${{ ... }}` (for example, `${{ secrets.APP_ID }}` -> `secrets.APP_ID`).
// It returns false for literals and malformed/empty wrappers.
func ExtractExpression(value string) (string, bool) {
	if !conditions.IsExpression(value) {
		return "", false
	}
	return conditions.StripExpressionWrapper(value), true
}

// NonEmptyCheck renders a non-empty check node from wrapped
// expressions (`${{ secrets.KEY }}` -> `secrets.KEY != ”`) or literals
// (`plain-value` -> `'plain-value' != ”`).
func NonEmptyCheck(value string) conditions.ConditionNode {
	trimmed := strings.TrimSpace(value)
	if inner, ok := ExtractExpression(trimmed); ok {
		return conditions.BuildNotEquals(&conditions.ExpressionNode{Expression: inner}, conditions.BuildStringLiteral(""))
	}
	return conditions.BuildNotEquals(conditions.BuildStringLiteral(strings.TrimSpace(WhitespaceReplacer.Replace(trimmed))), conditions.BuildStringLiteral(""))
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
	MissingAppIDEnvVar      = "GH_AW_IGNORE_IF_MISSING_APP_ID"
	MissingPrivateKeyEnvVar = "GH_AW_IGNORE_IF_MISSING_PRIVATE_KEY"
)

type EnvAssignment struct {
	Name  string
	Value string
}

type MissingGuard struct {
	Condition      string
	EnvAssignments []EnvAssignment
}

// ContainsInvalidIfContextReference returns true when the inner expression body
// contains a jobs or secrets context token anywhere outside single-quoted string
// literals, including bracket notation such as secrets['TOKEN'].
func ContainsInvalidIfContextReference(inner string) bool {
	for i := 0; i < len(inner); {
		if inner[i] == '\'' {
			i = conditions.ConsumeSingleQuotedString(inner, i)
			continue
		}

		if !conditions.IsIdentifierStart(inner, i) {
			i++
			continue
		}

		start := i
		for i < len(inner) && conditions.IsIdentifierChar(inner[i]) {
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

// CombineExpressions accepts either wrapped `${{ ... }}` conditions or raw
// inner expression fragments and normalizes them into one wrapped if-expression.
func CombineExpressions(expressions ...string) string {
	var parts []string
	for _, expression := range expressions {
		trimmed := strings.TrimSpace(expression)
		if trimmed == "" {
			continue
		}
		if inner, ok := ExtractExpression(trimmed); ok {
			parts = append(parts, inner)
			continue
		}
		parts = append(parts, trimmed)
	}
	if len(parts) == 0 {
		return ""
	}
	return conditions.WrapExpression(strings.Join(parts, " && "))
}

func AppendEnv(steps []string, assignments []EnvAssignment) []string {
	if len(assignments) == 0 {
		return steps
	}
	steps = append(steps, "        env:\n")
	for _, assignment := range assignments {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", assignment.Name, assignment.Value))
	}
	return steps
}

// MissingCondition returns a GitHub Actions if-expression that requires
// all GitHub App credential inputs that can be checked in an if: condition to be non-empty.
// Values referencing the secrets or jobs contexts are routed through step-local env
// aliases so the guard can still check them through the supported env context.
func MissingCondition(app *githubapp.Config) MissingGuard {
	var checks []conditions.ConditionNode
	guard := MissingGuard{}
	for _, credential := range []struct {
		value   string
		envName string
	}{
		{value: app.AppID, envName: MissingAppIDEnvVar},
		{value: app.PrivateKey, envName: MissingPrivateKeyEnvVar},
	} {
		if app.WorkloadFederation && credential.envName == MissingPrivateKeyEnvVar {
			continue
		}
		trimmed := strings.TrimSpace(credential.value)
		if inner, ok := ExtractExpression(trimmed); ok {
			if ContainsInvalidIfContextReference(inner) {
				safeOutputsAppLog.Printf("Rewriting %q in ignore-if-missing condition through env.%s: context not valid in if: expressions", inner, credential.envName)
				guard.EnvAssignments = append(guard.EnvAssignments, EnvAssignment{
					Name:  credential.envName,
					Value: trimmed,
				})
				checks = append(checks, conditions.BuildNotEquals(&conditions.ExpressionNode{Expression: "env." + credential.envName}, conditions.BuildStringLiteral("")))
				continue
			}
		}
		checks = append(checks, NonEmptyCheck(credential.value))
	}
	if len(checks) == 0 {
		return guard
	}
	condition := checks[0]
	for i := 1; i < len(checks); i++ {
		condition = conditions.BuildAnd(condition, checks[i])
	}
	guard.Condition = conditions.WrapExpression(conditions.RenderCondition(condition))
	return guard
}

type Options struct {
	PRGate                      string
	Replay                      func(string) string
	Name, ID                    string
	FallbackRepoExpr            string // Short repository Name, not the owner/repo slug.
	OwnerSourceRepository       string
	Conditions                  []string
	OptionalOwner, OptionalMint bool
}

func PermissionFields(app *githubapp.Config, permissions *permission.Permissions) map[string]string {
	if permissions == nil {
		permissions = tokenperms.NewContentsRead()
	}
	permissionFields := TokenFields(permissions)
	for key, val := range app.Permissions {
		scope := tokenperms.ParseScope(key)
		if scope == "" {
			safeOutputsAppLog.Printf("Skipping unknown permission scope %q in github-app.permissions", key)
			continue
		}
		level := strings.ToLower(strings.TrimSpace(val))
		if scope == permission.PermissionRepositoryAdvisories && level == string(permission.PermissionNone) {
			// Omit the denied scope from the explicit token permission set, including
			// any inferred grant. The installation API does not accept "none".
			delete(permissionFields, "permission-repository-advisories")
			continue
		}
		tempPerms := tokenperms.NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{scope: permission.PermissionLevel(level)})
		maps.Copy(permissionFields, TokenFields(tempPerms))
	}
	if len(permissionFields) == 0 {
		permissionFields["permission-contents"] = "none"
	}
	return permissionFields
}

func appendGitHubAppTokenRepositoryInput(steps []string, app *githubapp.Config, fallbackRepoExpr string) []string {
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

func Render(app *githubapp.Config, permissions *permission.Permissions, opts Options, federatedPin func() string) []string {
	safeOutputsAppLog.Printf("Building GitHub App token mint step: owner=%s, repos=%d", app.Owner, len(app.Repositories))
	owner, steps := resolveGitHubAppOwner(app, opts)
	steps = append(steps, fmt.Sprintf("      - name: %s\n", opts.Name))
	condition := strings.Join(opts.Conditions, " && ")
	if len(opts.Conditions) > 1 {
		condition = CombineExpressions(opts.Conditions...)
	}
	// Preserve the existing field order for optional review and projector steps.
	if opts.OptionalMint && opts.Replay == nil && condition != "" {
		if app.ShouldIgnoreMissingKey() {
			condition = "(" + conditions.StripExpressionWrapper(condition) + ")"
		} else {
			steps = append(steps, fmt.Sprintf("        if: %s\n", condition))
			condition = ""
		}
	}
	if opts.OptionalMint && opts.OptionalOwner {
		steps = append(steps, "        continue-on-error: true\n")
	}
	if (opts.PRGate != "" || opts.Replay != nil) && !app.ShouldIgnoreMissingKey() {
		steps = append(steps, "        if: "+opts.checkoutCondition(condition)+"\n")
		condition = ""
	}
	steps = append(steps, fmt.Sprintf("        id: %s\n", opts.ID))
	if opts.OptionalMint && !opts.OptionalOwner {
		steps = append(steps, "        continue-on-error: true\n")
	}
	if app.ShouldIgnoreMissingKey() {
		guard := MissingCondition(app)
		steps = AppendEnv(steps, guard.EnvAssignments)
		if condition == "" {
			condition = guard.Condition
		} else if guard.Condition != "" {
			condition = CombineExpressions(condition, "("+conditions.StripExpressionWrapper(guard.Condition)+")")
		}
		condition = opts.checkoutCondition(condition)
	}
	if condition != "" {
		steps = append(steps, fmt.Sprintf("        if: %s\n", condition))
	}
	steps = AppendInputs(steps, app, owner, opts.FallbackRepoExpr, federatedPin)

	permissionFields := PermissionFields(app, permissions)
	keys := sliceutil.SortedKeys(permissionFields)

	for _, key := range keys {
		steps = append(steps, fmt.Sprintf("          %s: %s\n", key, permissionFields[key]))
	}

	return steps
}

// TokenFields converts job permission.Permissions to permission-* action inputs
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
func TokenFields(permissions *permission.Permissions) map[string]string {
	fields := make(map[string]string)

	// Map GitHub Actions permissions to GitHub App permissions
	// See: https://github.com/actions/create-github-app-token#permissions

	// GitHub Actions permissions that also exist in GitHub App
	if level, ok := permissions.Get(permission.PermissionActions); ok {
		fields["permission-actions"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionChecks); ok {
		fields["permission-checks"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionContents); ok {
		fields["permission-contents"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionDeployments); ok {
		fields["permission-deployments"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionIssues); ok {
		fields["permission-issues"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionPackages); ok {
		fields["permission-packages"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionPages); ok {
		fields["permission-pages"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionPullRequests); ok {
		fields["permission-pull-requests"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionSecurityEvents); ok {
		fields["permission-security-events"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionStatuses); ok {
		fields["permission-statuses"] = string(level)
	}
	if level, ok := permissions.Get(permission.PermissionVulnerabilityAlerts); ok {
		fields["permission-vulnerability-alerts"] = string(level)
	}
	// "permission-discussions" is a declared input in actions/create-github-app-token v3+.
	// Crucially, when ANY permission-* input is specified the action scopes the token to ONLY those
	// permissions (returning undefined → inherit-all only when zero permission-* inputs are present).
	// Since the compiler always emits other permission-* fields, omitting permission-discussions causes
	// the minted token to lack discussions access even when the GitHub App installation has that permission.
	if level, ok := permissions.Get(permission.PermissionDiscussions); ok {
		fields["permission-discussions"] = string(level)
	}

	// GitHub App-only permissions (not available in GitHub Actions GITHUB_TOKEN).
	// Use GetExplicit() so that shorthand permissions like "read-all" do not accidentally
	// expand into broad GitHub App-only grants that the user never declared.
	// Repository-level
	if level, ok := permissions.GetExplicit(permission.PermissionAdministration); ok {
		fields["permission-administration"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionEnvironments); ok {
		fields["permission-environments"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionGitSigning); ok {
		fields["permission-git-signing"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionWorkflows); ok {
		fields["permission-workflows"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionRepositoryHooks); ok {
		fields["permission-repository-hooks"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionSingleFile); ok {
		fields["permission-single-file"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionCodespaces); ok {
		fields["permission-codespaces"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionRepositoryCustomProperties); ok {
		fields["permission-repository-custom-properties"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionSecretScanningAlerts); ok && level != permission.PermissionNone {
		fields["permission-secret-scanning-alerts"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionRepositoryAdvisories); ok && level != permission.PermissionNone {
		// The pinned action reads every INPUT_PERMISSION-* environment variable,
		// including inputs not yet declared in its action.yml.
		fields["permission-repository-advisories"] = string(level)
	}
	// Organization-level
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationProj); ok {
		fields["permission-organization-projects"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionMembers); ok {
		fields["permission-members"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationAdministration); ok {
		fields["permission-organization-administration"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionTeamDiscussions); ok {
		fields["permission-team-discussions"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationHooks); ok {
		fields["permission-organization-hooks"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationMembers); ok {
		fields["permission-organization-members"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationPackages); ok {
		fields["permission-organization-packages"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationSelfHostedRunners); ok {
		fields["permission-organization-self-hosted-runners"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationCustomOrgRoles); ok {
		fields["permission-organization-custom-org-roles"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationCustomProperties); ok {
		fields["permission-organization-custom-properties"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationCustomRepositoryRoles); ok {
		fields["permission-organization-custom-repository-roles"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationAnnouncementBanners); ok {
		fields["permission-organization-announcement-banners"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationEvents); ok {
		fields["permission-organization-events"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationPlan); ok {
		fields["permission-organization-plan"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationUserBlocking); ok {
		fields["permission-organization-user-blocking"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationPersonalAccessTokenReqs); ok {
		fields["permission-organization-personal-access-token-requests"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationPersonalAccessTokens); ok {
		fields["permission-organization-personal-access-tokens"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationCopilot); ok {
		fields["permission-organization-copilot"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionOrganizationCodespaces); ok {
		fields["permission-organization-codespaces"] = string(level)
	}
	// User-level
	if level, ok := permissions.GetExplicit(permission.PermissionEmailAddresses); ok {
		fields["permission-email-addresses"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionCodespacesLifecycleAdmin); ok {
		fields["permission-codespaces-lifecycle-admin"] = string(level)
	}
	if level, ok := permissions.GetExplicit(permission.PermissionCodespacesMetadata); ok {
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
var PrivateKeyPin, PrivateKeyPinErr = actionpins.ResolveActionPin(Action, PrivateKeyVersion, &actionpins.PinContext{StrictMode: true, EnforcePinned: true})

func AppendInputs(steps []string, app *githubapp.Config, owner, fallbackRepoExpr string, federatedPin func() string) []string {
	pin := PrivateKeyPin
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

var githubAppOwnerDerivationLog = logger.New("workflow:github_app_owner_derivation")

// includeRepository also exposes the short repository name for callers that
// scope a token to a captured repository rather than the triggering repository.
func ScopeResolutionSteps(opts Options, includeRepository, stripWikiSuffix bool) (string, []string) {
	repositoryExpr, stepName, stepID := opts.OwnerSourceRepository, opts.Name, opts.ID
	if owner, ok := LiteralOwner(repositoryExpr); ok && !includeRepository {
		githubAppOwnerDerivationLog.Printf("Resolved GitHub App owner %q from literal repository %q", owner, repositoryExpr)
		return owner, nil
	}
	if strings.TrimSpace(repositoryExpr) == "" {
		githubAppOwnerDerivationLog.Print("No repository expression provided for GitHub App owner derivation; using github.repository_owner")
		return "${{ github.repository_owner }}", nil
	}

	ownerStepID := stepID + "-owner"
	ownerStepName := strings.Replace(stepName, "Generate GitHub App token", "Derive GitHub App owner", 1)
	if ownerStepName == stepName {
		ownerStepName = "Derive GitHub App owner"
	}

	var steps []string
	steps = append(steps, fmt.Sprintf("      - name: %s\n", ownerStepName))
	if opts.OptionalOwner {
		steps = append(steps, "        continue-on-error: true\n")
	}
	if gate := opts.checkoutCondition(""); gate != "" {
		steps = append(steps, "        if: "+gate+"\n")
	}
	steps = append(steps, fmt.Sprintf("        id: %s\n", ownerStepID))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_TARGET_REPOSITORY: %s\n", WhitespaceReplacer.Replace(repositoryExpr)))
	steps = append(steps, "        shell: bash\n")
	steps = append(steps, "        run: |\n")
	steps = append(steps, "          set -euo pipefail\n")
	steps = append(steps, "          echo \"[gh-aw] Deriving GitHub App owner from GH_AW_TARGET_REPOSITORY\"\n")
	if stripWikiSuffix {
		steps = append(steps, "          repo=\"${GH_AW_TARGET_REPOSITORY%.wiki}\"\n")
	} else {
		steps = append(steps, "          repo=\"$GH_AW_TARGET_REPOSITORY\"\n")
	}
	steps = append(steps, "          echo \"[gh-aw] Normalized repository candidate: $repo\"\n")
	steps = append(steps, "          owner=\"${repo%%/*}\"\n")
	steps = append(steps, "          if [[ -z \"$repo\" || -z \"$owner\" || \"$owner\" == \"$repo\" ]]; then\n")
	steps = append(steps, "            echo \"[gh-aw] Unable to derive GitHub App owner from repository: $GH_AW_TARGET_REPOSITORY\" >&2\n")
	steps = append(steps, "            exit 1\n")
	steps = append(steps, "          fi\n")
	steps = append(steps, "          echo \"[gh-aw] Derived GitHub App owner: $owner\"\n")
	steps = append(steps, "          echo \"owner=$owner\" >> \"$GITHUB_OUTPUT\"\n")
	if includeRepository {
		steps = append(steps, "          echo \"repository=${repo#*/}\" >> \"$GITHUB_OUTPUT\"\n")
	}

	return "${{ steps." + ownerStepID + ".outputs.owner }}", steps
}

func resolveGitHubAppOwner(app *githubapp.Config, opts Options) (string, []string) {
	if app != nil && strings.TrimSpace(app.Owner) != "" {
		return app.Owner, nil
	}
	return ScopeResolutionSteps(opts, false, true)
}

func LiteralOwner(repository string) (string, bool) {
	repository = strings.TrimSpace(repository)
	if repository == "" {
		return "", false
	}

	parts := strings.SplitN(repository, "/", 2)
	if len(parts) != 2 {
		return "", false
	}

	owner := strings.TrimSpace(parts[0])
	if owner == "" || strings.Contains(owner, "${{") {
		return "", false
	}
	return owner, true
}

func (opts Options) checkoutCondition(guard string) string {
	if opts.Replay != nil {
		return opts.Replay(guard)
	}
	if opts.PRGate == "" {
		return guard
	}
	if guard == "" {
		return opts.PRGate
	}
	return CombineExpressions("("+opts.PRGate+")", "("+conditions.StripExpressionWrapper(guard)+")")
}
