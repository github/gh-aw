package workflow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

func writeMaintenanceConditionalActionsCheckoutStep(b *strings.Builder, opts buildMaintenanceWorkflowYAMLOptions) {
	writeConditionalActionsCheckoutStep(b, opts.actionMode, []string{"actions"})
}

// writeWorkQueueActionsCheckoutStep is the conditional actions checkout of a generated
// job that runs queue steps: in dev mode it also checks out the gh-aw CLI sources.
func writeWorkQueueActionsCheckoutStep(b *strings.Builder, actionMode ActionMode) {
	directories := []string{"actions"}
	if actionMode == ActionModeDev {
		directories = workQueueCLISourceDirectories
	}
	writeConditionalActionsCheckoutStep(b, actionMode, directories)
}

func writeConditionalActionsCheckoutStep(b *strings.Builder, actionMode ActionMode, directories []string) {
	if actionMode != ActionModeDev && actionMode != ActionModeScript {
		return
	}
	b.WriteString(`      - name: Checkout actions folder
        uses: ` + getActionPin("actions/checkout") + `
        with:
          sparse-checkout: |
`)
	for _, directory := range directories {
		b.WriteString("            " + directory + "\n")
	}
	b.WriteString(`          clean: false
          persist-credentials: false

`)
}

func writeMaintenanceActionsFolderCheckoutStep(b *strings.Builder) {
	b.WriteString(`      - name: Checkout actions folder
        uses: ` + getActionPin("actions/checkout") + `
        with:
          sparse-checkout: |
            actions
          clean: false
          persist-credentials: false

`)
}

func writeMaintenanceRepositoryCheckoutStep(b *strings.Builder) {
	b.WriteString(`      - name: Checkout repository
        uses: ` + getActionPin("actions/checkout") + `
        with:
          persist-credentials: false

`)
}

func writeMaintenanceSetupScriptsStep(b *strings.Builder, setupActionRef string) {
	b.WriteString(`      - name: Setup Scripts
        uses: ` + setupActionRef + `
        with:
          destination: ${{ runner.temp }}/gh-aw/actions

`)
}

func writeMaintenanceAdminPermissionsStep(b *strings.Builder, opts buildMaintenanceWorkflowYAMLOptions, id string) {
	b.WriteString("      - name: Check admin/maintainer permissions\n")
	if id != "" {
		b.WriteString("        id: " + id + "\n")
	}
	b.WriteString(`        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/check_team_member.cjs');
            await main();

`)
}

// maintenanceActionPinValidator records invalid pins while jobs are built so that
// resolver fallback behavior cannot hide validation errors at the YAML boundary.
type maintenanceActionPinValidator struct {
	resolver SHAResolver
	err      error
}

func (v *maintenanceActionPinValidator) ResolveSHA(ctx context.Context, repo, version string) (string, error) {
	sha, err := v.resolver.ResolveSHA(ctx, repo, version)
	if err == nil && v.err == nil {
		if validationErr := validateYAMLActionPin(sha); validationErr != nil {
			v.err = fmt.Errorf("maintenance action %s: %w", repo, validationErr)
		}
	}
	return sha, err
}

func validateYAMLActionPin(actionPin string) error {
	if strings.IndexFunc(actionPin, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\t') || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return errors.New("invalid action pin: unsupported control character or line separator")
	}
	if strings.Contains(actionPin, "${{") {
		return errors.New("invalid action pin: GitHub Actions expressions are not allowed")
	}
	return nil
}

func quoteYAMLActionPin(actionPin string) (string, error) {
	if err := validateYAMLActionPin(actionPin); err != nil {
		return "", err
	}
	actionRef, version, hasVersion := strings.Cut(actionPin, " # ")
	quotedActionRef := "'" + escapeYAMLSingleQuoted(actionRef) + "'"
	if hasVersion {
		return quotedActionRef + " # " + version, nil
	}
	return quotedActionRef, nil
}

