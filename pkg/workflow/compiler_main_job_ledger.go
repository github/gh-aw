package workflow

import (
	"fmt"
	"strings"
)

func (c *compilation) generateLedgerProjectionStep(yaml *strings.Builder, data *WorkflowData) error {
	if data.EffectiveTools().Memory.Ledger == nil || !data.EffectiveTools().Memory.Ledger.Enabled() {
		return nil
	}
	ledgerConfig, err := encodeLedgerConfigBase64(data.EffectiveTools().Memory.Ledger)
	if err != nil {
		return fmt.Errorf("failed to encode ledger projection configuration: %w", err)
	}
	if data.EffectiveTools().Memory.Ledger.HasCommentStorage() {
		c.generateCommentMemoryEarlyConfigStep(yaml, data)
	}
	yaml.WriteString("      - name: Create read-only ledger projections\n")
	yaml.WriteString("        id: ledger_projections\n")
	if _, err := fmt.Fprintf(yaml, "        uses: %s\n", c.getActionPin("actions/github-script")); err != nil {
		return err
	}
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_TOKEN: ${{ github.token }}\n")
	if _, err := fmt.Fprintf(yaml, "          GH_AW_LEDGER_CONFIG_BASE64: %s\n", ledgerConfig); err != nil {
		return err
	}
	for _, line := range ledgerCommentMemoryCredentialEnv(data, commentMemoryAgentAppTokenStepID) {
		yaml.WriteString(line)
	}
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/create_ledger_projection.cjs');\n")
	yaml.WriteString("            await main({ githubClient: github, owner: context.repo.owner, repo: context.repo.repo });\n")
	return nil
}
