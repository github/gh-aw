package maintenance

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/goccy/go-yaml/token"
)

type jobEntry struct{ key, value string }

type maintenanceJob struct {
	id, name, needs, condition, runner string
	timeout                            int
	concurrency                        string
	reason                             string
	permissions, outputs               []jobEntry
	// A group keeps adjacent steps together without an intervening blank line.
	groups [][]actions.Step
}

func (j *maintenanceJob) add(steps ...actions.Step) {
	j.groups = append(j.groups, steps)
}

func (j maintenanceJob) write(b *strings.Builder) error {
	if !strings.HasPrefix(j.id, "close-expired-") {
		b.WriteByte('\n')
	}
	fmt.Fprintf(b, "  %s:\n", j.id)
	field := func(key, value string) {
		fmt.Fprintf(b, "    %s: %s\n", key, value)
	}
	entries := func(key string, values []jobEntry) {
		fmt.Fprintf(b, "    %s:\n", key)
		for _, entry := range values {
			fmt.Fprintf(b, "      %s: %s\n", entry.key, entry.value)
		}
	}
	field("name", j.name)
	if j.needs != "" {
		field("needs", j.needs)
	}
	field("if", "${{ "+j.condition+" }}")
	field("runs-on", j.runner)
	if j.timeout != 0 {
		field("timeout-minutes", strconv.Itoa(j.timeout))
	}
	if j.concurrency != "" {
		entries("concurrency", []jobEntry{{"group", j.concurrency}, {"cancel-in-progress", "true"}})
	}
	if j.reason != "" {
		fmt.Fprintf(b, "    # %s\n", j.reason)
	}
	entries("permissions", j.permissions)
	if len(j.outputs) > 0 {
		entries("outputs", j.outputs)
	}
	entries("steps", nil)
	for i, group := range j.groups {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, step := range group {
			fields, err := actions.LowerStep(step, actions.JobID(j.id), &actions.Workflow{})
			if err != nil {
				return fmt.Errorf("%s: %w", j.id, err)
			}
			text, err := actions.RenderStep(step, fields)
			if err != nil {
				return fmt.Errorf("%s: %w", j.id, err)
			}
			b.WriteString(text)
		}
	}
	return nil
}

func maintenanceScalar(value string) string {
	_, numberErr := strconv.ParseFloat(value, 64)
	if numberErr == nil || token.IsNeedQuoted(value) || strings.ContainsAny(value, "\r\n\t\u0085\u2028\u2029") || strings.HasPrefix(value, "? ") || value == "?" {
		return strconv.Quote(value)
	}
	return value
}

func maintenanceRunner(labels repoconfig.RunsOnValue, fallback string) string {
	if len(labels) > 1 {
		return workflowyaml.FormatRunsOn(labels, fallback)
	}
	return maintenanceScalar(workflowyaml.FormatRunsOn(labels, fallback))
}

type maintenanceSteps struct {
	resolver actionpins.SHAResolver
	mode     actionrefs.ActionMode
	setup    actions.ActionStep
	cli      func() []actions.Step
	ghes     bool
}

func (s maintenanceSteps) pin(repo string) string {
	if s.ghes {
		if ref, ok := actionpins.ResolveGHESActionPin(repo); ok {
			return ref
		}
	}
	return actionrefs.CachedPin(repo, s.resolver)
}

func (s maintenanceSteps) setupJob(j *maintenanceJob) {
	if s.mode == actionrefs.ActionModeDev || s.mode == actionrefs.ActionModeScript {
		j.add(workflowyaml.ActionsFolderCheckoutStep(s.resolver))
	}
	j.add(s.setup)
}

const maintenanceToken = "${{ secrets.GITHUB_TOKEN }}"

func (s maintenanceSteps) script(name, module, token string) actions.ActionStep {
	step := actions.ActionStep{Uses: actionrefs.CachedPin("actions/github-script", s.resolver)}
	step.Name = name
	if token != "" {
		step.SetWith("github-token", actions.Literal(token))
	}
	body := workflowyaml.GitHubScriptSetupBody(false) +
		"const { main } = require('" + constants.GhAwRootDir + "/actions/" + module + ".cjs');\nawait main();\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(body)))
	return step
}