func writeMaintenanceCloseExpiredJobYAML(b *strings.Builder, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef, jobName, permissionLine, stepName, scriptName string) {
	b.WriteString(`  ` + jobName + `:
    name: ` + stepName + `
    if: ${{ ` + RenderCondition(buildNotForkAndScheduleOnly()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Closing expired resources requires write access to this resource type only.
    permissions:
      ` + permissionLine + `
    steps:
`)
	writeMaintenanceConditionalActionsCheckoutStep(b, opts)
	writeMaintenanceSetupScriptsStep(b, setupActionRef)
	b.WriteString(`      - name: ` + stepName + `
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        with:
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/` + scriptName + `.cjs');
            await main();
`)
}

func buildMaintenanceCloseExpiredJobs(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("close-expired-entities") {
		return ""
	}
	var b strings.Builder
	writeMaintenanceCloseExpiredJobYAML(&b, opts, setupActionRef, "close-expired-discussions", "discussions: write", "Close expired discussions", "close_expired_discussions")
	writeMaintenanceCloseExpiredJobYAML(&b, opts, setupActionRef, "close-expired-issues", "issues: write", "Close expired issues", "close_expired_issues")
	writeMaintenanceCloseExpiredJobYAML(&b, opts, setupActionRef, "close-expired-pull-requests", "pull-requests: write", "Close expired pull requests", "close_expired_pull_requests")
	return b.String()
}

func buildMaintenanceCleanupStaleSteeringIssuesJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("cleanup-stale-steering-issues") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  cleanup-stale-steering-issues:
    name: Cleanup stale steering issues
    if: ${{ ` + RenderCondition(BuildAnd(
		buildNotForkCondition(),
		BuildEventTypeEquals("schedule"),
	)) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Reading workflow runs and closing issues requires these permissions.
    permissions:
      actions: read
      issues: write
`)
	if opts.actionMode == ActionModeDev || opts.actionMode == ActionModeScript {
		b.WriteString("      contents: read\n")
	}
	b.WriteString("    steps:\n")
	writeMaintenanceConditionalActionsCheckoutStep(&b, opts)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	b.WriteString(`      - name: Close stale steering issues
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        with:
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/cleanup_stale_steering_issues.cjs');
            await main();
`)
	return b.String()
}

func buildMaintenanceCleanupCacheJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("cleanup-cache-memory") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  cleanup-cache-memory:
    name: Cleanup cache memory
    if: ${{ ` + RenderCondition(buildNotForkAndScheduleOnlyOrOperation("clean_cache_memories")) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Removing obsolete Actions caches requires actions: write.
    permissions:
      actions: write
    steps:
`)
	writeMaintenanceConditionalActionsCheckoutStep(&b, opts)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	b.WriteString(`      - name: Cleanup outdated cache-memory entries
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        with:
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/cleanup_cache_memory.cjs');
            await main();
`)
	return b.String()
}

func buildMaintenanceRunOperationJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("run_operation") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  run_operation:
    name: Run maintenance operation
    if: ${{ ` + RenderCondition(buildRunOperationCondition(maintenanceRunOperationExclusions(opts)...)) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Updates, upgrades, and workflow enable/disable operations need repository write access.
    permissions:
      actions: write
      contents: write
      pull-requests: write
    outputs:
      operation: ${{ steps.record.outputs.operation }}
    steps:
`)
	writeMaintenanceRepositoryCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(`      - name: Run operation
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          GH_AW_OPERATION: ${{ inputs.operation }}
          GH_AW_CMD_PREFIX: ` + getCLICmdPrefix(opts.actionMode) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/run_operation_update_upgrade.cjs');
            await main();

      - name: Record outputs
        id: record
        env:
          GH_AW_OPERATION: ${{ inputs.operation }}
        run: echo "operation=$GH_AW_OPERATION" >> "$GITHUB_OUTPUT"
`)
	return b.String()
}

// maintenanceRunOperationExclusions lists operations handled by dedicated jobs rather than run_operation.
func maintenanceRunOperationExclusions(opts buildMaintenanceWorkflowYAMLOptions) []string {
	excluded := []string{"safe_outputs", "create_labels", "activity_report", "close_agentic_workflows_issues", "clean_cache_memories", "update_pull_request_branches", "validate", "forecast"}
	if len(opts.compactionLedgers) > 0 {
		excluded = append(excluded, maintenanceCompactLedgerOperation)
	}
	return excluded
}

func buildMaintenanceUpdatePRBranchesJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("update_pull_request_branches") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  update_pull_request_branches:
    name: Update pull request branches
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition("update_pull_request_branches")) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Branch updates may write commits and update pull requests.
    permissions:
      contents: write
      pull-requests: write
    steps:
