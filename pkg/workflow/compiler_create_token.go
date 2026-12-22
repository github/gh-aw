package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type tokenFields []jobsteps.TokenField

func (fields *tokenFields) add(offset int, fallback, minted string) {
	if fields != nil {
		*fields = append(*fields, jobsteps.TokenField{TokenPosition: jobsteps.TokenPosition{Offset: offset}, Fallback: fallback, Minted: minted})
	}
}

const mintedToken = "${{ steps.create-token.outputs.token }}"

// Only accepted mints survive dry-run replacement. Resolve producer-owned
// fields once late hooks and typed contributions have their final positions.
func (jm *JobManager) wireCreateTokenJobs(data *WorkflowData, generatedMintPins ...string) error {
	if privateKeyAppTokenPinErr != nil {
		return privateKeyAppTokenPinErr
	}
	var federatedRefs []string
	for _, pin := range append(generatedMintPins, getActionPin(appTokenAction)) {
		ref, _, _ := strings.Cut(pin, " ")
		federatedRefs = append(federatedRefs, ref)
	}
	for _, job := range jm.ordered {
		if job.steps.HasFederatedMint(federatedRefs) {
			if err := validateFederatedAppTokenMint(job, data); err != nil {
				return err
			}
			if !allowsFederatedAppTokenOIDC(job, data) {
				return fmt.Errorf("github-app.workload-federation requires id-token: write in job %q; remove conflicting permission restrictions", job.Name)
			}
			if job.Permissions == nil && data != nil && data.Permissions != nil {
				job.Permissions = data.Permissions.Clone()
			}
			job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
		}
		hasMint, err := job.steps.BindTokens(job.Name)
		if err != nil {
			return err
		}
		if hasMint && shouldGrantCreateTokenOIDC(job, data) {
			if level, exists := job.Permissions.Get(PermissionIdToken); !exists || level != PermissionWrite {
				job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
			}
		}
	}
	return nil
}

func shouldGrantCreateTokenOIDC(job *Job, data *WorkflowData) bool {
	return allowsAppTokenOIDC(job, data, true)
}

func allowsFederatedAppTokenOIDC(job *Job, data *WorkflowData) bool {
	if job == nil {
		return false
	}
	authoredPermissions := job.AuthoredPermissions
	if authoredPermissions == nil {
		authoredPermissions = job.Permissions
	}
	if authoredPermissions != nil && authoredPermissions.Shorthand == "read-all" {
		return false
	}
	if level, exists := authoredPermissions.GetExplicit(PermissionIdToken); exists && level != PermissionWrite {
		return false
	}
	if data != nil && data.Permissions != nil {
		if data.Permissions.Shorthand == "read-all" {
			return false
		}
		if level, exists := data.Permissions.GetExplicit(PermissionIdToken); exists && level != PermissionWrite {
			return false
		}
	}
	return allowsAppTokenOIDC(job, data, true)
}

func validateFederatedAppTokenMint(job *Job, data *WorkflowData) error {
	if job == nil || job.Name != string(constants.AgentJobName) || data == nil {
		return nil
	}
	firewallConfig := getFirewallConfig(data)
	if !workflowFirewallEnabled(data) || !awfSupportsExcludeEnv(firewallConfig) {
		return fmt.Errorf(
			"github-app.workload-federation in the agent job requires an enabled AWF sandbox at version %s or newer to keep Actions OIDC credentials out of the agent; enable sandbox.agent and update sandbox.agent.version",
			constants.AWFExcludeEnvMinVersion,
		)
	}
	return nil
}

func allowsAppTokenOIDC(job *Job, data *WorkflowData, checkSafeOutputs bool) bool {
	if job == nil {
		return false
	}
	if level, exists := job.Permissions.Get(PermissionIdToken); exists && level == PermissionNone {
		return false
	}
	if data == nil {
		return true
	}
	if checkSafeOutputs && data.SafeOutputs != nil && data.SafeOutputs.IDToken != nil && *data.SafeOutputs.IDToken == string(PermissionNone) {
		return false
	}
	if level, exists := data.Permissions.Get(PermissionIdToken); exists && level == PermissionNone {
		return false
	}
	return true
}