func (s maintenanceSteps) admin(id actions.StepID) actions.ActionStep {
	step := s.script("Check admin/maintainer permissions", "check_team_member", maintenanceToken)
	step.ID = id
	return step
}

func (s maintenanceSteps) setupCLI(j *maintenanceJob) {
	j.add(workflowyaml.RepositoryCheckoutStep(s.resolver))
	j.add(s.setup)
	j.add(s.admin(""))
	for _, step := range s.cli() {
		j.add(step)
	}
}

func recordOutput(key string) actions.RunStep {
	env := "GH_AW_" + strings.ToUpper(key)
	step := actions.RunStep{Run: `echo "` + key + `=$` + env + `" >> "$GITHUB_OUTPUT"`}
	step.Name, step.ID = "Record outputs", "record"
	step.SetEnv(env, actions.Literal("${{ inputs."+key+" }}"))
	return step
}

func maintenanceJobs(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupRef string) ([]maintenanceJob, error) {
	s := maintenanceSteps{
		resolver: opts.resolver, mode: opts.actionMode, ghes: opts.ghes,
		setup: workflowyaml.SetupScriptsStep(setupRef),
		cli: sync.OnceValue(func() []actions.Step {
			return installCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver)
		}),
	}
	runner := maintenanceRunner(opts.configuredRunsOn, opts.runsOnValue)
	disabled := opts.maintenanceConfig.IsJobDisabled
	var jobs []maintenanceJob
	scheduled := conditions.RenderCondition(buildNotForkAndScheduleOnly())
	if !disabled("close-expired-entities") {
		for _, resource := range []string{"discussions", "issues", "pull-requests"} {
			name := "Close expired " + strings.ReplaceAll(resource, "-", " ")
			j := maintenanceJob{id: "close-expired-" + resource, name: name, condition: scheduled, runner: runner,
				reason:      "Closing expired resources requires write access to this resource type only.",
				permissions: []jobEntry{{resource, "write"}}}
			s.setupJob(&j)
			j.add(s.script(name, strings.ReplaceAll(j.id, "-", "_"), ""))
			jobs = append(jobs, j)
		}
	}
	if opts.hasSteering && !disabled("cleanup-stale-steering-issues") {
		j := maintenanceJob{id: "cleanup-stale-steering-issues", name: "Cleanup stale steering issues", runner: runner,
			condition:   conditions.RenderCondition(conditions.BuildAnd(workflowyaml.NotForkCondition(), conditions.BuildEventTypeEquals("schedule"))),
			reason:      "Reading workflow runs and closing issues requires these permissions.",
			permissions: []jobEntry{{"actions", "read"}, {"issues", "write"}}}
		if s.mode == actionrefs.ActionModeDev || s.mode == actionrefs.ActionModeScript {
			j.permissions = append(j.permissions, jobEntry{"contents", "read"})
		}
		s.setupJob(&j)
		j.add(s.script("Close stale steering issues", "cleanup_stale_steering_issues", ""))
		jobs = append(jobs, j)
	}
	if opts.hasCacheMemory && !disabled("cleanup-cache-memory") {
		j := maintenanceJob{id: "cleanup-cache-memory", name: "Cleanup cache memory", runner: runner,
			condition: conditions.RenderCondition(buildNotForkAndScheduleOnlyOrOperation("clean_cache_memories")),
			reason:    "Removing obsolete Actions caches requires actions: write.", permissions: []jobEntry{{"actions", "write"}}}
		s.setupJob(&j)
		j.add(s.script("Cleanup outdated cache-memory entries", "cleanup_cache_memory", ""))
		jobs = append(jobs, j)
	}
	jobs = append(jobs, s.operationJobs(runner, maintenanceRunner(opts.configuredRunsOn, "ubuntu-latest"), len(opts.compactionLedgers) > 0, disabled)...)
	if !opts.disableLabelTrigger {
		jobs = append(jobs, s.labelJobs(runner, disabled)...)
	}
	if s.mode == actionrefs.ActionModeDev {
		jobs = append(jobs, s.compileJob(runner, opts.compileGitHubToken), s.secretJob(runner, opts.copilotOrgBilling))
	}
	if len(opts.compactionLedgers) > 0 {
		ledger, err := s.ledgerJobs(runner, opts.compactionLedgers)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, ledger...)
	}
	if opts.hasWorkQueue {
		jobs = append(jobs, s.workQueueJob(runner, opts.workQueuePolicy))
	}
	return jobs, nil
}

