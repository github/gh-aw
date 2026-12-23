package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/github/gh-aw/pkg/workqueue"

	"github.com/goccy/go-yaml"
)

var workQueueDispatcherWorkflowLog = logger.New("workflow:work_queue_dispatcher_workflow")

// workQueueDispatcherGeneratedBy marks generated wq-<pool>.yml files; only files carrying it
// are overwritten or removed.
const workQueueDispatcherGeneratedBy = "pkg/workflow/work_queue_dispatcher_workflow.go"

// ErrWorkQueueDispatcherWorkflow marks dispatcher workflow failures that fail compilation
// even when non-strict, since the affected pool would otherwise silently stop dispatching.
var ErrWorkQueueDispatcherWorkflow = errors.New("work queue dispatcher workflow")

// workQueueDispatcher is one generated wq-<pool>.yml workflow that claims and launches
// the Work of a pool on its own cron.
type workQueueDispatcher struct {
	pool            string
	parallel, retry int
	frequency       string // schedule expression from aw.json: fuzzy schedule or cron
	cron            string
}

// workQueueDispatcherWorkflowID names the dispatcher workflow of pool; its file is <id>.yml.
func workQueueDispatcherWorkflowID(pool string) string {
	return "wq-" + pool
}

// collectWorkQueueDispatchers returns one dispatcher per work-queue pool, including the
// implicit "default" pool, in pool-name order. Pools without frequency use
// workqueue.DefaultFrequency. Without a compiled worker policy there is nothing to dispatch.
func collectWorkQueueDispatchers(repoConfig *RepoConfig, policy string) ([]workQueueDispatcher, error) {
	if policy == "" {
		return nil, nil
	}
	var raw []byte
	if repoConfig != nil {
		raw = repoConfig.WorkQueue
	}
	settings, err := workqueue.ParseSettings(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", RepoConfigFileName, err)
	}
	pools := settings.ResolvedPools()
	dispatchers := make([]workQueueDispatcher, 0, len(pools))
	for _, name := range slices.Sorted(maps.Keys(pools)) {
		pool := pools[name]
		dispatchers = append(dispatchers, workQueueDispatcher{pool: name, parallel: pool.Concurrency, retry: pool.Retry.MaxAttempts, frequency: pool.Frequency})
	}
	return dispatchers, nil
}

// workQueueDispatchCron resolves frequency to a cron: a cron expression as written, a fuzzy
// schedule scattered deterministically from seed.
func workQueueDispatchCron(frequency, seed string) (string, error) {
	schedule, _, err := parser.ParseSchedule(frequency)
	if err != nil {
		return "", err
	}
	if !parser.IsFuzzyCron(schedule) {
		return schedule, nil
	}
	return parser.ScatterSchedule(schedule, seed)
}

// GenerateWorkQueueDispatcherWorkflowsOptions configures dispatcher workflow generation.
type GenerateWorkQueueDispatcherWorkflowsOptions struct {
	WorkQueuePolicies WorkQueuePolicies
	WorkflowDir       string
	Version           string
	ActionMode        ActionMode
	ActionTag         string
	RepoConfig        *RepoConfig
	RepoSlug          string
	Resolver          SHAResolver
	PinWarnings       map[string]bool
	NoLogo            bool
	// RequireSelfHostedRunners requires the dispatch job to select a self-hosted runner, in
	// addition to GH_AW_REQUIRE_SELF_HOSTED_RUNNERS and aw.json require_self_hosted_runners.
	RequireSelfHostedRunners bool
}

