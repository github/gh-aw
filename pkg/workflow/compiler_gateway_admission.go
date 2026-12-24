package workflow

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"

	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

const gatewayAdmissionJobName = "gateway_admission"

func (c *compilation) addGatewayAdmissionJob(jobs *JobManager, data *WorkflowData) error {
	if len(data.Connectors.WebhookSubscriptions) == 0 {
		return nil
	}
	if _, exists := data.Jobs[gatewayAdmissionJobName]; exists {
		return fmt.Errorf("jobs.%s is compiler-owned and cannot be customized; configure GH_AW_GATEWAY_GET_TOKEN_URL and GH_AW_GATEWAY_OIDC_AUDIENCE through central Actions secrets or variables", gatewayAdmissionJobName)
	}
	if data.Document.FrontmatterHash == "" {
		return errors.New("gateway workflow admission requires the compiler-generated frontmatter hash; compile the workflow from its Markdown source")
	}
	setup := c.identitySetup(c.setupSource(data), data.DisplayName, data.WorkflowID, nil)
	step := actions.ActionStep{Uses: c.getCachedActionPin("actions/github-script")}
	step.Name = "Verify gateway workflow version"
	step.ID = "verify-gateway-admission"
	step.SetEnv("GH_AW_GATEWAY_GET_TOKEN_URL", actions.Literal("${{ secrets.GH_AW_GATEWAY_GET_TOKEN_URL || vars.GH_AW_GATEWAY_GET_TOKEN_URL }}"))
	step.SetEnv("GH_AW_GATEWAY_OIDC_AUDIENCE", actions.Literal("${{ secrets.GH_AW_GATEWAY_OIDC_AUDIENCE || vars.GH_AW_GATEWAY_OIDC_AUDIENCE }}"))
	step.SetEnv("GH_AW_GATEWAY_REPOSITORY", actions.Literal("${{ github.repository }}"))
	step.SetEnv("GH_AW_GATEWAY_REPOSITORY_ID", actions.Literal("${{ github.repository_id }}"))
	step.SetEnv("GH_AW_GATEWAY_OWNER_ID", actions.Literal("${{ github.repository_owner_id }}"))
	step.SetEnv("GH_AW_GATEWAY_WORKFLOW_REF", actions.Literal("${{ github.workflow_ref }}"))
	step.SetEnv("GH_AW_GATEWAY_WORKFLOW_SHA", actions.Literal("${{ github.workflow_sha }}"))
	step.SetEnv("GH_AW_GATEWAY_WORKFLOW_HASH", actions.Literal(data.Document.FrontmatterHash))
	step.SetEnv("GH_AW_GATEWAY_WORKFLOW_PATH", actions.Literal(constants.WorkflowsDirSlash+data.WorkflowID+".lock.yml"))
	step.SetEnv("GH_AW_GATEWAY_RUN_ID", actions.Literal("${{ github.run_id }}"))
	step.SetEnv("GH_AW_GATEWAY_RUN_ATTEMPT", actions.Literal("${{ github.run_attempt }}"))
	step.SetEnv("GH_AW_GATEWAY_ACTOR_ID", actions.Literal("${{ github.actor_id }}"))
	step.SetEnv("GH_AW_GATEWAY_REF", actions.Literal("${{ github.ref }}"))
	step.SetEnv("GH_AW_GATEWAY_EVENT_NAME", actions.Literal("${{ github.event_name }}"))
	step.SetEnv("GH_AW_GATEWAY_EVENT_TYPE", actions.Literal(WebhookDispatchEventType(data.WorkflowID)))
	step.SetWith("github-token", actions.Literal("${{ secrets.GITHUB_TOKEN }}"))
	step.SetWith("script", actions.Literal(scriptMain("check_gateway_admission.cjs")))
	steps := append(setup.generatedSteps(), step)
	if c.settings.GetActionMode().IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStep(nil))
	}
	return jobs.AddJob(buildGatewayAdmissionJob(c.formatFrameworkJobRunsOn(data), setup.requirements, steps))
}

func buildGatewayAdmissionJob(runsOn string, setup setupRequirements, steps []actions.Step) *Job {
	permissions := tokenperms.NewContentsRead()
	permissions.Set(PermissionIdToken, PermissionWrite)
	return &Job{
		Name:           gatewayAdmissionJobName,
		DisplayName:    "Verify gateway workflow version",
		RunsOn:         runsOn,
		Needs:          []string{gatewayProvenanceJobName},
		Permissions:    permissions,
		TimeoutMinutes: 5,
		steps:          generatedSteps(steps),
		setup:          setup,
		Outputs:        map[string]string{"verified": "${{ steps.verify-gateway-admission.outputs.verified }}"},
		Env: map[string]string{
			"GITHUB_API_URL":    "${{ github.api_url }}",
			"GITHUB_SERVER_URL": "${{ github.server_url }}",
		},
	}
}
