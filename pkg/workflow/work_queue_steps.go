package workflow

import (
	"fmt"
	"strings"
)

// workQueueDefaultToken is the queue token of steps that have no github-token input.
const workQueueDefaultToken = "${{ github.token }}"

// workQueueStep is one compiled work queue step: an actions/github-script step that
// runs main("<Step>", <Options>) of the setup action's work_queue_step.cjs.
type workQueueStep struct {
	Name, ID, If    string
	ContinueOnError bool
	Uses            string   // pinned actions/github-script
	Token           string   // GH_AW_WORK_QUEUE_TOKEN expression
	Env             []string // further "          KEY: value\n" lines, in the caller's order
	Step            string   // STEPS name
	Options         string   // JavaScript object literal, "" for none
}

// lines renders the step, one YAML line per entry, each ending in a newline.
func (s workQueueStep) lines() []string {
	lines := []string{"      - name: " + s.Name + "\n"}
	if s.ID != "" {
		lines = append(lines, "        id: "+s.ID+"\n")
	}
	if s.If != "" {
		lines = append(lines, "        if: "+s.If+"\n")
	}
	if s.ContinueOnError {
		lines = append(lines, "        continue-on-error: true\n")
	}
	lines = append(lines,
		"        uses: "+s.Uses+"\n",
		"        env:\n",
		"          GH_AW_WORK_QUEUE_TOKEN: "+s.Token+"\n",
	)
	lines = append(lines, s.Env...)
	call := fmt.Sprintf("%q", s.Step)
	if s.Options != "" {
		call += ", " + s.Options
	}
	lines = append(lines, "        with:\n", "          script: |\n")
	for line := range strings.SplitAfterSeq(generateGitHubScriptSetup(false), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return append(lines,
		"            const { main } = require('"+SetupActionDestination+"/work_queue_step.cjs');\n",
		"            await main("+call+");\n",
	)
}

// workQueueStagedEnv is the GH_AW_SAFE_OUTPUTS_STAGED line of a queue step, if staged.
func workQueueStagedEnv(trialMode bool, data *WorkflowData) []string {
	var staged *TemplatableBool
	if data.SafeOutputs != nil {
		staged = data.SafeOutputs.Staged
	}
	return buildTemplatableEnvVar("GH_AW_SAFE_OUTPUTS_STAGED", resolveSafeOutputsStagedValue(trialMode, staged))
}

// workQueueProjectorEnv passes the Issue projector token, and whether it is required.
func workQueueProjectorEnv(token string, required bool) []string {
	lines := []string{"          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN: " + token + "\n"}
	if required {
		lines = append(lines, "          GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: \"true\"\n")
	}
	return lines
}
