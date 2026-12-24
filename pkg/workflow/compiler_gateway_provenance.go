package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"

	"github.com/github/gh-aw/pkg/workflow/permissions"
)

const gatewayProvenanceJobName = "gateway_provenance"

func (c *compilation) addGatewayProvenanceJob(jobs *JobManager, data *WorkflowData) error {
	if len(data.Connectors.WebhookSubscriptions) == 0 {
		return nil
	}
	if _, exists := data.Jobs[gatewayProvenanceJobName]; exists {
		return fmt.Errorf("jobs.%s is compiler-owned and cannot be customized; configure the approved CAO App through the central GH_AW_GATEWAY_APP_ID and GH_AW_GATEWAY_APP_BOT_ID Actions secrets or variables", gatewayProvenanceJobName)
	}
	setup := c.identitySetup(c.setupSource(data), data.DisplayName, data.WorkflowID, nil)
	step := actions.ActionStep{Uses: c.getCachedActionPin("actions/github-script")}
	step.Name = "Verify CAO App provenance"
	step.ID = "verify-gateway-provenance"
	step.SetEnv("GH_AW_GATEWAY_APP_ID", actions.Literal("${{ secrets.GH_AW_GATEWAY_APP_ID || vars.GH_AW_GATEWAY_APP_ID }}"))
	step.SetEnv("GH_AW_GATEWAY_APP_BOT_ID", actions.Literal("${{ secrets.GH_AW_GATEWAY_APP_BOT_ID || vars.GH_AW_GATEWAY_APP_BOT_ID }}"))
	step.SetEnv("GH_AW_GATEWAY_EVENT_NAME", actions.Literal("${{ github.event_name }}"))
	step.SetEnv("GH_AW_GATEWAY_EVENT_TYPE", actions.Literal(WebhookDispatchEventType(data.WorkflowID)))
	step.SetEnv("GH_AW_GATEWAY_ACTOR_ID", actions.Literal("${{ github.actor_id }}"))
	step.SetEnv("GH_AW_GATEWAY_REPOSITORY_ID", actions.Literal("${{ github.repository_id }}"))
	step.SetEnv("GH_AW_GATEWAY_REPOSITORY", actions.Literal("${{ github.repository }}"))
	step.SetWith("github-token", actions.Literal("${{ secrets.GITHUB_TOKEN }}"))
	step.SetWith("script", actions.Literal(scriptMain("check_gateway_provenance.cjs")))
	steps := append(setup.generatedSteps(), step)
	if c.settings.GetActionMode().IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStep(nil))
	}
	return jobs.AddJob(buildGatewayProvenanceJob(c.formatFrameworkJobRunsOn(data), setup.requirements, steps))
}

func buildGatewayProvenanceJob(runsOn string, setup setupRequirements, steps []actions.Step) *Job {
	return &Job{
		Name:           gatewayProvenanceJobName,
		DisplayName:    "Verify CAO App provenance",
		RunsOn:         runsOn,
		Permissions:    permissions.NewContentsRead(),
		TimeoutMinutes: 5,
		steps:          generatedSteps(steps),
		setup:          setup,
		Outputs:        map[string]string{"verified": "${{ steps.verify-gateway-provenance.outputs.verified }}"},
		Env: map[string]string{
			"GITHUB_API_URL":    "${{ github.api_url }}",
			"GITHUB_SERVER_URL": "${{ github.server_url }}",
			"GITHUB_EVENT_PATH": "${{ github.event_path }}",
		},
	}
}

// Apply after job augmentation and typed condition lowering so no author-defined
// job, status function, or activation output can bypass either gateway gate.
func (jm *JobManager) guardGatewayProvenanceJobs(enabled bool) error {
	if !enabled {
		return nil
	}
	for name, job := range jm.ordered {
		// Central trust settings must not resolve from an author-selected environment.
		if name == gatewayProvenanceJobName {
			job.Environment = ""
			continue
		}
		gates := []string{gatewayProvenanceJobName}
		if name == gatewayAdmissionJobName {
			job.Environment = ""
		} else {
			gates = append(gates, gatewayAdmissionJobName)
		}
		conditions := make([]string, 0, len(gates))
		for _, gate := range gates {
			if !slices.Contains(job.Needs, gate) {
				job.Needs = append(job.Needs, gate)
			}
			conditions = append(conditions, "needs."+gate+".result == 'success' && needs."+gate+".outputs.verified == 'true'")
		}
		condition := strings.Join(conditions, " && ")
		if job.If != "" {
			existing := cond.StripExpressionWrapper(job.If)
			if !isGatewayProvenanceCondition(existing) {
				return fmt.Errorf("jobs.%s.if must be one GitHub Actions expression, not interpolated text; use one complete ${{ }} wrapper or omit the wrapper", name)
			}
			condition += " && (" + existing + ")"
		}
		job.If = "${{ " + condition + " }}"
		// Folded YAML would append text outside the expression and make it truthy.
		job.actionsCondition = true
	}
	return nil
}

// Interpolation could turn a false condition into a nonempty, truthy string.
func isGatewayProvenanceCondition(condition string) bool {
	expression, err := actionslanguageservice.ParseSyntax(condition)
	return err == nil && expression != nil
}
