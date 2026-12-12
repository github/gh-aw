package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
)

var activationCredentialsLog = logger.New("workflow:activation_credentials")

func (c *Compiler) resolveActivationCredentials(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	mainCfg, err := decodeSection(frontmatter, "on", activationcredentials.Decode)
	if err != nil {
		return err
	}
	// Non-workflow Markdown imports may declare arbitrary non-mapping `on:` metadata
	// (such as `on: true`); ignore non-mapping values on imports while still decoding
	// every imported `on:` mapping through activationcredentials.Decode.
	importedCfgs, err := decodeImportedSections(importsResult, "on", func(section any) (activationcredentials.Config, error) {
		if _, ok := section.(map[string]any); !ok {
			return activationcredentials.Config{}, nil
		}
		return activationcredentials.Decode(section)
	})
	if err != nil {
		return err
	}
	resolved := activationcredentials.Resolve(mainCfg, importedCfgs)
	workflowData.Slices.ActivationCredentials = resolved
	if resolved.GitHubToken != "" {
		activationCredentialsLog.Print("Resolved activation github-token")
	}
	if resolved.GitHubApp != nil {
		activationCredentialsLog.Print("Resolved activation github-app")
	}
	return nil
}

// validateOnGitHubAppNeedsExpressions checks that any needs.<job>.outputs.*
// reference in on.github-app targets a custom job available before activation.
func (c *Compiler) validateOnGitHubAppNeedsExpressions(data *WorkflowData) error {
	if data == nil || data.Slices.ActivationCredentials.GitHubApp == nil {
		return nil
	}

	app := data.Slices.ActivationCredentials.GitHubApp
	var allowed map[string]struct{}

	fields := []struct {
		name  string
		value string
	}{
		{name: "client-id", value: app.AppID},
		{name: "private-key", value: app.PrivateKey},
	}

	for _, field := range fields {
		jobName, ok := extractNeedsJobFromOutputExpression(field.value)
		if !ok {
			continue
		}

		if isReservedOnNeedsTarget(jobName, data.Jobs) {
			return fmt.Errorf("on.github-app.%s: built-in job %q is not allowed in needs expressions", field.name, jobName)
		}
		if _, exists := data.Jobs[jobName]; !exists {
			return fmt.Errorf("on.github-app.%s: unknown job %q in needs expression", field.name, jobName)
		}
		if allowed == nil {
			allowed = c.activationDependencySetForPromptNeeds(data)
			activationCredentialsLog.Printf("Validating on.github-app needs expressions against %d allowed pre-activation job(s)", len(allowed))
		}
		if !setutil.Contains(allowed, jobName) {
			return fmt.Errorf(
				"on.github-app.%s references needs.%s.outputs.* but job %q is not available before activation. Add it to on.needs (example: on.needs: [%s])",
				field.name,
				jobName,
				jobName,
				jobName,
			)
		}
	}

	return nil
}

// resolveActivationToken returns the GitHub token to use for activation steps
// (reactions, status comments, lock-file checks, daily guardrails).
// Priority: GitHub App minted token > custom github-token > GITHUB_TOKEN (default).
//
// When returning the app token reference, callers MUST ensure that
// buildActivationAppTokenMintStep has already been called to generate the
// 'activation-app-token' step.
func (c *Compiler) resolveActivationToken(data *WorkflowData) string {
	creds := data.Slices.ActivationCredentials
	if creds.GitHubApp != nil {
		if creds.GitHubApp.ShouldIgnoreMissingKey() {
			return combineTokenExpressions("${{ steps.activation-app-token.outputs.token }}", "${{ secrets.GITHUB_TOKEN }}")
		}
		return "${{ steps.activation-app-token.outputs.token }}"
	}
	if creds.GitHubToken != "" {
		return creds.GitHubToken
	}
	return "${{ secrets.GITHUB_TOKEN }}"
}

// resolvePreActivationSkipIfToken returns the GitHub token expression to use
// for skip-if check steps in the pre-activation job.
// Priority: App token > custom github-token > empty (default).
// When non-empty, callers should emit `with.github-token: <value>` in the step.
func (c *Compiler) resolvePreActivationSkipIfToken(data *WorkflowData) string {
	creds := data.Slices.ActivationCredentials
	if creds.GitHubApp != nil {
		appTokenExpr := fmt.Sprintf("${{ steps.%s.outputs.token }}", constants.PreActivationAppTokenStepID)
		if creds.GitHubApp.ShouldIgnoreMissingKey() {
			return combineTokenExpressions(appTokenExpr, "${{ secrets.GITHUB_TOKEN }}")
		}
		return appTokenExpr
	}
	if creds.GitHubToken != "" {
		return creds.GitHubToken
	}
	return ""
}
