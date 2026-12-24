package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/jobsteps"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type ConnectorToken struct {
	Secret string `json:"secret"`
}

type ConnectorGitHubOIDC = model.ConnectorGitHubOIDC

func validateConnectorOIDC(alias string, registration ConnectorRegistration) error {
	for name, oidc := range registration.OIDCTokens {
		credential, declared := registration.Spec.Credentials[name]
		if oidc == nil || !declared || registration.GitHubApps[name] != nil ||
			registration.Credentials[name].Secret != connectorAppSecret(alias, name) {
			return errors.New("connector github-oidc must reference its own declared credential and cannot also use github-app")
		}
		if credential.Phase != "agent" && credential.Phase != "safe-output" {
			return errors.New("connector github-oidc requires the agent or safe-output phase")
		}
		if credential.Header != "Authorization" || credential.Scheme != "bearer" {
			return errors.New("connector github-oidc credentials require Authorization with bearer scheme")
		}
		if oidc.Audience == "" || len(oidc.Audience) > 2048 || strings.ContainsAny(oidc.Audience, "\r\n\t") ||
			strings.Contains(oidc.Audience, "${{") || strings.TrimSpace(oidc.Audience) != oidc.Audience {
			return errors.New("connector github-oidc.audience must be a nonempty bounded literal, not an expression")
		}
		for _, character := range oidc.Audience {
			if character < 0x20 || character == 0x7f {
				return errors.New("connector github-oidc.audience cannot contain control characters")
			}
		}
		oidc.Phase = credential.Phase
	}
	return nil
}

func (c *compilation) connectorOIDCSteps(data *WorkflowData, routes []connectorRoute) []string {
	var steps []string
	for _, route := range routes {
		oidc := data.Connectors.Resolved[route.alias].OIDCTokens[route.name]
		steps = append(steps,
			fmt.Sprintf("      - name: Mint connector GitHub OIDC token %s/%s\n", route.alias, route.name),
			"        id: "+connectorAppStepID(route.secret)+"\n")
		if route.condition != "" {
			steps = append(steps, route.condition)
		}
		steps = append(steps,
			"        uses: "+c.getActionPin("actions/github-script")+"\n",
			"        env:\n",
			formatYAMLEnv("          ", "GH_AW_CONNECTOR_OIDC_AUDIENCE", oidc.Audience))
		if route.condition != "" {
			steps = append(steps, formatYAMLEnv("          ", "GH_AW_CONNECTOR_STAGED", route.staged))
		}
		steps = append(steps,
			"        with:\n",
			"          script: |\n",
			"            const token = await core.getIDToken(process.env.GH_AW_CONNECTOR_OIDC_AUDIENCE);\n",
			"            core.setSecret(token);\n",
			"            core.setOutput('token', token);\n")
	}
	return steps
}

func (c *compilation) ensureConnectorOIDCJobPermissions(jobs *JobManager, data *WorkflowData, selected connectorRoutes) {
	for jobName, job := range jobs.ordered {
		phase := "agent"
		switch jobName {
		case string(constants.AgentJobName):
		case string(constants.SafeOutputsJobName):
			phase = "safe-output"
		default:
			continue
		}
		routes := selected[phase]
		if len(routes.brokers) > 0 {
			for _, step := range connectorAzureBrokerCleanupSteps(c.getActionPin("actions/upload-artifact"), artifactPrefixExprForDownstreamJob(data), phase, routes.brokers) {
				job.steps.Append(jobsteps.Generated(step, nil))
			}
		}
		if (phase != "agent" || !usesConnectorInferenceOIDC(data)) &&
			len(routes.oidc)+len(routes.brokers) == 0 {
			continue
		}
		job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
	}
}
