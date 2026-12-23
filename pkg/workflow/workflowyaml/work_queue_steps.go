package workflowyaml

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

// WorkQueueDefaultToken is the queue token of steps that have no github-token input.
const WorkQueueDefaultToken = "${{ github.token }}"

// WorkQueueStep is one compiled work queue step: an actions/github-script step that
// runs main("<Step>", <Options>) of the setup action's work_queue_step.cjs.
type WorkQueueStep struct {
	Name, ID, If    string
	ContinueOnError bool
	Uses            string // pinned actions/github-script
	Token           string // GH_AW_WORK_QUEUE_TOKEN expression
	Env             []WorkQueueEnv
	Step            string // STEPS name
	Options         string // JavaScript object literal, "" for none
}

type WorkQueueEnv struct{ Key, Value string }

// Lines retains the summary's inline runner.temp expression until it can move to env.
func (s WorkQueueStep) Lines() []string {
	lines := []string{"      - name: " + s.Name + "\n"}
	lines = append(lines, "        if: "+s.If+"\n")
	lines = append(lines, "        continue-on-error: true\n")
	lines = append(lines,
		"        uses: "+s.Uses+"\n",
		"        env:\n",
		"          GH_AW_WORK_QUEUE_TOKEN: "+s.Token+"\n",
	)
	call := fmt.Sprintf("%q", s.Step) + ", " + s.Options
	lines = append(lines, "        with:\n", "          script: |\n", GitHubScriptSetup(false))
	return append(lines,
		"            const { main } = require('"+constants.GhAwRootDir+"/actions"+"/work_queue_step.cjs');\n",
		"            await main("+call+");\n",
	)
}

func (s WorkQueueStep) Action() actions.ActionStep {
	step := actions.ActionStep{Uses: s.Uses}
	step.Name = s.Name
	step.ID = actions.StepID(s.ID)
	if s.If != "" {
		step.If = actions.Context(s.If)
	}
	if s.ContinueOnError {
		step.ContinueOnError = actions.Boolean(true)
	}
	step.SetEnv("GH_AW_WORK_QUEUE_TOKEN", actions.Literal(s.Token))
	for _, entry := range s.Env {
		step.SetEnv(entry.Key, actions.Literal(entry.Value))
	}
	call := fmt.Sprintf("%q", s.Step)
	if s.Options != "" {
		call += ", " + s.Options
	}
	script := GitHubScriptSetupBody(false) +
		"const { main } = require('" + constants.GhAwRootDir + "/actions/work_queue_step.cjs');\n" +
		"await main(" + call + ");\n"
	step.SetWith("script", actions.Literal(RunnerTempScript(script)))
	return step
}

func (s WorkQueueStep) WriteToWorkflow(b *strings.Builder) {
	writeSharedStep(b, s.Action())
}

func GitHubScriptSetup(withCredentialSource bool) string {
	return githubScriptSetup(withCredentialSource, "            ")
}

func GitHubScriptSetupBody(withCredentialSource bool) string {
	return githubScriptSetup(withCredentialSource, "")
}

func githubScriptSetup(withCredentialSource bool, indent string) string {
	// Use the setup_globals helper to store GitHub Actions objects in global scope
	setupCall := "setupGlobals(core, github, context, exec, io, getOctokit"
	if withCredentialSource {
		setupCall += ", process.env.GH_AW_GITHUB_TOKEN_SOURCE"
	}
	return indent + "const { setupGlobals } = require('" + constants.GhAwRootDir + "/actions/setup_globals.cjs');\n" +
		indent + setupCall + ");\n"
}
