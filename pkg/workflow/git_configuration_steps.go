package workflow

import (
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

var gitConfigStepsLog = logger.New("workflow:git_configuration_steps")

// gitConfigurationStep checks the effective checkout identity before configuring
// credentials. A runtime path may resolve to the workspace root.
func gitConfigurationStep(trial trialPolicy, entries checkout.Resolved) actions.RunStep {
	merged := entries.Merge()
	workspace := merged.Workspace()
	repo := workspace.RootRepository
	if workspace.CurrentPath != "" {
		repo = workspace.CurrentRepository
	} else if trial.Enabled && (!workspace.HasExternalRoot || repo == "") {
		repo = trial.LogicalRepo
	}
	if repo == "" {
		repo = "${{ github.repository }}"
	}
	step := actions.RunStep{
		WorkingDirectory: workspace.CurrentPath,
		Run:              `bash "${RUNNER_TEMP}/gh-aw/actions/configure_git_credentials.sh"`,
	}
	step.Name = "Configure Git credentials"
	step.SetEnv("GH_AW_GIT_REPOSITORY", actions.Literal(repo))
	step.SetEnv("GITHUB_SERVER_URL", actions.Literal("${{ github.server_url }}"))
	step.SetEnv("GITHUB_TOKEN", actions.Literal("${{ github.token }}"))
	if workspace.CurrentPath != "" && !strings.Contains(workspace.CurrentPath, "${{") {
		return step
	}
	candidates := runtimeRootCandidates(merged)
	if len(candidates) == 0 {
		return step
	}
	for _, candidate := range candidates {
		step.SetEnv(candidate.envVarName, actions.Literal(candidate.repository))
		step.SetEnv(candidate.pathEnvVarName, actions.Literal(candidate.path))
	}
	var script strings.Builder
	if workspace.CurrentPath != "" {
		script.WriteString(`GH_AW_WORKSPACE_DIRECTORY=$(cd -- "$GITHUB_WORKSPACE" && pwd -P)
if [ "$(pwd -P)" = "$GH_AW_WORKSPACE_DIRECTORY" ]; then
`)
	}
	for _, line := range strings.SplitAfterSeq(strings.Join(runtimeRootIdentityLines(candidates), ""), "\n") {
		script.WriteString(strings.TrimPrefix(line, "          "))
	}
	if workspace.CurrentPath != "" {
		script.WriteString("fi\n")
	}
	step.Run = script.String() + step.Run + "\n"
	return step
}

// The asset job still supplies explicitly single-quoted empty credentials.
func generateGitConfigurationStepsWithToken(trial trialPolicy, token, targetRepoSlug string) []string {
	// An explicit checkout identity takes precedence over the trial fallback.
	repoNameValue := "${{ github.repository }}"
	if targetRepoSlug != "" {
		if targetRepoSlug != repoNameValue {
			repoNameValue = fmt.Sprintf("%q", targetRepoSlug)
		}
		gitConfigStepsLog.Print("Generating git config steps with explicit checkout identity")
	} else if trial.Enabled && trial.LogicalRepo != "" {
		repoNameValue = fmt.Sprintf("%q", trial.LogicalRepo)
		gitConfigStepsLog.Print("Generating git config steps with trial checkout identity")
	} else {
		gitConfigStepsLog.Print("Generating git config steps with default github.repository")
	}

	return []string{
		"      - name: Configure Git credentials\n",
		"        env:\n",
		fmt.Sprintf("          GH_AW_GIT_REPOSITORY: %s\n", repoNameValue),
		"          GITHUB_SERVER_URL: ${{ github.server_url }}\n",
		// SECURITY: token moved to env mapping so the shell treats it as data,
		// not syntax. Prevents shell injection if token value contains metacharacters.
		fmt.Sprintf("          GITHUB_TOKEN: %s\n", token),
		"        run: bash \"${RUNNER_TEMP}/gh-aw/actions/configure_git_credentials.sh\"\n",
	}
}

// getGitIdentityEnvVars returns a map of git identity environment variables.
// These mirror the values set by gitConfigurationStep so that git commits
// work correctly inside the AWF sandbox container, which cannot read the host-side
// ~/.gitconfig written by "Configure Git credentials".
//
// Git environment variables take precedence over gitconfig settings and are forwarded
// into the container by AWF via --env-all, ensuring the first git commit succeeds
// without the agent needing to self-configure.
func getGitIdentityEnvVars() map[string]string {
	return map[string]string{
		"GIT_AUTHOR_NAME":     "github-actions[bot]",
		"GIT_AUTHOR_EMAIL":    "github-actions[bot]@users.noreply.github.com",
		"GIT_COMMITTER_NAME":  "github-actions[bot]",
		"GIT_COMMITTER_EMAIL": "github-actions[bot]@users.noreply.github.com",
	}
}

// credentialsCleanerStep generates a single "Clean credentials" step that removes
// git credentials from .git/config and, when known credential-leaking actions were
// detected (envVars non-empty), also removes cloud-provider / registry credentials.
//
// When envVars is empty the step runs only clean_git_credentials.sh.
// When envVars is non-empty the env block is included and both scripts are run in sequence.
//
// Cleanup and its postcondition fail closed. With no checkout, both scripts are no-ops.
func credentialsCleanerStep(envVars map[string]struct{}) actions.RunStep {
	step := actions.RunStep{Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials.sh\"\n"}
	step.Name = "Clean credentials"
	if len(envVars) > 0 {
		for _, known := range knownCredentialLeakingActions {
			if setutil.Contains(envVars, known.envVar) {
				step.SetEnv(known.envVar, actions.Literal("true"))
			}
		}
		step.Run += "bash \"${RUNNER_TEMP}/gh-aw/actions/clean_known_action_credentials.sh\"\n"
	}
	step.Run += "bash \"${RUNNER_TEMP}/gh-aw/actions/verify_git_credentials.sh\"\n"
	return step
}