var replayPermissions = []jobEntry{{"actions", "read"}, {"contents", "write"}, {"discussions", "write"}, {"issues", "write"}, {"pull-requests", "write"}}

func (s maintenanceSteps) replay(name, module string) actions.ActionStep {
	step := s.script(name, module, maintenanceToken)
	step.SetEnv("GH_AW_JOB_CHECK_RUN_ID", actions.Literal("${{ job.check_run_id }}"))
	step.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal("agentics-maintenance"))
	step.SetEnv("GH_TOKEN", actions.Literal(maintenanceToken))
	return step
}

func (s maintenanceSteps) runOperation(runner string, hasLedgers bool) maintenanceJob {
	excluded := []string{"safe_outputs", "create_labels", "activity_report", "close_agentic_workflows_issues", "clean_cache_memories", "update_pull_request_branches", "validate", "forecast"}
	if hasLedgers {
		excluded = append(excluded, maintenanceCompactLedgerOperation)
	}
	j := maintenanceJob{id: "run_operation", name: "Run maintenance operation", runner: runner,
		condition:   conditions.RenderCondition(buildRunOperationCondition(excluded...)),
		reason:      "Updates, upgrades, and workflow enable/disable operations need repository write access.",
		permissions: []jobEntry{{"actions", "write"}, {"contents", "write"}, {"pull-requests", "write"}},
		outputs:     []jobEntry{{"operation", "${{ steps.record.outputs.operation }}"}}}
	s.setupCLI(&j)
	step := s.script("Run operation", "run_operation_update_upgrade", maintenanceToken)
	step.SetEnv("GH_TOKEN", actions.Literal(maintenanceToken))
	step.SetEnv("GH_AW_OPERATION", actions.Literal("${{ inputs.operation }}"))
	step.SetEnv("GH_AW_CMD_PREFIX", actions.Literal(getCLICmdPrefix(s.mode)))
	j.add(step)
	j.add(recordOutput("operation"))
	return j
}

func (s maintenanceSteps) replayJob(runner string) maintenanceJob {
	j := maintenanceJob{id: "apply_safe_outputs", name: "Apply safe outputs", runner: runner, condition: conditions.RenderCondition(buildDispatchOperationCondition("safe_outputs")),
		reason: "Replay can create or update any supported safe-output resource.", permissions: replayPermissions,
		outputs: []jobEntry{{"run_url", "${{ steps.record.outputs.run_url }}"}}}
	j.add(workflowyaml.ActionsFolderCheckoutStep(s.resolver))
	j.add(s.setup)
	j.add(s.admin(""))
	step := s.replay("Apply Safe Outputs", "apply_safe_outputs_replay")
	step.SetEnv("GH_AW_RUN_URL", actions.Literal("${{ inputs.run_url }}"))
	j.add(step)
	j.add(recordOutput("run_url"))
	return j
}

