package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// ValidateSafeOutputAuthorization validates a literal authority without acquiring credentials.
func ValidateSafeOutputAuthorization(endpoint, audience string) error {
	_, err := safeoutputs.ParseAuthorization(map[string]any{"endpoint": endpoint, "audience": audience})
	return err
}

func (c *Compiler) applyRepoSafeOutputAuthorization(data *WorkflowData) error {
	repo, err := c.loadRepoConfig()
	if err != nil {
		// generateAndValidateYAML rejects repository configuration errors before
		// emitting YAML; preserve the parsing API's existing error boundary.
		return nil
	}
	if repo == nil || repo.SafeOutputAuthorization == nil || data.SafeOutputs == nil {
		return nil
	}
	if !safeoutputs.CompatibleAuthorities(repo.SafeOutputAuthorization, data.SafeOutputs.Authorization) {
		return errors.New("safe-outputs authorization conflicts with aw.json safe_output_authorization")
	}
	if data.SafeOutputs.Authorization == nil {
		authority := *repo.SafeOutputAuthorization
		data.SafeOutputs.Authorization = &authority
	}
	safeOutputAuthorizationLog.Printf("Applied repository authorization: from_environment=%t", repo.SafeOutputAuthorization.FromEnvironment)
	return nil
}

func safeOutputAuthorizationDefaultEnv(config *SafeOutputsConfig) map[string]string {
	if config == nil {
		return nil
	}
	for _, requirement := range config.AuthorizationRequirements {
		if requirement != nil && requirement.FromEnvironment {
			return map[string]string{
				compilerenv.DefaultSafeOutputAuthorizationURL:      "${{ vars." + compilerenv.DefaultSafeOutputAuthorizationURL + " }}",
				compilerenv.DefaultSafeOutputAuthorizationAudience: "${{ vars." + compilerenv.DefaultSafeOutputAuthorizationAudience + " }}",
			}
		}
	}
	return nil
}