// GenerateWorkQueueDispatcherWorkflows writes one wq-<pool>.yml workflow per work-queue pool,
// each on the pool's own schedule and on the runner workQueueDispatcherRunsOn selects, and
// removes generated dispatcher workflows of pools that no longer exist. A wq-<pool>.yml that gh-aw did not
// generate is never touched; one that a pool would overwrite, a file whose name differs from
// a dispatcher's only in case, or a hosted runner under a self-hosted runner policy fails
// generation before any file changes.
func GenerateWorkQueueDispatcherWorkflows(ctx context.Context, opts GenerateWorkQueueDispatcherWorkflowsOptions) error {
	policy := opts.WorkQueuePolicies.repositoryPolicyJSON()
	dispatchers, err := collectWorkQueueDispatchers(opts.RepoConfig, policy)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, err)
	}
	contents := make(map[string]string, len(dispatchers))
	if len(dispatchers) > 0 {
		requireSelfHosted, err := compilerenv.ResolveRequireSelfHostedRunners()
		if err != nil {
			return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, err)
		}
		runsOn, err := workQueueDispatcherRunsOn(opts.RepoConfig)
		if err != nil {
			return fmt.Errorf("%w: %s %w", ErrWorkQueueDispatcherWorkflow, RepoConfigFileName, err)
		}
		requireSelfHosted = requireSelfHosted || opts.RequireSelfHostedRunners || (opts.RepoConfig != nil && opts.RepoConfig.RequireSelfHostedRunners)
		resolver := opts.Resolver
		pins := &actionrefs.PinValidator{Resolver: resolver}
		if resolver != nil {
			resolver = pins
		}
		build := workQueueDispatcherWorkflowBuild{
			resolver:       resolver,
			actionMode:     opts.ActionMode,
			version:        opts.Version,
			setupActionRef: ResolveSetupActionReference(ctx, opts.ActionMode, opts.Version, opts.ActionTag, resolver),
			githubScript:   getCachedActionPinFromResolver("actions/github-script", resolver),
			runsOn:         runsOn,
			logo:           shouldIncludeLockFileLogo(opts.RepoConfig, opts.NoLogo),
			policy:         policy,
			issues:         opts.WorkQueuePolicies.IssueMirroringEnabled(),
		}
		pinWarnings := opts.PinWarnings
		if pinWarnings == nil {
			pinWarnings = make(map[string]bool) //nolint:seenmapbool // PinContext.Warnings requires map[string]bool for shared deduplication.
		}
		for _, dispatcher := range dispatchers {
			id := workQueueDispatcherWorkflowID(dispatcher.pool)
			file := id + ".yml"
			seed := workflowyaml.ScatterSeed(id, opts.RepoSlug, opts.ActionMode)
			if dispatcher.cron, err = workQueueDispatchCron(dispatcher.frequency, seed); err != nil {
				return fmt.Errorf("%w: work_queue.pools.%s.frequency %q: %w", ErrWorkQueueDispatcherWorkflow, dispatcher.pool, dispatcher.frequency, err)
			}
			content, err := buildWorkQueueDispatcherWorkflowYAML(build, dispatcher)
			if pins.Err != nil {
				return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, pins.Err)
			}
			if err != nil {
				return fmt.Errorf("%w: %s: %w", ErrWorkQueueDispatcherWorkflow, file, err)
			}
			if opts.RepoConfig != nil {
				if content, err = mapPinnedUsesInYAML(content, opts.RepoConfig.ActionPins, opts.RepoConfig.ActionPinPrefixes, pinWarnings, resolver); err != nil {
					return fmt.Errorf("%w: %s: %w", ErrWorkQueueDispatcherWorkflow, file, err)
				}
			}
			if requireSelfHosted {
				var parsed map[string]any
				if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
					return fmt.Errorf("%w: %s: self-hosted runner policy could not inspect workflow: %w", ErrWorkQueueDispatcherWorkflow, file, err)
				}
				if err := validateSelfHostedRunners(parsed); err != nil {
					return fmt.Errorf("%w: %s: %w; set work_queue.runs_on in %s", ErrWorkQueueDispatcherWorkflow, file, err, RepoConfigFileName)
				}
			}
			contents[file] = content
		}
	}

	entries, err := os.ReadDir(opts.WorkflowDir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%w: reading %s: %w", ErrWorkQueueDispatcherWorkflow, opts.WorkflowDir, err)
	}
	// Dispatcher files must not differ from another file only in case: on a case-insensitive
	// filesystem writing one overwrites the other, and removing a stale one removes both.
	folded := make(map[string]string, len(contents))
	for file := range contents {
		folded[strings.ToLower(file)] = file
	}
	var stale []string
	for _, entry := range entries {
		name := entry.Name()
		if file, ok := folded[strings.ToLower(name)]; ok && file != name {
			return fmt.Errorf("%w: %s differs from the dispatcher workflow %s only in case; rename or remove it", ErrWorkQueueDispatcherWorkflow, name, file)
		}
		if entry.IsDir() || !strings.HasPrefix(name, "wq-") || !strings.HasSuffix(name, ".yml") {
			continue
		}
		generated, err := isGeneratedWorkQueueDispatcherWorkflow(filepath.Join(opts.WorkflowDir, name))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, err)
		}
		_, wanted := contents[name]
		switch {
		case wanted && !generated:
			return fmt.Errorf("%w: %s exists and was not generated by gh-aw; rename it or the work queue pool", ErrWorkQueueDispatcherWorkflow, name)
		case !wanted && generated:
			stale = append(stale, name)
		}
	}

	if len(contents) > 0 {
		if err := os.MkdirAll(opts.WorkflowDir, constants.DirPermPublic); err != nil {
			return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, err)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(contents)) {
		path := filepath.Join(opts.WorkflowDir, file)
		if err := os.WriteFile(path, []byte(contents[file]), constants.FilePermPublic); err != nil {
			return fmt.Errorf("%w: %w", ErrWorkQueueDispatcherWorkflow, err)
		}
		workQueueDispatcherWorkflowLog.Printf("Generated work queue dispatcher workflow: %s", path)
	}
	for _, file := range stale {
		path := filepath.Join(opts.WorkflowDir, file)
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("%w: removing stale %s: %w", ErrWorkQueueDispatcherWorkflow, file, err)
		}
		workQueueDispatcherWorkflowLog.Printf("Removed stale work queue dispatcher workflow: %s", path)
	}
	return nil
}

