package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputsStepTokenValidationLog = logger.New("workflow:safe_outputs_step_token_validation")

// collectSafeOutputStepTokenIDs returns the set of step ids referenced by
// safe-outputs `github-token` expressions of the form `${{ steps.<id>.outputs.<name> }}`,
// covering the global token, mention credentials, and per-output overrides.
func collectSafeOutputStepTokenIDs(config *SafeOutputsConfig) map[string]struct{} {
	ids := make(map[string]struct{})
	if config == nil {
		return ids
	}

	for token := range safeoutputs.SafeOutputTokenReferences(config) {
		for _, path := range conditions.InterpolationReferences(token) {
			if len(path) >= 4 && strings.EqualFold(path[0], "steps") && strings.EqualFold(path[2], "outputs") {
				ids[path[1]] = struct{}{}
			}
		}
	}

	return ids
}

// stepMintingHint returns the frontmatter field an author should use to inject a
// token-minting step into the given job, ahead of every token consumer.
func stepMintingHint(jobName string, stepID string) string {
	if jobName == string(constants.AgentJobName) {
		return fmt.Sprintf("pre-steps:\n  - id: %s\n    uses: some-org/token-minting-action@v1", stepID)
	}
	return fmt.Sprintf("jobs:\n  %s:\n    pre-steps:\n      - id: %s\n        uses: some-org/token-minting-action@v1", jobName, stepID)
}

// validateSafeOutputStepTokenReferences verifies that every generated job consuming a
// same-job `steps.<id>.outputs.*` token expression from safe-outputs `github-token`
// also declares the step that produces it. GitHub Actions step outputs are only
// available inside the job that produced them, so an undeclared reference compiles to an
// empty value at runtime (and fails actionlint). Reporting this at compile time points
// authors at the `pre-steps` hook of the job that needs the minting step.
func (jm *JobManager) validateSafeOutputStepTokenReferences(data *WorkflowData) error {
	if data == nil || data.SafeOutputs == nil {
		return nil
	}

	ids := collectSafeOutputStepTokenIDs(data.SafeOutputs)
	if len(ids) == 0 {
		return nil
	}

	sortedIDs := sliceutil.SortedKeys(ids)
	safeOutputsStepTokenValidationLog.Printf("Validating %d same-job step token reference(s)", len(sortedIDs))

	jobs := jm.GetAllJobs()
	for _, jobName := range sliceutil.SortedKeys(jobs) {
		steps := jobs[jobName].stepsForInspection()
		if err := steps.Err(); err != nil {
			return fmt.Errorf("inspecting steps in job %q: %w", jobName, err)
		}
		for use := range steps.TokenUses(sortedIDs) {
			stepID := use.ID
			if jobName == string(constants.ConclusionJobName) {
				return NewValidationError(
					"safe-outputs.github-token",
					fmt.Sprintf("${{ steps.%s.outputs.* }}", stepID),
					"conclusion accepts compiler-generated steps only and cannot run a user-provided token-minting step",
					"Use a secrets.* token expression or compiler-managed safe-outputs.github-app authentication instead",
				)
			}
			if use.DeclaredBeforeUse {
				continue
			}
			field := "safe-outputs.github-token"
			if data.SafeOutputs.Mentions != nil &&
				strings.Contains(data.SafeOutputs.Mentions.GitHubToken, "steps."+stepID+".outputs.") {
				field = "safe-outputs.mentions.github-token"
			}
			if pr := data.SafeOutputs.CreatePullRequests; pr != nil && pr.Review != nil &&
				strings.Contains(pr.Review.GitHubToken, "steps."+stepID+".outputs.") {
				field = "safe-outputs.create-pull-request.review.github-token"
			}
			if !use.Declared {
				safeOutputsStepTokenValidationLog.Printf("Job %q consumes steps.%s.outputs.* without declaring the step", jobName, stepID)
				return NewValidationError(
					field,
					fmt.Sprintf("${{ steps.%s.outputs.* }}", stepID),
					fmt.Sprintf("job %q has no step with id %q; step outputs are only available inside the job that produced them, so this token would be empty at runtime and requires the minting step to run in that job", jobName, stepID),
					fmt.Sprintf("Add the token-minting step to job %q:\n\n%s", jobName, stepMintingHint(jobName, stepID)),
				)
			}
			safeOutputsStepTokenValidationLog.Printf("Job %q consumes steps.%s.outputs.* before the step that declares it", jobName, stepID)
			return NewValidationError(
				field,
				fmt.Sprintf("${{ steps.%s.outputs.* }}", stepID),
				fmt.Sprintf("job %q runs the step with id %q after the first step that consumes the token, so the token would be empty at runtime and requires the minting step to run before its first consumer", jobName, stepID),
				fmt.Sprintf("Move the token-minting step earlier in job %q, for example using its pre-steps:\n\n%s", jobName, stepMintingHint(jobName, stepID)),
			)
		}
	}

	return nil
}
