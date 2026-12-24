package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

func ledgerProjectionSteps(ledger *LedgerToolConfig, pin func(string) string, env scriptEnv) ([]actions.Step, error) {
	if ledger == nil || !ledger.Enabled() {
		return nil, nil
	}
	config, err := encodeLedgerConfigBase64(ledger)
	if err != nil {
		return nil, fmt.Errorf("failed to encode ledger projection configuration: %w", err)
	}
	vars := scriptEnv{{"GH_AW_LEDGER_CONFIG_BASE64", config}}
	step := ledgerScript(pin("actions/github-script"), "const { main } = require('"+SetupActionDestination+"/create_ledger_projection.cjs');\nawait main({ githubClient: github, owner: context.repo.owner, repo: context.repo.repo });", append(vars, env...))
	step.Name = "Create read-only ledger projections"
	step.ID = "ledger_projections"
	return []actions.Step{step}, nil
}