func (s maintenanceSteps) operationJobs(runner, validationRunner string, hasLedgers bool, disabled func(string) bool) []maintenanceJob {
	var jobs []maintenanceJob
	prefix := actions.Literal(getCLICmdPrefix(s.mode))
	dispatch := func(operation string) string {
		return conditions.RenderCondition(buildDispatchOperationCondition(operation))
	}
	if !disabled("run_operation") {
		jobs = append(jobs, s.runOperation(runner, hasLedgers))
	}
	if !disabled("update_pull_request_branches") {
		j := maintenanceJob{id: "update_pull_request_branches", name: "Update pull request branches", runner: runner,
			condition: dispatch("update_pull_request_branches"), reason: "Branch updates may write commits and update pull requests.",
			permissions: []jobEntry{{"contents", "write"}, {"pull-requests", "write"}}}
		s.setupJob(&j)
		j.add(s.admin(""))
		step := s.script(j.name, j.id, maintenanceToken)
		step.SetEnv("GH_TOKEN", actions.Literal(maintenanceToken))
		j.add(step)
		jobs = append(jobs, j)
	}
	if !disabled("apply_safe_outputs") {
		jobs = append(jobs, s.replayJob(runner))
	}
	if !disabled("create_labels") {
		j := maintenanceJob{id: "create_labels", name: "Create labels", runner: runner, condition: dispatch("create_labels"),
			reason: "Creating repository labels uses the issues API.", permissions: []jobEntry{{"contents", "read"}, {"issues", "write"}}}
		s.setupCLI(&j)
		step := s.script("Create missing labels", "create_labels", maintenanceToken)
		step.SetEnv("GH_AW_CMD_PREFIX", prefix)
		j.add(step)
		jobs = append(jobs, j)
	}
	if !disabled("activity_report") {
		jobs = append(jobs, s.reportJob(runner, "activity_report", "activity_report", 120))
	}
	if !disabled("forecast_report") {
		jobs = append(jobs, s.reportJob(runner, "forecast_report", "forecast", 60))
	}
	if !disabled("close_agentic_workflows_issues") {
		j := maintenanceJob{id: "close_agentic_workflows_issues", name: "Close agentic workflows issues", runner: runner,
			condition: dispatch("close_agentic_workflows_issues"), reason: "Closing no-repro issues requires issues: write.",
			permissions: []jobEntry{{"issues", "write"}}}
		s.setupJob(&j)
		j.add(s.admin(""))
		j.add(s.script("Close no-repro agentic-workflows issues", j.id, maintenanceToken))
		jobs = append(jobs, j)
	}
	if !disabled("validate_workflows") {
		j := maintenanceJob{id: "validate_workflows", name: "Validate workflows", runner: validationRunner, condition: dispatch("validate"),
			reason: "Read workflow sources and file issues for validation findings.", permissions: []jobEntry{{"contents", "read"}, {"issues", "write"}}}
		s.setupCLI(&j)
		step := s.script("Validate workflows and file issue on findings", "run_validate_workflows", maintenanceToken)
		step.SetEnv("GH_AW_CMD_PREFIX", prefix)
		j.add(step)
		jobs = append(jobs, j)
	}
	return jobs
}

func (s maintenanceSteps) labelJobs(runner string, disabled func(string) bool) []maintenanceJob {
	var jobs []maintenanceJob
	add := func(j maintenanceJob, step actions.ActionStep) {
		j.runner = runner
		j.add(workflowyaml.ActionsFolderCheckoutStep(s.resolver))
		j.add(s.setup)
		j.add(s.admin("check_permissions"))
		step.If = actions.Context("steps.check_permissions.outcome == 'success'")
		j.add(step)
		jobs = append(jobs, j)
	}
	if !disabled("label_disable_agentic_workflow") {
		add(maintenanceJob{id: "label_disable_agentic_workflow", name: "Disable agentic workflow by label",
			condition:   conditions.RenderCondition(buildLabeledDisableCondition()),
			reason:      "Label requests disable workflow runs and update the requesting issue.",
			permissions: []jobEntry{{"actions", "write"}, {"contents", "read"}, {"issues", "write"}}},
			s.script("Disable agentic workflow", "disable_agentic_workflow", maintenanceToken))
	}
	if !disabled("label_apply_safe_outputs") {
		add(maintenanceJob{id: "label_apply_safe_outputs", name: "Apply safe outputs by label",
			condition: conditions.RenderCondition(buildLabeledApplySafeOutputsCondition()),
			reason:    "Applying safe outputs can update each supported repository resource.", permissions: replayPermissions},
			s.replay("Apply safe outputs from referenced run", "label_apply_safe_outputs"))
	}
	return jobs
}