`)
	writeMaintenanceConditionalActionsCheckoutStep(&b, opts)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(`      - name: Update pull request branches
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/update_pull_request_branches.cjs');
            await main();
`)
	return b.String()
}

func buildMaintenanceApplySafeOutputsJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("apply_safe_outputs") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  apply_safe_outputs:
    name: Apply safe outputs
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition("safe_outputs")) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Replay can create or update any supported safe-output resource.
    permissions:
      actions: read
      contents: write
      discussions: write
      issues: write
      pull-requests: write
    outputs:
      run_url: ${{ steps.record.outputs.run_url }}
    steps:
`)
	writeMaintenanceActionsFolderCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(`      - name: Apply Safe Outputs
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}
          GH_AW_WORKFLOW_ID: "agentics-maintenance"
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          GH_AW_RUN_URL: ${{ inputs.run_url }}
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/apply_safe_outputs_replay.cjs');
            await main();

      - name: Record outputs
        id: record
        env:
          GH_AW_RUN_URL: ${{ inputs.run_url }}
        run: echo "run_url=$GH_AW_RUN_URL" >> "$GITHUB_OUTPUT"
`)
	return b.String()
}

func buildMaintenanceCreateLabelsJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("create_labels") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  create_labels:
    name: Create labels
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition("create_labels")) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Creating repository labels uses the issues API.
    permissions:
      contents: read
      issues: write
    steps:
`)
	writeMaintenanceRepositoryCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(`      - name: Create missing labels
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_AW_CMD_PREFIX: ` + getCLICmdPrefix(opts.actionMode) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/create_labels.cjs');
            await main();
`)
	return b.String()
}

func writeMaintenanceIssueReportJobPrefix(b *strings.Builder, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef, jobName, operation string, timeoutMinutes int) {
	b.WriteString(`
  ` + jobName + `:
    name: ` + strings.ReplaceAll(jobName, "_", " ") + `
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition(operation)) + ` }}
    runs-on: ` + opts.runsOnValue + `
    timeout-minutes: ` + strconv.Itoa(timeoutMinutes) + `
    # Read workflow logs and create the resulting report issue.
    permissions:
      actions: read
      contents: read
      issues: write
    steps:
`)
	writeMaintenanceRepositoryCheckoutStep(b)
	writeMaintenanceSetupScriptsStep(b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(b, opts, "")
}

func buildMaintenanceActivityReportJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("activity_report") {
		return ""
	}
	var b strings.Builder
	writeMaintenanceIssueReportJobPrefix(&b, opts, setupActionRef, "activity_report", "activity_report", 120)
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(buildMaintenanceActivityReportCacheAndDownloadSteps(opts))
	b.WriteString(buildMaintenanceActivityReportIssueStep(opts.resolver))
	return b.String()
}

// buildMaintenanceActivityReportCacheAndDownloadSteps returns the cache-restore, download, and cache-save steps.
func buildMaintenanceActivityReportCacheAndDownloadSteps(opts buildMaintenanceWorkflowYAMLOptions) string {
	return `      - name: Restore activity report logs cache
        id: activity_report_logs_cache
        uses: ` + getActionPin("actions/cache/restore") + `
        with:
          path: ./.cache/gh-aw/activity-report-logs
          key: ${{ runner.os }}-activity-report-logs-${{ github.repository }}-${{ github.ref_name }}-${{ github.run_id }}
          restore-keys: |
            ${{ runner.os }}-activity-report-logs-${{ github.repository }}-
            ${{ runner.os }}-activity-report-logs-
      - name: Download activity report logs
        timeout-minutes: 20
        shell: bash
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          GH_AW_CMD_PREFIX: ` + getCLICmdPrefix(opts.actionMode) + `
        run: |
          ${GH_AW_CMD_PREFIX} logs \
            --repo "$GITHUB_REPOSITORY" \
            --start-date -1w \
            --count 500 \
            --output ./.cache/gh-aw/activity-report-logs \
            --format markdown \
            --report-file ./.cache/gh-aw/activity-report-logs/report.md

