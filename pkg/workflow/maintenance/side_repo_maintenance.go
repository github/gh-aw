package maintenance

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

//go:embed assets/side_repo_maintenance_header.md
var sideRepoMaintenanceHeaderTemplate string

// SideRepoTarget represents a target repository inferred from a checkout block
// with current: true in a compiled workflow. It is used to generate a
// side-repo-specific agentics-maintenance workflow.
type SideRepoTarget struct {
	// Repository is the static owner/repo slug of the target (e.g. "my-org/main-repo").
	// Expression-based repositories (containing "${{") are excluded.
	Repository string

	// GitHubToken is the token expression used to authenticate against the target
	// repository, e.g. "${{ secrets.GH_AW_MAIN_REPO_TOKEN }}". Empty when the
	// checkout config does not specify a custom token.
	// Mutually exclusive with GitHubApp.
	GitHubToken string

	// GitHubApp carries the GitHub App authentication config discovered from the
	// source checkout. When set, each cross-repo maintenance job gets a
	// create-github-app-token mint step and the minted token is used for all
	// github-token: inputs and GH_TOKEN: env vars.
	// Mutually exclusive with GitHubToken.
	GitHubApp *githubapp.Config
}

// sideRepoAppTokenStepID is the step ID used for the GitHub App token mint step
// emitted in each cross-repo maintenance job.
const sideRepoAppTokenStepID = "side-repo-app-token"

// sideRepoAppTokenRef is the GitHub Actions expression that references the minted
// token output from the sideRepoAppTokenStepID step.
const sideRepoAppTokenRef = "${{ steps." + sideRepoAppTokenStepID + ".outputs.token }}"

// sideRepoAuth accumulates authentication configuration for a single side-repo target.
// GitHubToken and GitHubApp are mutually exclusive (matching CheckoutConfig).
type sideRepoAuth struct {
	token     string
	githubApp *githubapp.Config
}

// CollectSideRepoTargets deduplicates the static current repositories already
// selected by summarizeMaintenance.
// When the same repository appears multiple times, a non-empty GitHubToken or a
// non-nil GitHubApp is preferred over an empty auth so that the generated workflow
// uses the custom token rather than falling back to GH_AW_GITHUB_TOKEN.
// The first-seen auth for a given repo is preserved; later occurrences only
// upgrade from "no auth" → "has auth" and never replace an existing auth choice.
func CollectSideRepoTargets(workflowDataList []Input) []SideRepoTarget {
	maintenanceLog.Printf("Scanning %d workflows for side-repo targets", len(workflowDataList))
	// Use a map to accumulate the best auth seen for each slug.
	// Order slice preserves first-seen repository discovery order for stable output;
	// auth may be upgraded from empty to a non-empty value from later occurrences.
	authByRepo := make(map[string]sideRepoAuth)
	var order []string
	for _, wd := range workflowDataList {
		for _, checkout := range wd.SideRepos {
			repo := checkout.Repository
			existing, seen := authByRepo[repo]
			if !seen {
				order = append(order, repo)
				authByRepo[repo] = sideRepoAuth{
					token:     checkout.GitHubToken,
					githubApp: checkout.GitHubApp,
				}
			} else if existing.token == "" && existing.githubApp == nil {
				// Upgrade from no-auth to any-auth from a later occurrence.
				if checkout.GitHubToken != "" || checkout.GitHubApp != nil {
					authByRepo[repo] = sideRepoAuth{
						token:     checkout.GitHubToken,
						githubApp: checkout.GitHubApp,
					}
				}
			} else if checkout.GitHubToken != "" || checkout.GitHubApp != nil {
				// A later occurrence provides auth, but an earlier one already set auth.
				// First-seen auth wins; log a notice so users can diagnose unexpected choices.
				maintenanceLog.Printf("Ignoring later auth for %s: first-seen auth (token=%t, app=%t) already recorded",
					repo, existing.token != "", existing.githubApp != nil)
			}
		}
	}
	targets := make([]SideRepoTarget, 0, len(order))
	for _, repo := range order {
		auth := authByRepo[repo]
		targets = append(targets, SideRepoTarget{
			Repository:  repo,
			GitHubToken: auth.token,
			GitHubApp:   auth.githubApp,
		})
	}
	maintenanceLog.Printf("Detected %d side-repo target(s) from checkout configs", len(targets))
	return targets
}