func (s maintenanceSteps) compileJob(runner, token string) maintenanceJob {
	j := maintenanceJob{id: "compile-workflows", name: "Compile workflows", runner: runner,
		condition:   conditions.RenderCondition(buildNotForkAndScheduled()),
		concurrency: "${{ github.workflow }}-compile-workflows-${{ github.repository }}",
		reason:      "Detect drift by reading sources and open a tracking issue when necessary.",
		permissions: []jobEntry{{"contents", "read"}, {"issues", "write"}}}
	checkout := workflowyaml.RepositoryCheckoutStep(s.resolver)
	checkout.Uses = s.pin("actions/checkout")
	j.add(checkout)
	for _, step := range s.cli() {
		j.add(step)
	}
	prefix := getCLICmdPrefix(s.mode)
	j.add(actions.RunStep{StepOptions: actions.StepOptions{Name: "Pre-compile validation"}, Run: prefix + " compile --validate --no-emit --verbose\necho \"✓ Pre-compile validation passed\"\n"})
	j.add(actions.RunStep{StepOptions: actions.StepOptions{Name: "Compile workflows"}, Run: prefix + " compile --validate --verbose\necho \"✓ All workflows compiled successfully\"\n"})
	j.add(s.setup)
	input := ""
	if token != "" {
		input = "${{ env.GH_AW_MAINTENANCE_GITHUB_TOKEN }}"
	}
	check := s.script("Check for out-of-sync workflows and create issue or pull request if needed", "check_workflow_recompile_needed", input)
	if token != "" {
		check.SetEnv("GH_AW_MAINTENANCE_GITHUB_TOKEN", actions.Literal(token))
	}
	j.add(check)
	return j
}

func (s maintenanceSteps) secretJob(runner string, orgBilling bool) maintenanceJob {
	j := maintenanceJob{id: "secret-validation", name: "Validate secrets", runner: runner,
		condition:   conditions.RenderCondition(buildNotForkAndScheduleOnly()),
		reason:      "Read repository scripts to check configured integration secrets without write access.",
		permissions: []jobEntry{{"contents", "read"}}}
	j.add(workflowyaml.ActionsFolderCheckoutStep(s.resolver))
	node := actions.ActionStep{Uses: actionrefs.CachedPin("actions/setup-node", s.resolver)}
	node.Name = "Setup Node.js"
	node.SetWith("node-version", actions.Literal("22"))
	j.add(node)
	j.add(s.setup)
	check := s.script("Validate Secrets", "validate_secrets", "")
	check.Before = map[string]string{"env.GH_AW_GITHUB_TOKEN": "GitHub tokens", "env.ANTHROPIC_API_KEY": "AI Engine API keys", "env.NOTION_API_TOKEN": "Integration tokens"}
	for _, key := range []string{"GH_AW_GITHUB_TOKEN", "GH_AW_GITHUB_MCP_SERVER_TOKEN", "GH_AW_PROJECT_GITHUB_TOKEN", "GH_AW_COPILOT_TOKEN"} {
		check.SetEnv(key, actions.Secret(key))
	}
	if orgBilling {
		check.SetEnv("GH_AW_COPILOT_ORG_BILLING", actions.Literal("true"))
	}
	for _, key := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "BRAVE_API_KEY", "NOTION_API_TOKEN"} {
		check.SetEnv(key, actions.Secret(key))
	}
	j.add(check)
	upload := actions.ActionStep{Uses: s.pin("actions/upload-artifact")}
	upload.Name, upload.If = "Upload secret validation report", actions.Context("always()")
	upload.SetWith("name", actions.Literal("secret-validation-report"))
	upload.SetWith("path", actions.Literal("secret-validation-report.md"))
	upload.SetWith("retention-days", actions.Number(30))
	upload.SetWith("if-no-files-found", actions.Literal("warn"))
	j.add(upload)
	return j
}