` + activityReportSaveCacheStep() + `
`
}

// buildMaintenanceActivityReportIssueStep returns the "Generate activity report issue" step.
func buildMaintenanceActivityReportIssueStep(resolver SHAResolver) string {
	return `      - name: Generate activity report issue
        uses: ` + getCachedActionPinFromResolver("actions/github-script", resolver) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
` + activityReportReadScript + `            const repoSlug = context.repo.owner + '/' + context.repo.repo;
` + activityReportBodyScript + `            const createdIssue = await github.rest.issues.create({
              owner: context.repo.owner,
              repo: context.repo.repo,
              title: '[aw] agentic status report',
              body,
              labels: [process.env.GH_AW_ISSUE_LABEL || 'agentic-workflows'],
            });
            core.info('Created issue #' + createdIssue.data.number + ': ' + createdIssue.data.html_url);
`
}

func buildMaintenanceForecastReportJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("forecast_report") {
		return ""
	}
	var b strings.Builder
	writeMaintenanceIssueReportJobPrefix(&b, opts, setupActionRef, "forecast_report", "forecast", 60)
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(buildMaintenanceForecastRunSteps(opts))
	b.WriteString(buildMaintenanceForecastIssueStep(opts.resolver))
	return b.String()
}

// buildMaintenanceForecastRunSteps returns the cache-restore, run, debug, and cache-save steps.
func buildMaintenanceForecastRunSteps(opts buildMaintenanceWorkflowYAMLOptions) string {
	return `      - name: Restore forecast report logs cache
        id: forecast_report_logs_cache
        uses: ` + getActionPin("actions/cache/restore") + `
        with:
          path: ./.github/aw/logs
          key: ${{ runner.os }}-forecast-report-logs-${{ github.repository }}-${{ github.ref_name }}-${{ github.run_id }}
          restore-keys: |
            ${{ runner.os }}-forecast-report-logs-${{ github.repository }}-
            ${{ runner.os }}-forecast-report-logs-

      - name: Generate forecast report
        id: generate_forecast_report
        timeout-minutes: 30
        shell: bash
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          GH_AW_CMD_PREFIX: ` + getCLICmdPrefix(opts.actionMode) + `
        run: |
          mkdir -p ./.cache/gh-aw/forecast
          set +e
          ${GH_AW_CMD_PREFIX} forecast --repo "$GITHUB_REPOSITORY" --timeout 30 --verbose --json > ./.cache/gh-aw/forecast/report.json
          forecast_exit_code=$?
          set -e
          if [ "${forecast_exit_code}" -eq 124 ]; then
            echo '{"outcome":"timeout","message":"Forecast computation timed out after 30 minutes."}' > ./.cache/gh-aw/forecast/error.json
            echo "::error::Forecast computation timed out after 30 minutes."
            exit 1
          fi
          if [ "${forecast_exit_code}" -ne 0 ]; then
            echo '{"outcome":"error","message":"Forecast computation failed before producing a report."}' > ./.cache/gh-aw/forecast/error.json
            echo "::error::Forecast computation failed with exit code ${forecast_exit_code}."
            exit 1
          fi

      - name: Debug forecast logs folder
        if: ${{ always() }}
        shell: bash
        run: |
          if [ ! -d ./.github/aw/logs ]; then
            echo "Logs directory not found: ./.github/aw/logs"
            exit 0
          fi
          echo "Files under ./.github/aw/logs:"
          find ./.github/aw/logs -type f | sort

      - name: Save forecast report logs cache
        if: ${{ always() }}
        uses: ` + getActionPin("actions/cache/save") + `
        with:
          path: ./.github/aw/logs
          key: ${{ runner.os }}-forecast-report-logs-${{ github.repository }}-${{ github.ref_name }}-${{ github.run_id }}

`
}

// buildMaintenanceForecastIssueStep returns the "Generate forecast issue" step.
func buildMaintenanceForecastIssueStep(resolver SHAResolver) string {
	return `      - name: Generate forecast issue
        if: ${{ always() }}
        uses: ` + getCachedActionPinFromResolver("actions/github-script", resolver) + `
        env:
          FORECAST_STEP_OUTCOME: ${{ steps.generate_forecast_report.outcome }}
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/create_forecast_issue.cjs');
            await main();
`
}

func buildMaintenanceCloseIssuesJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("close_agentic_workflows_issues") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  close_agentic_workflows_issues:
    name: Close agentic workflows issues
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition("close_agentic_workflows_issues")) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Closing no-repro issues requires issues: write.
    permissions:
      issues: write
    steps:
`)
	writeMaintenanceConditionalActionsCheckoutStep(&b, opts)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(`      - name: Close no-repro agentic-workflows issues
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/close_agentic_workflows_issues.cjs');
            await main();
