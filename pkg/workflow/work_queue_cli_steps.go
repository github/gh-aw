package workflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var workQueueCLIStepsLog = logger.New("workflow:work_queue_cli_steps")

// workQueueCLISourceDirectories are the repository directories `go build ./cmd/gh-aw`
// reads besides the root go.mod/go.sum, which a cone-mode sparse checkout always includes.
var workQueueCLISourceDirectories = []string{"actions", "cmd", "pkg"}

// workQueueCLIDefaultToken authenticates the setup-cli release download and is the
// queue token of steps that had no github-token input.
const workQueueCLIDefaultToken = "${{ github.token }}"

// writeWorkQueueCLISteps emits the steps that put the gh-aw binary at GhAwBinaryPath.
// Dev mode builds it from the job's source checkout; every other mode installs the
// pinned release with setup-cli and copies the binary into place.
func writeWorkQueueCLISteps(b *strings.Builder, mode ActionMode, cfg ghAwSetupStepConfig) {
	if mode.IsDev() {
		workQueueCLIStepsLog.Print("Building gh-aw CLI from source for work queue steps")
		b.WriteString("      - name: Setup Go\n")
		b.WriteString("        uses: " + getActionPin("actions/setup-go") + "\n")
		b.WriteString("        with:\n")
		b.WriteString("          go-version-file: go.mod\n")
		b.WriteString("          cache: true\n")
		b.WriteString("      - name: Build gh-aw CLI\n")
		b.WriteString("        run: CGO_ENABLED=0 go build -o \"" + GhAwBinaryPath + "\" ./cmd/gh-aw\n")
		return
	}
	cfg.actionMode = mode
	installStep, err := generateGhAwSetupStep(cfg)
	if err != nil {
		workQueueCLIStepsLog.Printf("Failed to resolve pinned setup-cli action reference for %s@%s: %v", cfg.actionRepo, cfg.cliVersion, err)
	}
	for _, line := range installStep {
		b.WriteString(line + "\n")
	}
	writeCopyGhAwBinaryStep(b)
}

// writeCopyGhAwBinaryStep copies the installed gh-aw extension binary to GhAwBinaryPath.
func writeCopyGhAwBinaryStep(b *strings.Builder) {
	b.WriteString("      - name: Copy gh-aw binary for MCP Server\n")
	b.WriteString("        run: |\n")
	b.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/copy_gh_aw_binary_for_mcp.sh\"\n")
}

// workQueueCLIBuildsFromSource reports whether a compiled job builds the queue CLI from
// source: dev mode with a local actions checkout (an action-tag selects remote actions,
// so those jobs install the tagged release instead).
func (c *Compiler) workQueueCLIBuildsFromSource(data *WorkflowData) bool {
	return c.GetActionMode().IsDev() && getActionTagFromFeatures(data) == ""
}

// preActivationRunsWorkQueueCLI reports whether pre_activation needs the queue CLI: it
// runs the backoff check, or a queue workflow's on.steps may call `gh aw work-queue`.
func preActivationRunsWorkQueueCLI(data *WorkflowData) bool {
	return usesPreActivationWorkQueueBackoff(data) || (isWorkQueueEnabled(data) && len(data.Triggers.ActivationHooks.Steps) > 0)
}

// workQueueCLIInstallMode is the mode writeWorkQueueCLISteps runs in for a compiled job.
func (c *Compiler) workQueueCLIInstallMode(data *WorkflowData) ActionMode {
	if c.GetActionMode().IsDev() && !c.workQueueCLIBuildsFromSource(data) {
		return ActionModeRelease
	}
	return c.GetActionMode()
}

// ghAwCLISetupConfig is the setup-cli configuration that installs the gh-aw binary in a compiled job.
func (c *Compiler) ghAwCLISetupConfig(data *WorkflowData, token string) ghAwSetupStepConfig {
	cliVersion := resolveAgenticWorkflowsCLIVersion(c, data)
	return ghAwSetupStepConfig{
		cliVersion:           cliVersion,
		actionRepo:           GitHubActionsOrgRepo + "/setup-cli",
		fallbackActionRefTag: cliVersion,
		workflowData:         data,
		withFields:           map[string]string{"github-token": token},
		actionPins:           c.pinServices(),
	}
}

