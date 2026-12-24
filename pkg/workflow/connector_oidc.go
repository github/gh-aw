package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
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

func connectorOIDCSteps(configs map[string]*WorkflowConnector, routes []connectorRoute, pin string) []actions.Step {
	var steps []actions.Step
	for _, route := range routes {
		oidc := configs[route.alias].OIDCTokens[route.name]
		step := actions.GitHubScript(pin, `const token = await core.getIDToken(process.env.GH_AW_CONNECTOR_OIDC_AUDIENCE);
core.setSecret(token);
core.setOutput('token', token);
`)
		step.Name = fmt.Sprintf("Mint connector GitHub OIDC token %s/%s", route.alias, route.name)
		step.ID = actions.StepID(connectorAppStepID(route.secret))
		step.SetEnv("GH_AW_CONNECTOR_OIDC_AUDIENCE", actions.Literal(oidc.Audience))
		route.applyStaging(&step.StepOptions)
		steps = append(steps, step)
	}
	return steps
}

func (c *compilation) ensureConnectorOIDCJobPermissions(jobs *JobManager, selected connectorRoutes, inference bool, prefix string) {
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
			job.steps.Append(generatedSteps(connectorAzureBrokerCleanupSteps(c.getActionPin("actions/upload-artifact"), prefix, phase, routes.brokers)))
		}
		if (phase != "agent" || !inference) &&
			len(routes.oidc)+len(routes.brokers) == 0 {
			continue
		}
		job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
	}
}