`)
	return b.String()
}

func buildMaintenanceValidateWorkflowsJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.maintenanceConfig.IsJobDisabled("validate_workflows") {
		return ""
	}
	var b strings.Builder
	b.WriteString(`
  validate_workflows:
    name: Validate workflows
    if: ${{ ` + RenderCondition(buildDispatchOperationCondition("validate")) + ` }}
    runs-on: ` + FormatRunsOn(opts.configuredRunsOn, "ubuntu-latest") + `
    # Read workflow sources and file issues for validation findings.
    permissions:
      contents: read
      issues: write
    steps:
`)
	writeMaintenanceRepositoryCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "")
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(`      - name: Validate workflows and file issue on findings
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_AW_CMD_PREFIX: ` + getCLICmdPrefix(opts.actionMode) + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/run_validate_workflows.cjs');
            await main();
`)
	return b.String()
}

func buildMaintenanceLabelDisableJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) (string, error) {
	actionPin, err := quoteYAMLActionPin(getCachedActionPinFromResolver("actions/github-script", opts.resolver))
	if err != nil {
		return "", fmt.Errorf("label_disable_agentic_workflow: %w", err)
	}
	var b strings.Builder
	b.WriteString(`
  label_disable_agentic_workflow:
    name: Disable agentic workflow by label
    if: ${{ ` + RenderCondition(buildLabeledDisableCondition()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Label requests disable workflow runs and update the requesting issue.
    permissions:
      actions: write
      contents: read
      issues: write
    steps:
`)
	writeMaintenanceActionsFolderCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "check_permissions")
	b.WriteString(`      - name: Disable agentic workflow
        if: ${{ steps.check_permissions.outcome == 'success' }}
        uses: ` + actionPin + `
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/disable_agentic_workflow.cjs');
            await main();
`)
	return b.String(), nil
}

func buildMaintenanceLabelApplySafeOutputsJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) (string, error) {
	actionPin, err := quoteYAMLActionPin(getCachedActionPinFromResolver("actions/github-script", opts.resolver))
	if err != nil {
		return "", fmt.Errorf("label_apply_safe_outputs: %w", err)
	}
	var b strings.Builder
	b.WriteString(`
  label_apply_safe_outputs:
    name: Apply safe outputs by label
    if: ${{ ` + RenderCondition(buildLabeledApplySafeOutputsCondition()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Applying safe outputs can update each supported repository resource.
    permissions:
      actions: read
      contents: write
      discussions: write
      issues: write
      pull-requests: write
    steps:
`)
	writeMaintenanceActionsFolderCheckoutStep(&b)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceAdminPermissionsStep(&b, opts, "check_permissions")
	b.WriteString(`      - name: Apply safe outputs from referenced run
        if: ${{ steps.check_permissions.outcome == 'success' }}
        uses: ` + actionPin + `
        env:
          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}
          GH_AW_WORKFLOW_ID: "agentics-maintenance"
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/label_apply_safe_outputs.cjs');
            await main();
`)
	return b.String(), nil
}

func buildMaintenanceLabelTriggeredJobs(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) (string, error) {
	labelDisableJobEnabled := !opts.disableLabelTrigger && !opts.maintenanceConfig.IsJobDisabled("label_disable_agentic_workflow")
	labelApplySafeOutputsJobEnabled := !opts.disableLabelTrigger && !opts.maintenanceConfig.IsJobDisabled("label_apply_safe_outputs")
	if !labelDisableJobEnabled && !labelApplySafeOutputsJobEnabled {
		return "", nil
	}
	var b strings.Builder
	if labelDisableJobEnabled {
		job, err := buildMaintenanceLabelDisableJob(opts, setupActionRef)
		if err != nil {
			return "", err
		}
		b.WriteString(job)
	}
	if labelApplySafeOutputsJobEnabled {
		job, err := buildMaintenanceLabelApplySafeOutputsJob(opts, setupActionRef)
		if err != nil {
			return "", err
		}
		b.WriteString(job)
	}
	return b.String(), nil
}

func writeMaintenanceCompileWorkflowsTokenStep(b *strings.Builder, opts buildMaintenanceWorkflowYAMLOptions) {
	b.WriteString(`      - name: Check for out-of-sync workflows and create issue or pull request if needed
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
`)
	if opts.compileGitHubToken != "" {
		b.WriteString("        env:\n")
		writeYAMLEnv(b, "          ", "GH_AW_MAINTENANCE_GITHUB_TOKEN", opts.compileGitHubToken)
	}
	b.WriteString(`        with:
`)
	if opts.compileGitHubToken != "" {
		b.WriteString(`          github-token: ${{ env.GH_AW_MAINTENANCE_GITHUB_TOKEN }}
`)
	}
	b.WriteString(`          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/check_workflow_recompile_needed.cjs');
            await main();
`)
}

func buildMaintenanceCompileWorkflowsJob(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	var b strings.Builder
	b.WriteString(`
  compile-workflows:
    name: Compile workflows
    if: ${{ ` + RenderCondition(buildNotForkAndScheduled()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    concurrency:
      group: ${{ github.workflow }}-compile-workflows-${{ github.repository }}
      cancel-in-progress: true
    # Detect drift by reading sources and open a tracking issue when necessary.
    permissions:
      contents: read
      issues: write
    steps:
      - name: Checkout repository
        uses: ` + getActionPin("actions/checkout") + `
        with:
          persist-credentials: false

`)
	b.WriteString(generateInstallCLISteps(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver))
	b.WriteString(`      - name: Pre-compile validation
        run: |
          ` + getCLICmdPrefix(opts.actionMode) + ` compile --validate --no-emit --verbose
          echo "✓ Pre-compile validation passed"

      - name: Compile workflows
        run: |
          ` + getCLICmdPrefix(opts.actionMode) + ` compile --validate --verbose
          echo "✓ All workflows compiled successfully"

`)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	writeMaintenanceCompileWorkflowsTokenStep(&b, opts)
	return b.String()
}

func buildMaintenanceSecretValidationJob(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	copilotOrgBillingLine := ""
	if opts.copilotOrgBilling {
		maintenanceWorkflowYAMLLog.Print("Copilot org billing mode detected: adding GH_AW_COPILOT_ORG_BILLING=true to secret-validation step")
		copilotOrgBillingLine = `          GH_AW_COPILOT_ORG_BILLING: "true"
`
	}
	var b strings.Builder
	b.WriteString(`
  secret-validation:
    name: Validate secrets
    if: ${{ ` + RenderCondition(buildNotForkAndScheduleOnly()) + ` }}
    runs-on: ` + opts.runsOnValue + `
    # Read repository scripts to check configured integration secrets without write access.
    permissions:
      contents: read
    steps:
`)
	writeMaintenanceActionsFolderCheckoutStep(&b)
	b.WriteString(`      - name: Setup Node.js
        uses: ` + getCachedActionPinFromResolver("actions/setup-node", opts.resolver) + `
        with:
          node-version: '22'

`)
	writeMaintenanceSetupScriptsStep(&b, setupActionRef)
	b.WriteString(`      - name: Validate Secrets
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          # GitHub tokens
          GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}
          GH_AW_GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN }}
          GH_AW_PROJECT_GITHUB_TOKEN: ${{ secrets.GH_AW_PROJECT_GITHUB_TOKEN }}
          GH_AW_COPILOT_TOKEN: ${{ secrets.GH_AW_COPILOT_TOKEN }}
` + copilotOrgBillingLine + `          # AI Engine API keys
          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}
          OPENAI_API_KEY: ${{ secrets.OPENAI_API_KEY }}
          BRAVE_API_KEY: ${{ secrets.BRAVE_API_KEY }}
          # Integration tokens
          NOTION_API_TOKEN: ${{ secrets.NOTION_API_TOKEN }}
        with:
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/validate_secrets.cjs');
            await main();

      - name: Upload secret validation report
        if: always()
        uses: ` + getActionPin("actions/upload-artifact") + `
        with:
          name: secret-validation-report
          path: secret-validation-report.md
          retention-days: 30
          if-no-files-found: warn
`)
	return b.String()
}

func buildMaintenanceDevOnlyJobs(ctx context.Context, opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) string {
	if opts.actionMode != ActionModeDev {
		return ""
	}
	maintenanceWorkflowYAMLLog.Printf("Adding dev-only jobs: compile-workflows and secret-validation")
	return buildMaintenanceCompileWorkflowsJob(ctx, opts, setupActionRef) + buildMaintenanceSecretValidationJob(opts, setupActionRef)
}
