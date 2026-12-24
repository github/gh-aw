package maintenance

import (
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func indentReportScript(script string) string {
	return "            " + strings.ReplaceAll(strings.TrimSuffix(script, "\n"), "\n", "\n            ") + "\n"
}

// activityReportReadScript is the github-script prelude that reads the generated
// activity report markdown into `reportBody`, returning early when it is unusable.
const activityReportReadScript = `const fs = require('node:fs');
const reportPath = './.cache/gh-aw/activity-report-logs/report.md';
if (!fs.existsSync(reportPath)) {
  core.warning('Activity report markdown not found at ' + reportPath + '; skipping issue creation.');
  return;
}
let reportBody = '';
try {
  reportBody = fs.readFileSync(reportPath, 'utf8').trim();
} catch (error) {
  core.warning('Failed to read activity report markdown at ' + reportPath + ': ' + error.message);
  return;
}
if (!reportBody) {
  core.warning('Activity report markdown is empty at ' + reportPath + '; skipping issue creation.');
  return;
}
`

// activityReportBodyScript builds the issue `body` from `repoSlug` and `reportBody`.
const activityReportBodyScript = `const body = [
  '### Agentic workflow activity report',
  '',
  'Repository: ' + repoSlug,
  'Generated at: ' + new Date().toISOString(),
  '',
  reportBody,
].join('\n');
`

// activityReportSaveCacheStep returns the step that saves the activity report logs cache.
func activityReportSaveCacheStep(resolver actionpins.SHAResolver) string {
	return `      - name: Save activity report logs cache
        if: ${{ always() }}
        uses: ` + actionrefs.CachedPin("actions/cache/save", resolver) + `
        with:
          path: ./.cache/gh-aw/activity-report-logs
          key: ${{ steps.activity_report_logs_cache.outputs.cache-primary-key }}
`
}

func (s maintenanceSteps) reportJob(runner, id, operation string, timeout int) maintenanceJob {
	name := strings.ReplaceAll(id, "_", " ")
	j := maintenanceJob{id: id, name: name, runner: runner, timeout: timeout,
		condition:   conditions.RenderCondition(buildDispatchOperationCondition(operation)),
		reason:      "Read workflow logs and create the resulting report issue.",
		permissions: []jobEntry{{"actions", "read"}, {"contents", "read"}, {"issues", "write"}}}
	s.setupCLI(&j)
	path := "./.cache/gh-aw/activity-report-logs"
	if operation == "forecast" {
		path = "./.github/aw/logs"
	}
	key := "${{ runner.os }}-" + strings.ReplaceAll(id, "_", "-") + "-logs-"
	fullKey := key + "${{ github.repository }}-${{ github.ref_name }}-${{ github.run_id }}"
	restore := actions.ActionStep{Uses: s.pin("actions/cache/restore")}
	restore.Name, restore.ID = "Restore "+name+" logs cache", actions.StepID(id+"_logs_cache")
	restore.SetWith("path", actions.Literal(path))
	restore.SetWith("key", actions.Literal(fullKey))
	restore.SetWith("restore-keys", actions.Literal(key+"${{ github.repository }}-\n"+key+"\n"))
	run := actions.RunStep{Shell: "bash"}
	run.SetEnv("GH_TOKEN", actions.Literal(maintenanceToken))
	run.SetEnv("GH_AW_CMD_PREFIX", actions.Literal(getCLICmdPrefix(s.mode)))
	save := actions.ActionStep{}
	save.Name, save.If = "Save "+name+" logs cache", actions.Context("always()")
	save.SetWith("path", actions.Literal(path))
	if operation == "activity_report" {
		run.Name, run.TimeoutMinutes, run.Run = "Download activity report logs", 20, activityDownload
		j.add(restore, run)
		save.Uses = actionrefs.CachedPin("actions/cache/save", s.resolver)
		save.SetWith("key", actions.Literal("${{ steps.activity_report_logs_cache.outputs.cache-primary-key }}"))
		j.add(save)
		issue := actions.ActionStep{Uses: actionrefs.CachedPin("actions/github-script", s.resolver)}
		issue.Name = "Generate activity report issue"
		issue.SetWith("github-token", actions.Literal(maintenanceToken))
		issue.SetWith("script", actions.Literal(activityIssueScript))
		j.add(issue)
		return j
	}
	j.add(restore)
	run.Name, run.ID, run.TimeoutMinutes, run.Run = "Generate forecast report", "generate_forecast_report", 30, forecastRun
	j.add(run)
	j.add(actions.RunStep{StepOptions: actions.StepOptions{Name: "Debug forecast logs folder", If: actions.Context("always()")}, Shell: "bash", Run: forecastDebug})
	save.Uses = s.pin("actions/cache/save")
	save.SetWith("key", actions.Literal(fullKey))
	j.add(save)
	issue := s.script("Generate forecast issue", "create_forecast_issue", maintenanceToken)
	issue.If = actions.Context("always()")
	issue.SetEnv("FORECAST_STEP_OUTCOME", actions.Literal("${{ steps.generate_forecast_report.outcome }}"))
	j.add(issue)
	return j
}

const activityDownload = `${GH_AW_CMD_PREFIX} logs \
  --repo "$GITHUB_REPOSITORY" \
  --start-date -1w \
  --count 500 \
  --output ./.cache/gh-aw/activity-report-logs \
  --format markdown \
  --report-file ./.cache/gh-aw/activity-report-logs/report.md
`

const forecastRun = `mkdir -p ./.cache/gh-aw/forecast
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
`

const forecastDebug = `if [ ! -d ./.github/aw/logs ]; then
  echo "Logs directory not found: ./.github/aw/logs"
  exit 0
fi
echo "Files under ./.github/aw/logs:"
find ./.github/aw/logs -type f | sort
`

const activityIssueScript = activityReportReadScript + `const repoSlug = context.repo.owner + '/' + context.repo.repo;
` + activityReportBodyScript + `            const createdIssue = await github.rest.issues.create({
  owner: context.repo.owner,
  repo: context.repo.repo,
  title: '[aw] agentic status report',
  body,
  labels: [process.env.GH_AW_ISSUE_LABEL || 'agentic-workflows'],
});
core.info('Created issue #' + createdIssue.data.number + ': ' + createdIssue.data.html_url);
`