// workQueueDispatcherRunsOn returns the runs-on value of the dispatch job: work_queue.runs_on,
// else maintenance.runs_on, else ubuntu-slim. work_queue.runs_on is the only choice while
// maintenance is disabled.
func workQueueDispatcherRunsOn(repoConfig *RepoConfig) (string, error) {
	const defaultRunsOn = "ubuntu-slim"
	if repoConfig == nil {
		return defaultRunsOn, nil
	}
	var section struct {
		RunsOn RunsOnValue `json:"runs_on"`
	}
	if len(repoConfig.WorkQueue) > 0 {
		if err := json.Unmarshal(repoConfig.WorkQueue, &section); err != nil {
			return "", fmt.Errorf("work_queue.runs_on: %w", err)
		}
	}
	if len(section.RunsOn) == 0 && repoConfig.Maintenance != nil {
		section.RunsOn = repoConfig.Maintenance.RunsOn
	}
	return FormatRunsOn(section.RunsOn, defaultRunsOn), nil
}

// isGeneratedWorkQueueDispatcherWorkflow reports whether the first line of path carries the
// header GenerateWorkflowHeader writes for dispatcher workflows.
func isGeneratedWorkQueueDispatcherWorkflow(path string) (bool, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	line, _, _ := bytes.Cut(content, []byte("\n"))
	return bytes.HasPrefix(line, []byte("# This file was automatically generated by "+workQueueDispatcherGeneratedBy)), nil
}

// workQueueDispatcherWorkflowBuild holds the inputs every dispatcher workflow shares.
type workQueueDispatcherWorkflowBuild struct {
	resolver       SHAResolver
	actionMode     ActionMode
	version        string
	setupActionRef string
	// githubScript is the pinned actions/github-script reference of the dispatch step.
	githubScript string
	runsOn       string // runs-on value: a label or a flow sequence of labels
	logo         bool
	policy       string
	// issues grants issues: write to refresh mirrored task cards and boards.
	issues bool
}

// buildWorkQueueDispatcherOTLPEnv returns the workflow-level env: block that exports a
// dispatcher workflow's spans to the enterprise-default OTLP endpoint. The expressions
// resolve at run time, so export is a no-op while GH_AW_DEFAULT_OTLP_ENDPOINT is unset.
func buildWorkQueueDispatcherOTLPEnv(workflowName, workflowID string) string {
	data := &WorkflowData{DisplayName: workflowName, WorkflowID: workflowID}
	resolved, _ := observability.Resolve(observability.Config{}, nil, nil)
	return withWorkflowEnvDefaults(data.Env, otlpEnvDefaults(data, resolved)).YAML + "\n\n"
}