// effectiveSideRepoToken returns the GitHub token expression to use for the
// side-repo maintenance workflow. It prefers the token from the checkout config;
// when a GitHub App is configured it returns the minted token reference; when
// neither is set it falls back to a conventional secret name.
func effectiveSideRepoToken(checkout SideRepoTarget) string {
	if checkout.GitHubToken != "" && checkout.GitHubApp != nil {
		maintenanceLog.Printf("SideRepoTarget %s has both GitHubToken and GitHubApp configured; using explicit GitHubToken", checkout.Repository)
	}
	if checkout.GitHubToken != "" {
		return checkout.GitHubToken
	}
	if checkout.GitHubApp != nil {
		return sideRepoAppTokenRef
	}
	return "${{ secrets.GH_AW_GITHUB_TOKEN }}"
}

// SideRepoAppTokenMintSteps builds the steps for a
// create-github-app-token step to be inserted at the top of each cross-repo
// maintenance job. The step ID is sideRepoAppTokenStepID so the minted token is
// referenced via sideRepoAppTokenRef by subsequent steps in the same job.
func SideRepoAppTokenMintSteps(app *githubapp.Config, targetRepo string, resolver actionpins.SHAResolver) []actions.Step {
	return apptoken.Build(
		app,
		permissions.NewFromMap(map[permission.PermissionScope]permission.PermissionLevel{
			permission.PermissionActions:      permission.PermissionRead,
			permission.PermissionContents:     permission.PermissionWrite,
			permission.PermissionDiscussions:  permission.PermissionWrite,
			permission.PermissionIssues:       permission.PermissionWrite,
			permission.PermissionPullRequests: permission.PermissionWrite,
		}),
		apptoken.Options{
			FallbackRepoExpr: targetRepo, OwnerSourceRepository: targetRepo,
			Name: "Generate GitHub App token", ID: sideRepoAppTokenStepID,
		},
		func() string { return actionrefs.CachedPin(apptoken.Action, resolver) },
	)
}

// generateAllSideRepoMaintenanceWorkflowsOptions configures side-repo maintenance workflow generation.
type generateAllSideRepoMaintenanceWorkflowsOptions struct {
	build            workflowyaml.Build
	pinWarnings      map[string]struct{}
	workflowDataList []Input
	workflowDir      string
	version          string
	actionMode       actionrefs.ActionMode
	actionTag        string
	runsOnValue      string
	resolver         actionpins.SHAResolver
	hasExpires       bool
	minExpiresDays   int
	repoConfig       *repoconfig.RepoConfig
	noLogo           bool
}

// generateAllSideRepoMaintenanceWorkflows detects SideRepoOps targets and
// generates a per-target maintenance workflow for each unique static repository.
func generateAllSideRepoMaintenanceWorkflows(
	ctx context.Context,
	opts generateAllSideRepoMaintenanceWorkflowsOptions,
) error {
	targets := CollectSideRepoTargets(opts.workflowDataList)
	maintenanceLog.Printf("Generating maintenance workflows for %d side-repo target(s): hasExpires=%t, minExpiresDays=%d", len(targets), opts.hasExpires, opts.minExpiresDays)
	generatedFiles, err := generateSideRepoMaintenanceFiles(ctx, targets, opts)
	if err != nil {
		return err
	}
	return removeStaleSideRepoMaintenanceFiles(opts.workflowDir, generatedFiles)
}

