package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// An Entra federated credential can trust an environment subject, not a job
// name. A distinct writer client ID is not a boundary if another job can
// request an assertion with that subject.
func (c *compilation) isolateConnectorWriterEnvironment(jobs *JobManager, data *WorkflowData) error {
	for _, config := range data.Connectors.Resolved {
		if config.SafeOutputs == nil {
			continue
		}
		for _, secret := range config.SafeOutputs.Secrets() {
			if config.AzureRoute(secret) == nil {
				continue
			}
			if _, _, live := connectorCredentialMintCondition(c, data, config, secret, "safe-output"); live {
				return c.reserveConnectorWriterEnvironment(jobs, data)
			}
		}
	}
	return nil
}

func (c *compilerInputs) reserveConnectorWriterEnvironment(jobs *JobManager, data *WorkflowData) error {
	name := jobEnvironmentName(data.SafeOutputs.Environment)
	if name == "" || ValidateEnvironmentOverride(name) != nil || c.environmentOverride != "" {
		return errors.New("live Azure connector writes require a dedicated literal safe-outputs.environment; do not use --environment")
	}
	for id, job := range jobs.ordered {
		if job.Uses != "" {
			return fmt.Errorf("job %s calls a reusable workflow whose nested environments cannot be verified; move the reusable workflow or the live Azure connector writer to a separate workflow", id)
		}
		switch id {
		case string(constants.SafeOutputsJobName):
			if !strings.EqualFold(jobEnvironmentName(job.Environment), name) {
				return errors.New("connector writer job lost its dedicated safe-outputs.environment")
			}
			continue
		case string(constants.ConclusionJobName), string(constants.PreActivationJobName):
			// Normally these framework jobs inherit the safe-output environment.
			// Keep their independent admission identity, not the writer subject.
			job.Environment = c.indentYAMLLines(data.Environment, "    ")
		}
		if env := jobEnvironmentName(job.Environment); strings.TrimSpace(job.Environment) != "" &&
			(env == "" || ValidateEnvironmentOverride(env) != nil || strings.EqualFold(env, name)) {
			return fmt.Errorf("job %s must not share or dynamically select the Azure connector writer's safe-outputs.environment; if this job inherits that environment, the combination is unsupported: move the job or its safe-output feature to a separate workflow", id)
		}
	}
	return nil
}