// generateWorkQueueCLIInstallSteps returns the queue CLI steps a compiled job emits right
// after its checkout and Setup Scripts. The job's checkout must come from
// generateCheckoutActionsFolderForJob(data, true) so dev mode has the Go sources.
func (c *Compiler) generateWorkQueueCLIInstallSteps(data *WorkflowData) []string {
	var b strings.Builder
	writeWorkQueueCLISteps(&b, c.workQueueCLIInstallMode(data), c.ghAwCLISetupConfig(data, workQueueCLIDefaultToken))
	return []string{b.String()}
}

// generateCheckoutActionsFolderForJob is generateCheckoutActionsFolder for a job that
// may run queue steps: in dev mode the sparse checkout also holds the CLI sources.
func (c *Compiler) generateCheckoutActionsFolderForJob(data *WorkflowData, workQueueCLI bool) []string {
	return c.checkoutActionsFolder(getActionTagFromFeatures(data), workQueueCLI)
}

// agentBuildsWorkQueueCLIFromWorkspace reports whether a queue agent job builds the CLI
// in dev mode from its default workspace checkout (writeAgentWorkQueueCLIBuildSteps).
// Every other queue agent job installs it right after Setup Scripts
// (generateAgentWorkQueueCLIInstallSteps).
func (c *Compiler) agentBuildsWorkQueueCLIFromWorkspace(data *WorkflowData) bool {
	return isWorkQueueEnabled(data) && c.workQueueCLIBuildsFromSource(data) && c.shouldAddCheckoutStep(data)
}

// generateAgentWorkQueueCLIInstallSteps is generateWorkQueueCLIInstallSteps for the agent
// job, whose install also serves the agentic-workflows MCP server (and then keeps that
// server's credential): the MCP setup does not install the binary again.
func (c *Compiler) generateAgentWorkQueueCLIInstallSteps(data *WorkflowData) []string {
	token := workQueueCLIDefaultToken
	if data.Tools.HasTool("agentic-workflows") {
		token = resolveGitHubToken("")
	}
	var b strings.Builder
	writeWorkQueueCLISteps(&b, c.workQueueCLIInstallMode(data), c.ghAwCLISetupConfig(data, token))
	return []string{b.String()}
}

// writeAgentWorkQueueCLIBuildSteps builds the CLI after the agent job's dev-mode default
// checkout. With the agentic-workflows tool, its dev-mode image build and install move
// here instead, and the install copies the binary to GhAwBinaryPath.
func (c *Compiler) writeAgentWorkQueueCLIBuildSteps(yaml *strings.Builder, data *WorkflowData) {
	if data.Tools.HasTool("agentic-workflows") {
		c.generateDevModeCLIBuildSteps(yaml)
		generateAgenticWorkflowsInstallStep(c, yaml, true, data)
		return
	}
	writeWorkQueueCLISteps(yaml, ActionModeDev, ghAwSetupStepConfig{})
}

// generatedWorkQueueCLISetupConfig is the setup-cli configuration of a repository-level
// generated queue workflow, which has no WorkflowData: the setup-cli reference is
// resolved here, as generateInstallCLISteps does.
func generatedWorkQueueCLISetupConfig(ctx context.Context, version, actionTag string, resolver SHAResolver) ghAwSetupStepConfig {
	cliVersion := actionTag
	if cliVersion == "" {
		cliVersion = version
	}
	if cliVersion == "" || cliVersion == "dev" {
		cliVersion = getDefaultGhAWRuntimeVersion(version)
	}
	actionRepo := GitHubActionsOrgRepo + "/setup-cli"
	return ghAwSetupStepConfig{
		cliVersion: cliVersion,
		actionRepo: actionRepo,
		actionRef:  resolveActionRef(ctx, actionRepo, cliVersion, resolver),
		withFields: map[string]string{"github-token": workQueueCLIDefaultToken},
	}
}

// workQueueStepEnv starts the env block of a queue run step: the queue token, then the
// lines the step's github-script form carried (with or without their env: header).
func workQueueStepEnv(token string, env []string) []string {
	lines := []string{"        env:\n", "          GH_AW_WORK_QUEUE_TOKEN: " + token + "\n"}
	if len(env) > 0 && env[0] == "        env:\n" {
		env = env[1:]
	}
	return append(lines, env...)
}

// workQueueStepRun is the run: body of a queue step: `gh aw work-queue step <name>`.
func workQueueStepRun(name string, flags ...string) []string {
	var command strings.Builder
	fmt.Fprintf(&command, "%q work-queue step %s", GhAwBinaryPath, name)
	for _, flag := range flags {
		command.WriteString(" " + flag)
	}
	return []string{"        run: |\n", "          " + command.String() + "\n"}
}