func generateSideRepoMaintenanceFiles(ctx context.Context, targets []SideRepoTarget, opts generateAllSideRepoMaintenanceWorkflowsOptions) (map[string]struct{}, error) {
	generatedFiles := make(map[string]struct{})
	for _, target := range targets {
		slug := stringutil.SanitizeForFilename(target.Repository)
		filename := "agentics-maintenance-" + slug + ".yml"
		generatedFiles[filename] = struct{}{}
		outPath := filepath.Join(opts.workflowDir, filename)
		maintenanceLog.Printf("Generating side-repo maintenance workflow: %s → %s", target.Repository, filename)
		err := generateSideRepoMaintenanceWorkflow(ctx, generateSideRepoMaintenanceWorkflowOptions{
			build:          opts.build,
			target:         target,
			outPath:        outPath,
			version:        opts.version,
			actionMode:     opts.actionMode,
			actionTag:      opts.actionTag,
			runsOnValue:    opts.runsOnValue,
			resolver:       opts.resolver,
			hasExpires:     opts.hasExpires,
			minExpiresDays: opts.minExpiresDays,
			repoConfig:     opts.repoConfig,
			noLogo:         opts.noLogo,
			pinWarnings:    opts.pinWarnings,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to generate side-repo maintenance workflow for %s: %w", target.Repository, err)
		}
		fmt.Fprintf(os.Stderr, "  Generated side-repo maintenance workflow: %s\n", filename)
	}
	return generatedFiles, nil
}

func removeStaleSideRepoMaintenanceFiles(workflowDir string, generatedFiles map[string]struct{}) error {
	entries, err := os.ReadDir(workflowDir)
	if err != nil {
		return fmt.Errorf("failed to read workflow directory %s for stale side-repo maintenance workflow cleanup: %w", workflowDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !isSideRepoMaintenanceWorkflowFile(entry.Name()) || setutil.Contains(generatedFiles, entry.Name()) {
			continue
		}
		stalePath := filepath.Join(workflowDir, entry.Name())
		maintenanceLog.Printf("Removing stale side-repo maintenance workflow: %s", entry.Name())
		if err := os.Remove(stalePath); err != nil {
			return fmt.Errorf("failed to remove stale side-repo maintenance workflow %s: %w", stalePath, err)
		}
		fmt.Fprintf(os.Stderr, "  Removed stale side-repo maintenance workflow: %s\n", entry.Name())
	}
	return nil
}

func isSideRepoMaintenanceWorkflowFile(name string) bool {
	return strings.HasPrefix(name, "agentics-maintenance-") && strings.HasSuffix(name, ".yml")
}

// generateSideRepoMaintenanceWorkflowOptions configures generation of a single side-repo
// maintenance workflow.
type generateSideRepoMaintenanceWorkflowOptions struct {
	build          workflowyaml.Build
	pinWarnings    map[string]struct{}
	target         SideRepoTarget
	outPath        string
	version        string
	actionMode     actionrefs.ActionMode
	actionTag      string
	runsOnValue    string
	resolver       actionpins.SHAResolver
	hasExpires     bool
	minExpiresDays int
	repoConfig     *repoconfig.RepoConfig
	noLogo         bool
}

// generateSideRepoMaintenanceWorkflow generates a workflow_call-based maintenance
// workflow that targets an external repository detected via the SideRepoOps pattern.
// The generated workflow mirrors agentics-maintenance.yml but authenticates against
// the target repository using the token from the checkout config and sets
// GH_AW_TARGET_REPO_SLUG for all cross-repo operations.
func generateSideRepoMaintenanceWorkflow(
	ctx context.Context,
	opts generateSideRepoMaintenanceWorkflowOptions,
) error {
	pins := &actionrefs.PinValidator{Resolver: opts.resolver}
	if opts.resolver != nil {
		opts.resolver = pins
	}
	renderCtx := newSideRepoMaintenanceRenderContext(ctx, opts)
	content, err := buildSideRepoMaintenanceWorkflowYAML(renderCtx)
	if pins.Err != nil {
		return pins.Err
	}
	if err != nil {
		return fmt.Errorf("failed to finalize side-repo maintenance workflow YAML: %w", err)
	}
	content += workflowyaml.IssueLabelEnv(opts.repoConfig)
	if opts.repoConfig != nil {
		content, err = actionrefs.MapPinnedUsesInYAML(content, opts.repoConfig.ActionPins, opts.repoConfig.ActionPinPrefixes, opts.pinWarnings, opts.resolver)
		if err != nil {
			return err
		}
	}
	maintenanceLog.Printf("Writing side-repo maintenance workflow to %s", renderCtx.outPath)
	if err := os.WriteFile(renderCtx.outPath, []byte(content), constants.FilePermPublic); err != nil {
		return fmt.Errorf("failed to write side-repo maintenance workflow: %w", err)
	}
	return nil
}

type sideRepoMaintenanceRenderContext struct {
	build              workflowyaml.Build
	ctx                context.Context
	repoSlug           string
	token              string
	outPath            string
	version            string
	actionMode         actionrefs.ActionMode
	actionTag          string
	runsOnValue        string
	resolver           actionpins.SHAResolver
	hasExpires         bool
	minExpiresDays     int
	mintSteps          []actions.Step
	workloadFederation bool
	setupActionRef     string
	cronSchedule       string
	scheduleDesc       string
	formattedRunsOn    string
	noLogo             bool
}

func newSideRepoMaintenanceRenderContext(ctx context.Context, opts generateSideRepoMaintenanceWorkflowOptions) sideRepoMaintenanceRenderContext {
	renderCtx := sideRepoMaintenanceRenderContext{
		build:           opts.build,
		ctx:             ctx,
		repoSlug:        opts.target.Repository,
		token:           effectiveSideRepoToken(opts.target),
		outPath:         opts.outPath,
		version:         opts.version,
		actionMode:      opts.actionMode,
		actionTag:       opts.actionTag,
		runsOnValue:     opts.runsOnValue,
		resolver:        opts.resolver,
		hasExpires:      opts.hasExpires,
		minExpiresDays:  opts.minExpiresDays,
		setupActionRef:  actionrefs.Setup(ctx, opts.actionMode, opts.version, opts.actionTag, opts.resolver, ""),
		formattedRunsOn: workflowyaml.FormatRunsOn(nil, "ubuntu-latest"),
		noLogo:          !workflowyaml.IncludeLogo(opts.repoConfig, opts.noLogo),
	}
	maintenanceLog.Printf("Building side-repo workflow content: repo=%s, actionMode=%s, hasExpires=%t", renderCtx.repoSlug, renderCtx.actionMode, renderCtx.hasExpires)
	if opts.target.GitHubApp != nil && opts.target.GitHubToken == "" {
		renderCtx.mintSteps = SideRepoAppTokenMintSteps(opts.target.GitHubApp, opts.target.Repository, opts.resolver)
		renderCtx.workloadFederation = opts.target.GitHubApp.WorkloadFederation
		maintenanceLog.Printf("GitHub App auth configured for %s; will emit mint step in cross-repo jobs", renderCtx.repoSlug)
	} else if opts.target.GitHubApp != nil {
		maintenanceLog.Printf("SideRepoTarget %s has both GitHubToken and GitHubApp configured; skipping app token mint step", renderCtx.repoSlug)
	}
	if renderCtx.hasExpires {
		effectiveDays := renderCtx.minExpiresDays
		if effectiveDays == 0 {
			effectiveDays = 5
		}
		renderCtx.cronSchedule, renderCtx.scheduleDesc = SideRepoCron(renderCtx.repoSlug, effectiveDays)
	}
	return renderCtx
}

var sideRepoSlug = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

func buildSideRepoMaintenanceWorkflowYAML(renderCtx sideRepoMaintenanceRenderContext) (string, error) {
	// The static slug also appears in a shell argument and header comments.
	if !sideRepoSlug.MatchString(renderCtx.repoSlug) {
		return "", fmt.Errorf("invalid side repository: %q", renderCtx.repoSlug)
	}
	var yaml strings.Builder
	yaml.WriteString(buildSideRepoMaintenanceHeader(renderCtx.build, renderCtx.repoSlug, !renderCtx.noLogo))
	yaml.WriteString(buildSideRepoMaintenanceOnSection(renderCtx))
	for _, job := range sideRepoJobs(renderCtx) {
		if job.ID != "close-expired-entities" {
			yaml.WriteByte('\n')
		}
		if err := job.Write(&yaml); err != nil {
			return "", err
		}
		if job.ID == "close-expired-entities" {
			yaml.WriteByte('\n')
		}
	}
	finalYAML, err := workflowyaml.FinalizeRunnerTempSafety(yaml.String())
	if err != nil {
		return "", fmt.Errorf("runner temp safety: %w", err)
	}
	return workflowyaml.DocumentPermissionComments(finalYAML, "")
}

func buildSideRepoMaintenanceHeader(build workflowyaml.Build, repoSlug string, logo bool) string {
	customInstructions := strings.ReplaceAll(sideRepoMaintenanceHeaderTemplate, "{REPO_SLUG}", repoSlug)
	return build.Header("", "pkg/workflow/side_repo_maintenance.go", customInstructions, logo)
}

func buildSideRepoMaintenanceOnSection(renderCtx sideRepoMaintenanceRenderContext) string {
	onSection := `name: Agentic Maintenance (` + renderCtx.repoSlug + `)

on:
  workflow_dispatch:
    inputs:
      operation:
        description: 'Optional maintenance operation to run'
        required: false
        type: choice
        default: '` + maintenanceNoOperationValue + `'
        options:
          - '` + maintenanceNoOperationValue + `'
          - 'safe_outputs'
          - 'create_labels'
          - 'activity_report'
          - 'validate'
      run_url:
        description: 'Run URL or run ID to replay safe outputs from (e.g. https://github.com/owner/repo/actions/runs/12345 or 12345). Required when operation is safe_outputs.'
        required: false
        type: string
        default: ''
`
	onSection += buildMaintenanceWorkflowCallYAML(maintenanceCall{
		operations:  "safe_outputs, create_labels, activity_report, validate",
		description: "The run URL that safe outputs were applied from",
		value:       "${{ jobs.apply_safe_outputs.outputs.run_url }}",
	})
	if renderCtx.hasExpires {
		onSection += `  schedule:
    - cron: ` + strconv.Quote(renderCtx.cronSchedule) + `  # ` + renderCtx.scheduleDesc + ` (based on minimum expires: ` + strconv.Itoa(renderCtx.minExpiresDays) + ` days)
`
	}
	onSection += `
permissions: {}

jobs:
`
	return onSection
}

func sideRepoJobs(c sideRepoMaintenanceRenderContext) []workflowyaml.CompanionJob {
	cli := installCLISteps(c.ctx, c.actionMode, c.version, c.actionTag, c.resolver)
	s := maintenanceSteps{resolver: c.resolver, mode: c.actionMode, setup: workflowyaml.SetupScriptsStep(c.setupActionRef), cli: func() []actions.Step { return cli }}
	target := func(id, operation string, permissions []jobEntry) maintenanceJob {
		j := maintenanceJob{id: id, runner: c.runsOnValue, permissions: permissions}
		if operation != "" {
			j.condition = conditions.RenderCondition(buildDispatchOperationCondition(operation))
		}
		if c.workloadFederation {
			j.permissions = append([]jobEntry{{"id-token", "write"}}, permissions...)
		}
		return j
	}
	// Keep the last mint step adjacent to the first checkout or setup step.
	withMint := func(j maintenanceJob) workflowyaml.CompanionJob {
		job := j.companion()
		if n := len(c.mintSteps); n > 0 {
			var groups [][]actions.Step
			for _, step := range c.mintSteps[:n-1] {
				groups = append(groups, []actions.Step{step})
			}
			first := append([]actions.Step{c.mintSteps[n-1]}, job.Groups[0]...)
			job.Groups = append(append(groups, first), job.Groups[1:]...)
		}
		return job
	}
	var jobs []workflowyaml.CompanionJob
	if c.hasExpires {
		j := target("close-expired-entities", "", []jobEntry{{"discussions", "write"}, {"issues", "write"}, {"pull-requests", "write"}})
		j.condition = conditions.RenderCondition(buildNotForkAndScheduled())
		s.setupJob(&j)
		for _, resource := range []string{"discussions", "issues", "pull_requests"} {
			step := s.script("Close expired "+strings.ReplaceAll(resource, "_", " "), "close_expired_"+resource, c.token)
			step.SetEnv("GH_AW_TARGET_REPO_SLUG", actions.Literal(c.repoSlug))
			j.add(step)
		}
		job := withMint(j)
		job.Schedule = c.cronSchedule + " (" + c.scheduleDesc + ")"
		jobs = append(jobs, job)
	}
	apply := target("apply_safe_outputs", "safe_outputs", replayPermissions)
	apply.outputs = []jobEntry{{"run_url", "${{ steps.record.outputs.run_url }}"}}
	s.setupJob(&apply)
	apply.add(s.admin(""))
	replay := s.script("Apply Safe Outputs", "apply_safe_outputs_replay", c.token)
	replay.SetEnv("GH_AW_JOB_CHECK_RUN_ID", actions.Literal("${{ job.check_run_id }}"))
	replay.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal("agentics-maintenance-"+stringutil.SanitizeForFilename(c.repoSlug)))
	replay.SetEnv("GH_TOKEN", actions.Literal(c.token))
	replay.SetEnv("GH_AW_REPLAY_SOURCE_TOKEN", actions.Literal(maintenanceToken))
	replay.SetEnv("GH_AW_RUN_URL", actions.Literal("${{ inputs.run_url }}"))
	replay.SetEnv("GH_AW_TARGET_REPO_SLUG", actions.Literal(c.repoSlug))
	apply.add(replay)
	apply.add(recordOutput("run_url"))
	labels := target("create_labels", "create_labels", []jobEntry{{"contents", "read"}, {"issues", "write"}})
	s.setupCLI(&labels)
	create := s.script("Create missing labels in target repository", "create_labels", c.token)
	create.SetEnv("GH_AW_CMD_PREFIX", actions.Literal(getCLICmdPrefix(s.mode)))
	create.SetEnv("GH_AW_TARGET_REPO_SLUG", actions.Literal(c.repoSlug))
	labels.add(create)
	report := target("activity_report", "activity_report", []jobEntry{{"actions", "read"}, {"contents", "read"}, {"issues", "write"}})
	report.timeout = 120
	s.setupCLI(&report)
	s.sideReport(&report, c.repoSlug, c.token)
	// Validation operates on the source repository, never with target credentials.
	validate := maintenanceJob{id: "validate_workflows", runner: c.formattedRunsOn, condition: conditions.RenderCondition(buildDispatchOperationCondition("validate")), permissions: []jobEntry{{"contents", "read"}, {"issues", "write"}}}
	s.setupCLI(&validate)
	check := s.script("Validate workflows and file issue on findings", "run_validate_workflows", maintenanceToken)
	check.SetEnv("GH_AW_CMD_PREFIX", actions.Literal(getCLICmdPrefix(s.mode)))
	validate.add(check)
	return append(jobs, withMint(apply), withMint(labels), withMint(report), validate.companion())
}

func (s maintenanceSteps) sideReport(j *maintenanceJob, repo, token string) {
	const path = "./.cache/gh-aw/activity-report-logs"
	const key = "${{ runner.os }}-activity-report-logs-"
	restore := actions.ActionStep{Uses: s.pin("actions/cache/restore")}
	restore.Name, restore.ID = "Restore activity report logs cache", "activity_report_logs_cache"
	restore.SetWith("path", actions.Literal(path))
	restore.SetWith("key", actions.Literal(key+repo+"-${{ github.ref_name }}-${{ github.run_id }}"))
	restore.SetWith("restore-keys", actions.Literal(key+repo+"-\n"+key+"\n"))
	run := actions.RunStep{Shell: "bash", Run: strings.Replace(activityDownload, "$GITHUB_REPOSITORY", repo, 1)}
	run.Name, run.TimeoutMinutes = "Download activity report logs in target repository", 20
	run.SetEnv("GH_TOKEN", actions.Literal(token))
	run.SetEnv("GH_AW_CMD_PREFIX", actions.Literal(getCLICmdPrefix(s.mode)))
	run.SetEnv("GH_AW_TARGET_REPO_SLUG", actions.Literal(repo))
	j.add(restore, run)
	save := actions.ActionStep{Uses: s.pin("actions/cache/save")}
	save.Name, save.If = "Save activity report logs cache", actions.Context("always()")
	save.SetWith("path", actions.Literal(path))
	save.SetWith("key", actions.Literal("${{ steps.activity_report_logs_cache.outputs.cache-primary-key }}"))
	issue := actions.ActionStep{Uses: s.pin("actions/github-script")}
	issue.Name = "Generate activity report issue in target repository"
	issue.SetWith("github-token", actions.Literal(token))
	issue.SetWith("script", actions.Literal(sideReportScript))
	j.add(save, issue)
}

const sideReportScript = activityReportReadScript + `const repoSlug = process.env.GH_AW_TARGET_REPO_SLUG || '';
const [owner, repo] = repoSlug.split('/');
if (!owner || !repo) {
  core.setFailed('Invalid GH_AW_TARGET_REPO_SLUG: ' + repoSlug);
  return;
}
` + activityReportBodyScript + `const createdIssue = await github.rest.issues.create({
  owner,
  repo,
  title: '[aw] agentic status report',
  body,
  labels: [process.env.GH_AW_ISSUE_LABEL || 'agentic-workflows'],
});
core.info('Created issue #' + createdIssue.data.number + ': ' + createdIssue.data.html_url);
`
