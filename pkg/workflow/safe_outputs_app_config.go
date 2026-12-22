package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsAppLog = logger.New("workflow:safe_outputs_app")

// ========================================
// GitHub App Configuration
// ========================================

type GitHubAppConfig = model.GitHubAppConfig

// ========================================
// App Configuration Merging
// ========================================

// mergeAppFromIncludedConfigs merges app configuration from included safe-outputs configurations
// If the top-level workflow has an app configured, it takes precedence
// Otherwise, the first app configuration found in included configs is used
func (c *resolver) mergeAppFromIncludedConfigs(topSafeOutputs *SafeOutputsConfig, includedConfigs []string) (*GitHubAppConfig, error) {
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

func (c *compilation) buildGitHubAppTokenMintStepForRepository(appTokens *appTokenOrigins, jobName string, app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string) []string {
	return c.buildGitHubAppTokenMintStepForJob(appTokens, jobName, app, permissions, fallbackRepoExpr, ownerSourceRepository, "Generate GitHub App token", "safe-outputs-app-token")
}

func (c *compilation) buildGitHubAppTokenMintStepWithMeta(app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string, stepName string, stepID string, stepConditions ...string) []string {
	return c.renderAppTokenMint(app, permissions, appTokenMintOptions{
		name: stepName, id: stepID, fallbackRepoExpr: fallbackRepoExpr, ownerSourceRepository: ownerSourceRepository, conditions: stepConditions,
	})
}

func (c *compilation) renderAppTokenMint(app *GitHubAppConfig, permissions *Permissions, opts appTokenMintOptions) []string {
	return apptoken.Render(app, permissions, opts.mintOptions(), c.federatedAppTokenPin)
}

// federatedAppTokenPin stays fixed for a build. wireCreateTokenJobs recognizes these
// mints by reference, and a cache update between jobs must not hide one from its checks.
func (c *compilation) federatedAppTokenPin() string {
	if c.refs.federatedMint == "" {
		c.refs.federatedMint = c.getActionPin(appTokenAction)
	}
	return c.refs.federatedMint
}

func (c *compilation) appendAppTokenInputs(steps []string, app *GitHubAppConfig, owner, fallbackRepoExpr string) []string {
	return apptoken.AppendInputs(steps, app, owner, fallbackRepoExpr, c.federatedAppTokenPin)
}

// buildActivationAppTokenMintStep generates the step to mint a GitHub App installation access token
// for use in the pre-activation (reaction) and activation (status comment) jobs.
func (c *compilation) buildActivationAppTokenMintStep(app *GitHubAppConfig, permissions *Permissions) []string {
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

func (opts appTokenMintOptions) mintOptions() apptoken.Options {
	mint := apptoken.Options{
		Name: opts.name, ID: opts.id, PRGate: opts.prGate, Conditions: opts.conditions,
		OptionalOwner: opts.optionalOwner, OptionalMint: opts.optionalMint,
		FallbackRepoExpr: opts.fallbackRepoExpr, OwnerSourceRepository: opts.ownerSourceRepository,
	}
	if opts.prGate == "" && opts.replay != "" {
		mint.Replay = opts.replay.condition
	}
	return mint
}
func appTokenPermissionFields(app *GitHubAppConfig, permissions *Permissions) map[string]string {
	return apptoken.PermissionFields(app, permissions)
}
func convertPermissionsToAppTokenFields(permissions *Permissions) map[string]string {
	return apptoken.TokenFields(permissions)
}

var privateKeyAppTokenPin = apptoken.PrivateKeyPin
var privateKeyAppTokenPinErr = apptoken.PrivateKeyPinErr
var githubExpressionWhitespaceReplacer = apptoken.WhitespaceReplacer

type stepEnvAssignment = apptoken.EnvAssignment
type ignoreIfMissingGuard = apptoken.MissingGuard

func buildIgnoreIfMissingCondition(app *GitHubAppConfig) ignoreIfMissingGuard {
	return apptoken.MissingCondition(app)
}
func appendStepEnvAssignments(steps []string, assignments []stepEnvAssignment) []string {
	return apptoken.AppendEnv(steps, assignments)
}
func extractWrappedGitHubExpression(value string) (string, bool) {
	return apptoken.ExtractExpression(value)
}
func combineGitHubIfExpressions(expressions ...string) string {
	return apptoken.CombineExpressions(expressions...)
}
func buildGitHubAppScopeResolutionSteps(opts appTokenMintOptions, includeRepository, stripWikiSuffix bool) (string, []string) {
	return apptoken.ScopeResolutionSteps(opts.mintOptions(), includeRepository, stripWikiSuffix)
}
