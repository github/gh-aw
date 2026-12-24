package workflow

import (
	"encoding/json"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/conditions"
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

func (refs jobActionRefs) buildGitHubAppTokenMintStepForRepository(appTokens *appTokenOrigins, jobName string, app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string) []actions.Step {
	return refs.buildGitHubAppTokenMintStepForJob(appTokens, jobName, app, permissions, fallbackRepoExpr, ownerSourceRepository, "Generate GitHub App token", "safe-outputs-app-token")
}

func (refs jobActionRefs) buildGitHubAppTokenMintStepWithMeta(app *GitHubAppConfig, permissions *Permissions, fallbackRepoExpr string, ownerSourceRepository string, stepName string, stepID string, stepConditions ...string) []actions.Step {
	return refs.renderAppTokenMint(app, permissions, appTokenMintOptions{
		name: stepName, id: stepID, fallbackRepoExpr: fallbackRepoExpr, ownerSourceRepository: ownerSourceRepository, conditions: stepConditions,
	})
}

func (refs jobActionRefs) renderAppTokenMint(app *GitHubAppConfig, permissions *Permissions, opts appTokenMintOptions) []actions.Step {
	return apptoken.Build(app, permissions, opts.mintOptions(), refs.federatedPin)
}

// federatedAppTokenPin stays fixed for a build. wireCreateTokenJobs recognizes these
// mints by reference, and a cache update between jobs must not hide one from its checks.
func (c *compilation) federatedAppTokenPin() string {
	if c.refs.federatedMint == "" {
		c.refs.federatedMint = c.getActionPin(appTokenAction)
	}
	return c.refs.federatedMint
}

func (refs jobActionRefs) activationMint(app *GitHubAppConfig, name, id, condition string) actions.ActionStep {
	step := apptoken.Inputs(app, app.Owner, "", refs.federatedPin)
	step.Name = name
	step.ID = actions.StepID(id)
	if app.ShouldIgnoreMissingKey() {
		guard := buildIgnoreIfMissingCondition(app)
		apptoken.SetEnv(&step, guard.EnvAssignments)
		condition = combineGitHubIfExpressions(condition, guard.Condition)
	}
	if condition != "" {
		step.If = actions.Context(conditions.StripExpressionWrapper(condition))
	}
	return step
}

func (refs jobActionRefs) buildActivationAppTokenMintStep(app *GitHubAppConfig, permissions *Permissions) actions.ActionStep {
	step := refs.activationMint(app, "Generate GitHub App token for activation", "activation-app-token", "")
	if permissions != nil {
		apptoken.SetPermissions(&step, convertPermissionsToAppTokenFields(permissions))
	}
	return step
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
func extractWrappedGitHubExpression(value string) (string, bool) {
	return apptoken.ExtractExpression(value)
}
func combineGitHubIfExpressions(expressions ...string) string {
	return apptoken.CombineExpressions(expressions...)
}
func buildGitHubAppScopeResolutionSteps(opts appTokenMintOptions, includeRepository, stripWikiSuffix bool) (string, []actions.Step) {
	return apptoken.ScopeResolutionSteps(opts.mintOptions(), includeRepository, stripWikiSuffix)
}