// writeWorkQueueDispatcherSetupSteps emits the setup step with the job name and workflow
// identity that the setup and conclusion spans need, then masks the OTLP headers before
// any later step can log them and checks the enterprise-default credentials.
func writeWorkQueueDispatcherSetupSteps(b *strings.Builder, setupActionRef, workflowName, workflowID, version string) {
	b.WriteString(`      - name: Setup Scripts
        uses: ` + setupActionRef + `
        with:
          destination: ${{ runner.temp }}/gh-aw/actions
          job-name: ${{ github.job }}
        env:
`)
	fmt.Fprintf(b, "          GH_AW_SETUP_WORKFLOW_NAME: %q\n", workflowName)
	fmt.Fprintf(b, "          GH_AW_CURRENT_WORKFLOW_REF: ${{ github.repository }}/.github/workflows/%s.yml@${{ github.ref }}\n", workflowID)
	// Release builds stamp the compiler version, as compiled workflows do; the build ID of
	// a development build would rewrite the generated file on every compile.
	if version != "" && IsReleasedVersion(version) {
		fmt.Fprintf(b, "          GH_AW_INFO_CLI_VERSION: %q\n", version)
	}
	b.WriteString("\n" + workflowyaml.SharedSteps(generateOTLPHeadersMaskStep(), generateOTLPDefaultCredentialsCheckStep()) + "\n")
}

// workQueueDispatcherConfig is the GH_AW_WORK_QUEUE_DISPATCHER record read by the dispatch step (work_queue_step.cjs).
type workQueueDispatcherConfig struct {
	Pool      string `json:"pool"`
	Parallel  int    `json:"parallel"`
	Retry     int    `json:"retry"`
	Frequency string `json:"frequency"`
}

// buildWorkQueueDispatcherWorkflowYAML emits the wq-<pool>.yml workflow: one job that, on the
// pool's cron or on demand, launches workers and, with Issue mirroring, refreshes the task
// cards and boards.
func buildWorkQueueDispatcherWorkflowYAML(build workQueueDispatcherWorkflowBuild, dispatcher workQueueDispatcher) (string, error) {
	config, err := json.Marshal(workQueueDispatcherConfig{dispatcher.pool, dispatcher.parallel, dispatcher.retry, dispatcher.frequency})
	if err != nil {
		return "", err
	}
	issuesPermission := "read"
	if build.issues {
		issuesPermission = "write"
	}
	workflowID := workQueueDispatcherWorkflowID(dispatcher.pool)
	workflowName := "Work Queue Dispatcher (" + dispatcher.pool + ")"
	var b strings.Builder
	b.WriteString(GenerateWorkflowHeader("", workQueueDispatcherGeneratedBy, `This file dispatches the `+dispatcher.pool+` work queue pool: each run claims up to the
pool's concurrency of available Work and launches one worker per Dispatch.

Set the schedule with work_queue.pools.`+dispatcher.pool+`.frequency in .github/workflows/aw.json.`, build.logo))
	b.WriteString(`name: ` + workflowName + `

on:
  schedule:
    - cron: "` + dispatcher.cron + `"  # ` + dispatcher.frequency + `
  workflow_dispatch:

permissions: {}

# One tick at a time; a tick never cancels another.
concurrency:
  group: ${{ github.workflow }}-${{ github.repository }}
  cancel-in-progress: false

` + buildWorkQueueDispatcherOTLPEnv(workflowName, workflowID) + `jobs:
  dispatch:
    name: Dispatch work queue pool ` + dispatcher.pool + `
    if: ${{ ` + RenderCondition(workflowyaml.NotForkCondition()) + ` }}
    runs-on: ` + build.runsOn + `
    # Launching workers needs actions: write, the queue ledger contents: write; dependency refresh reads Issues
    # and pull requests, and Issue mirroring rewrites task cards and boards (issues: write).
    permissions:
      actions: write
      contents: write
      issues: ` + issuesPermission + `
      pull-requests: read
    steps:
`)
	workflowyaml.WriteConditionalActionsCheckoutStep(&b, build.actionMode, build.resolver)
	writeWorkQueueDispatcherSetupSteps(&b, build.setupActionRef, workflowName, workflowID, build.version)
	env := []string{
		"          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}\n",
		"          GH_AW_WORKFLOW_ID: \"" + workflowID + "\"\n",
	}
	env = append(env, workQueuePolicyJSONEnvironment(build.policy)...)
	env = append(env, "          GH_AW_WORK_QUEUE_DISPATCHER: "+fmt.Sprintf("%q", config)+"\n")
	b.WriteString(strings.Join(workQueueStep{
		Name:  "Dispatch work queue pool " + dispatcher.pool,
		Uses:  build.githubScript,
		Token: workQueueDefaultToken,
		Env:   env,
		Step:  "dispatch",
	}.lines(), ""))
	finalized, err := finalizeRunnerTempSafety(b.String())
	if err != nil {
		return "", fmt.Errorf("runner temp safety: %w", err)
	}
	return formatWorkflow(finalized, "")
}
