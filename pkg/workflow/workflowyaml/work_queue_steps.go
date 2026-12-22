package workflowyaml

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// WorkQueueDefaultToken is the queue token of steps that have no github-token input.
const WorkQueueDefaultToken = "${{ github.token }}"

// WorkQueueStep is one compiled work queue step: an actions/github-script step that
// runs main("<Step>", <Options>) of the setup action's work_queue_step.cjs.
type WorkQueueStep struct {
	Name, ID, If    string
	ContinueOnError bool
	Uses            string   // pinned actions/github-script
	Token           string   // GH_AW_WORK_QUEUE_TOKEN expression
	Env             []string // further "          KEY: value\n" lines, in the caller's order
	Step            string   // STEPS name
	Options         string   // JavaScript object literal, "" for none
}

// lines renders the step, one YAML line per entry, each ending in a newline.
func (s WorkQueueStep) Lines() []string {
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
	for line := range strings.SplitAfterSeq(GitHubScriptSetup(false), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return append(lines,
		"            const { main } = require('"+constants.GhAwRootDir+"/actions"+"/work_queue_step.cjs');\n",
		"            await main("+call+");\n",
	)
}

func GitHubScriptSetup(withCredentialSource bool) string {
	// Use the setup_globals helper to store GitHub Actions objects in global scope
	setupCall := "            setupGlobals(core, github, context, exec, io, getOctokit"
	if withCredentialSource {
		setupCall += ", process.env.GH_AW_GITHUB_TOKEN_SOURCE"
	}
	return "            const { setupGlobals } = require('" + constants.GhAwRootDir + "/actions" + "/setup_globals.cjs');\n" +
		setupCall + ");\n"
}
