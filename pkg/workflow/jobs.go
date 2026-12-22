package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var jobLog = logger.New("workflow:jobs")

const runtimeFeaturesEnvVarName = "GH_AW_RUNTIME_FEATURES"
const runtimeFeaturesEnvVarExpression = "${{ vars.GH_AW_RUNTIME_FEATURES }}"

const pushExperimentsStateJobName = string(constants.PushExperimentsStateJobName)
const pushEvalsStateJobName = string(constants.PushEvalsStateJobName)
const pushRepoMemoryJobName = string(constants.PushRepoMemoryJobName)
const pushRoutingHistoryJobName = string(constants.PushRoutingHistoryJobName)
const pushLedgerChangesJobName = string(constants.PushLedgerChangesJobName)
const updateCacheMemoryJobName = string(constants.UpdateCacheMemoryJobName)

var runtimeFeaturesBuiltInJobNames = map[string]struct{}{
	string(constants.AgentJobName):               {},
	string(constants.ActivationJobName):          {},
	string(constants.PreActivationJobName):       {},
	string(constants.DetectionJobName):           {},
	string(constants.EvalsJobName):               {},
	string(constants.SafeOutputsJobName):         {},
	string(constants.UploadAssetsJobName):        {},
	string(constants.UploadCodeScanningJobName):  {},
	string(constants.ConclusionJobName):          {},
	string(constants.ConclusionAdmissionJobName): {},
	string(constants.GradersJobName):             {},
	string(constants.UnlockJobName):              {},
	pushExperimentsStateJobName:                  {},
	string(constants.ReportExperimentsJobName):   {},
	pushEvalsStateJobName:                        {},
	pushRepoMemoryJobName:                        {},
	pushRoutingHistoryJobName:                    {},
	pushLedgerChangesJobName:                     {},
	updateCacheMemoryJobName:                     {},
	updateDriveMemoryJobName:                     {},
}

// Job represents a GitHub Actions job with all its properties
type Job struct {
	Name                       string
	DisplayName                string // Optional display name for the job (name property in YAML)
	RunsOn                     string
	If                         string
	HasWorkflowRunSafetyChecks bool // If true, the job's if condition includes workflow_run safety checks
	PermissionsComment         string
	Permissions                *Permissions
	AuthoredPermissions        *Permissions
	permissionLayout           permissionLayout
	CacheMode                  string
	TimeoutMinutes             int
	TimeoutMinutesExpression   string
	Concurrency                string            // Job-level concurrency configuration
	Environment                string            // Job environment configuration
	Defaults                   string            // Job-level run defaults
	Strategy                   string            // Job strategy configuration (matrix strategy)
	Container                  string            // Job container configuration
	Services                   string            // Job services configuration
	Snapshot                   string            // Job snapshot configuration
	CancelTimeoutMinutes       string            // Job cancellation timeout
	Env                        map[string]string // Job-level environment variables
	ContinueOnError            *bool             // continue-on-error flag for the job (nil means unset)
	Steps                      []string
	setup                      setupRequirements
	storage                    storageRequirements
	hasSecretMaskingSteps      bool
	Needs                      []string          // Job dependencies (needs clause)
	Outputs                    map[string]string // YAML-ready scalar snippets, emitted verbatim by WriteJobsYAML
	actionsCondition           bool
	experimentsBrokerReporter  bool
	stepSlots                  []jobStepSlot
	tokenMints                 []tokenMint
	tokenFields                tokenFields
	checkoutStepStarts         []stepFragmentPosition
	checkoutOrigins            []int // Source line of each owned step; zero for other steps.
	// Actions contributes trailing typed steps, and typed conditions,
	// environment values, and output bindings. It is lowered after all job
	// augmentation so output references can derive dependencies centrally.
	Actions *actions.Job

	// Reusable workflow call properties
	Uses           string            // Path to reusable workflow (e.g., ./.github/workflows/reusable.yml)
	With           map[string]any    // Input parameters for reusable workflow
	Secrets        map[string]string // Secrets for reusable workflow (explicit mappings)
	SecretsInherit bool              // When true, emits "secrets: inherit" (passes all caller secrets)
}

// Slots are declared in emission order at boundaries in Steps, which can
// contain several fragments per step. Unplaced Actions.Steps still come last.
type jobStepSlot struct {
	name       string
	before     int
	envStart   int // Byte offset within the following step for late env entries.
	steps      []actions.Step
	fieldOrder []string
}

func (job *Job) stepSlot(name string) *jobStepSlot {
	for i := range job.stepSlots {
		if job.stepSlots[i].name == name {
			return &job.stepSlots[i]
		}
	}
	return nil
}

func (job *Job) insertStepsAtSlot(name string, steps []string) error {
	var target *jobStepSlot
	for i := range job.stepSlots {
		if job.stepSlots[i].name != name {
			continue
		}
		if target != nil {
			return fmt.Errorf("job %q has duplicate step slot %q", job.Name, name)
		}
		target = &job.stepSlots[i]
	}
	if target == nil {
		return fmt.Errorf("job %q is missing step slot %q", job.Name, name)
	}
	at := target.before
	if at < 0 || at > len(job.Steps) {
		return fmt.Errorf("job %q has invalid step slot %q at fragment %d", job.Name, name, at)
	}
	prefix := strings.Join(job.Steps[:at], "")
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		return fmt.Errorf("job %q step slot %q is not at a line boundary", job.Name, name)
	}
	if at > 0 && at < len(job.Steps) {
		// Parse together so aliases can refer to anchors across the boundary.
		sequence, err := parseLegacyStepSequence(job.Steps)
		if err != nil {
			return fmt.Errorf("checking job %q step slot %q: %w", job.Name, name, err)
		}
		line := countCheckoutSourceLineBreaks(prefix) + 1
		valid := false
		if sequence != nil {
			for _, entry := range sequence.Entries {
				if entry.GetToken().Position.Line == line {
					valid = true
					break
				}
			}
		}
		if !valid {
			return fmt.Errorf("job %q step slot %q is not between complete steps", job.Name, name)
		}
	}
	return job.insertLegacySteps(at, steps)
}

func (job *Job) insertLegacySteps(at int, steps []string) error {
	if len(steps) == 0 {
		return nil
	}
	mints, err := acceptedTokenMints(steps, at)
	if err != nil {
		return fmt.Errorf("cannot wire create-token in job %q: %w", job.Name, err)
	}
	for i, mint := range job.tokenMints {
		if at <= mint.fragment {
			job.tokenMints[i].fragment += len(steps)
		}
	}
	job.tokenMints = append(job.tokenMints, mints...)
	for i, field := range job.tokenFields {
		if at <= field.fragment {
			job.tokenFields[i].fragment += len(steps)
		}
	}
	job.Steps = slices.Insert(job.Steps, at, steps...)
	for i := range job.stepSlots {
		if job.stepSlots[i].before >= at {
			job.stepSlots[i].before += len(steps)
		}
	}
	for i, start := range job.checkoutStepStarts {
		if at <= start.fragment {
			job.checkoutStepStarts[i].fragment += len(steps)
		}
	}
	return nil
}

func (job *Job) ensurePermissions() *Permissions {
	// Augment the scopes the initial job would emit, not the broader "all"
	// defaults. An empty block contributes no grants to an additive merge.
	job.permissionLayout = standardPermissions
	if job.Permissions == nil || job.Permissions.IsExplicitEmpty() {
		job.Permissions = tokenperms.New()
	} else if job.Permissions.HasAll {
		job.Permissions = job.Permissions.ForJob()
	}
	return job.Permissions
}

// JobManager owns the mutable graph for one build. Typed contributions are
// lowered back into this graph atomically. Wiring, guards and activation metadata
// can still change jobs afterwards, up to checkout indexing and rendering.
type JobManager struct {
	jobs     map[string]*Job
	jobOrder []string // Job names in sorted alphabetical order
}

// NewJobManager creates a new JobManager instance
func NewJobManager() *JobManager {
	return &JobManager{
		jobs: make(map[string]*Job),
	}
}

// AddJob adds a job to the manager
func (jm *JobManager) AddJob(job *Job) error {
	if err := validateJobDefinition(job); err != nil {
		return err
	}

	if job.Name == "" {
		return errors.New("job name cannot be empty")
	}

	if _, exists := jm.jobs[job.Name]; exists {
		return fmt.Errorf("job '%s' already exists", job.Name)
	}

	mints, err := acceptedTokenMints(job.Steps, 0)
	if err != nil {
		return fmt.Errorf("cannot wire create-token in job %q: %w", job.Name, err)
	}
	job.tokenMints = mints
	jobLog.Printf("Adding job: %s", job.Name)
	jm.jobs[job.Name] = job
	jm.jobOrder = append(jm.jobOrder, job.Name)
	// Keep jobOrder sorted alphabetically after each addition
	slices.Sort(jm.jobOrder)
	return nil
}

// GetJob retrieves a job by name
func (jm *JobManager) GetJob(name string) (*Job, bool) {
	job, exists := jm.jobs[name]
	return job, exists
}

// ordered visits the current jobs in emission order, without copying the map.
func (jm *JobManager) ordered(yield func(string, *Job) bool) {
	for _, name := range jm.jobOrder {
		if !yield(name, jm.jobs[name]) {
			return
		}
	}
}

// GetAllJobs returns all jobs in the manager
func (jm *JobManager) GetAllJobs() map[string]*Job {
	// Return a copy to prevent external modification
	result := make(map[string]*Job)
	maps.Copy(result, jm.jobs)
	return result
}

// extractStepName extracts the step name from a YAML step string
// Returns empty string if no name is found
func extractStepName(stepYAML string) string {
	// Look for "name: " in the step YAML
	// Format is typically "      - name: Step Name" with various indentation
	lines := strings.SplitSeq(stepYAML, "\n")
	for line := range lines {
		trimmed := strings.TrimSpace(line)
		// Remove leading dash if present
		trimmed = strings.TrimPrefix(trimmed, "-")
		trimmed = strings.TrimSpace(trimmed)

		if after, ok := strings.CutPrefix(trimmed, "name:"); ok {
			// Extract the name value after "name:"
			name := strings.TrimSpace(after)
			// Remove quotes if present
			name = strings.Trim(name, "\"'")
			return name
		}
	}
	return ""
}

// detectCycles uses DFS to detect cycles in the job dependency graph
func (jm *JobManager) detectCycles() error {
	jobLog.Print("Detecting cycles in job dependency graph")
	// Track visit states: 0=unvisited, 1=visiting, 2=visited
	visitState := make(map[string]int)

	// Initialize all jobs as unvisited
	for _, jobName := range jm.jobOrder {
		visitState[jobName] = 0
	}

	// Run DFS from each unvisited job
	for _, jobName := range jm.jobOrder {
		if visitState[jobName] == 0 {
			if err := jm.dfsVisit(jobName, visitState); err != nil {
				return err
			}
		}
	}

	jobLog.Print("No cycles detected in job dependencies")
	return nil
}

// dfsVisit performs DFS visit for cycle detection
func (jm *JobManager) dfsVisit(jobName string, visitState map[string]int) error {
	visitState[jobName] = 1 // Mark as visiting

	job := jm.jobs[jobName]
	for _, dep := range job.Needs {
		if visitState[dep] == 1 {
			// Found a back edge - cycle detected
			jobLog.Printf("Cycle detected: job %s has circular dependency through %s", jobName, dep)
			return fmt.Errorf("cycle detected in job dependencies: job '%s' has circular dependency through '%s'", jobName, dep)
		}
		if visitState[dep] == 0 {
			if err := jm.dfsVisit(dep, visitState); err != nil {
				return err
			}
		}
	}

	visitState[jobName] = 2 // Mark as visited
	return nil
}

// WriteJobsYAML writes the jobs section of a GitHub Actions workflow directly
// to b, avoiding an intermediate string copy.  Callers that already hold a
// *strings.Builder (e.g. generateWorkflowBody) should prefer this method over
// RenderToYAML to reduce allocations.
func (jm *JobManager) WriteJobsYAML(b *strings.Builder) {
	jm.writeJobsYAML(b)
}

type checkoutPositions map[string][]int

// The emitted document is authoritative for validation. Keep only the
// positions of generated steps, adjusted for runner-specific insertions.
func (jm *JobManager) writeJobsYAML(b *strings.Builder) checkoutPositions {
	jobLog.Printf("Rendering %d jobs to YAML", len(jm.jobs))
	b.WriteString("jobs:\n")

	var positions checkoutPositions
	for name, job := range jm.ordered {
		origins := job.checkoutOrigins
		if strings.TrimSpace(strings.TrimPrefix(job.RunsOn, "runs-on:")) == "windows-latest" &&
			(job.Name != string(constants.ReportExperimentsJobName) || job.experimentsBrokerReporter) {
			var jobYAML strings.Builder
			jm.renderJobTo(&jobYAML, job)
			var rendered string
			rendered, origins = renderStepForRunnerWithOrigins(jobYAML.String(), job.RunsOn, job.Name, origins)
			b.WriteString(rendered)
		} else {
			jm.renderJobTo(b, job)
		}
		if len(job.checkoutStepStarts) > 0 {
			if positions == nil {
				positions = make(checkoutPositions)
			}
			positions[name] = origins
		}
	}
	return positions
}

// renderJobTo writes a single job to b directly, with no intermediate string allocation.
//
//nolint:largefunc // The renderer preserves the generated workflow field order.
func (jm *JobManager) renderJobTo(b *strings.Builder, job *Job) {
	jobLog.Printf("Rendering job: %s (steps=%d, needs=%d, reusable=%t)", job.Name, len(job.Steps), len(job.Needs), job.Uses != "")

	fmt.Fprintf(b, "  %s:\n", job.Name) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

	// Add display name if present
	if job.DisplayName != "" {
		fmt.Fprintf(b, "    name: %s\n", job.DisplayName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add needs clause if there are dependencies
	if len(job.Needs) > 0 {
		if len(job.Needs) == 1 {
			fmt.Fprintf(b, "    needs: %s\n", job.Needs[0]) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		} else {
			b.WriteString("    needs:\n")
			// Sort needs for consistent output
			sortedNeeds := make([]string, len(job.Needs))
			copy(sortedNeeds, job.Needs)
			slices.Sort(sortedNeeds)
			for _, dep := range sortedNeeds {
				fmt.Fprintf(b, "      - %s\n", dep) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}
	}

	// Add if condition if present
	if job.If != "" {
		// Add zizmor ignore comment if this job has workflow_run safety checks
		if job.HasWorkflowRunSafetyChecks {
			b.WriteString("    # zizmor: ignore[dangerous-triggers] - workflow_run trigger is secured with role and fork validation\n")
		}

		if job.actionsCondition {
			b.WriteString("    if: \"")
			b.WriteString(conditions.EscapeForYAMLDoubleQuoted(job.If))
			b.WriteString("\"\n")
		} else if conditions.HasNewlineInStringLiteral(job.If) {
			// The condition contains a literal newline inside a GitHub Actions expression string literal
			// (e.g. startsWith(body, '/command\n') for matching bot comments with attribution metadata).
			// Use a YAML double-quoted scalar so the \n escape is preserved as a real newline after
			// YAML parsing, which GitHub Actions then evaluates correctly.
			fmt.Fprintf(b, "    if: \"%s\"\n", conditions.EscapeForYAMLDoubleQuoted(job.If)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		} else if strings.Contains(job.If, "\n") || len(job.If) > int(constants.MaxExpressionLineLength) {
			// Use YAML folded style for multiline expressions or long expressions
			b.WriteString("    if: >\n")

			if strings.Contains(job.If, "\n") {
				// Already has newlines, use existing logic
				lines := strings.SplitSeq(job.If, "\n")
				for line := range lines {
					if strings.TrimSpace(line) != "" {
						fmt.Fprintf(b, "      %s\n", strings.TrimSpace(line)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
					}
				}
			} else {
				// Long single-line expression, break it into logical lines
				lines := conditions.BreakLongExpression(job.If)
				for _, line := range lines {
					fmt.Fprintf(b, "      %s\n", strings.TrimSpace(line)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				}
			}
		} else {
			// Single line expression that's not too long
			fmt.Fprintf(b, "    if: %s\n", job.If) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add runs-on
	if job.RunsOn != "" {
		fmt.Fprintf(b, "    %s\n", job.RunsOn) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add strategy section
	if job.Strategy != "" {
		fmt.Fprintf(b, "    %s\n", strings.TrimRight(job.Strategy, "\n")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add environment section
	if job.Environment != "" {
		fmt.Fprintf(b, "    %s\n", job.Environment) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add container section
	if job.Container != "" {
		fmt.Fprintf(b, "    %s\n", job.Container) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add services section
	if job.Services != "" {
		fmt.Fprintf(b, "    %s\n", job.Services) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	if job.Defaults != "" {
		fmt.Fprintf(b, "    %s\n", strings.TrimRight(job.Defaults, "\n")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add permissions section
	if job.PermissionsComment != "" {
		for line := range strings.SplitSeq(strings.TrimRight(job.PermissionsComment, "\n"), "\n") {
			fmt.Fprintf(b, "    %s\n", line) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
	if permissions := job.Permissions.RenderWithLayout(job.permissionLayout); permissions != "" {
		if job.Name == string(constants.ConclusionJobName) {
			permissions = strings.Replace(permissions, "      issues: write", "      issues: write # Enabled by issue reporting, safe outputs, steering, work queues, reaction cleanup, or explicit job permissions.", 1)
		}
		fmt.Fprintf(b, "    %s\n", permissions) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	if job.CacheMode != "" {
		b.WriteString("    cache-mode: " + job.CacheMode + "\n")
	}

	// Add concurrency section
	if job.Concurrency != "" {
		fmt.Fprintf(b, "    %s\n", job.Concurrency) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add timeout-minutes if specified
	if job.TimeoutMinutesExpression != "" {
		// TimeoutMinutesExpression is validated when parsed from frontmatter in compiler_jobs.go.
		fmt.Fprintf(b, "    timeout-minutes: %s\n", job.TimeoutMinutesExpression) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	} else if job.TimeoutMinutes > 0 {
		fmt.Fprintf(b, "    timeout-minutes: %d\n", job.TimeoutMinutes) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	if job.CancelTimeoutMinutes != "" {
		fmt.Fprintf(b, "    %s\n", job.CancelTimeoutMinutes) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	if job.Snapshot != "" {
		fmt.Fprintf(b, "    %s\n", job.Snapshot) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add continue-on-error only when explicitly set
	if job.ContinueOnError != nil {
		fmt.Fprintf(b, "    continue-on-error: %t\n", *job.ContinueOnError) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add environment variables section
	env := buildRenderedJobEnv(job)
	if len(env) > 0 {
		b.WriteString("    env:\n")
		// Sort environment variable keys for consistent output
		envKeys := sliceutil.SortedKeys(env)

		for _, key := range envKeys {
			fmt.Fprintf(b, "      %s: %s\n", key, env[key]) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add outputs section
	if len(job.Outputs) > 0 {
		b.WriteString("    outputs:\n")
		// Sort output keys for consistent output
		outputKeys := sliceutil.SortedKeys(job.Outputs)

		for _, key := range outputKeys {
			fmt.Fprintf(b, "      %s: %s\n", key, job.Outputs[key]) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Check if this is a reusable workflow call
	if job.Uses != "" {
		jobLog.Printf("Rendering reusable workflow call: %s uses=%s with=%d secrets=%d", job.Name, job.Uses, len(job.With), len(job.Secrets))
		// Add uses directive for reusable workflow
		fmt.Fprintf(b, "    uses: %s\n", job.Uses) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

		// Add with parameters if present
		if len(job.With) > 0 {
			b.WriteString("    with:\n")
			// Sort keys for consistent output
			withKeys := sliceutil.SortedKeys(job.With)

			for _, key := range withKeys {
				value := job.With[key]
				// Format the value based on its type
				switch v := value.(type) {
				case string:
					fmt.Fprintf(b, "      %s: %s\n", key, v) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				case int, int64, float64:
					fmt.Fprintf(b, "      %s: %v\n", key, v) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				case bool:
					fmt.Fprintf(b, "      %s: %t\n", key, v) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				default:
					fmt.Fprintf(b, "      %s: %v\n", key, v) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				}
			}
		}

		// Add secrets if present
		if job.SecretsInherit {
			b.WriteString("    secrets: inherit\n")
		} else if len(job.Secrets) > 0 {
			b.WriteString("    secrets:\n")
			// Sort secret keys for consistent output
			secretKeys := sliceutil.SortedKeys(job.Secrets)

			for _, key := range secretKeys {
				fmt.Fprintf(b, "      %s: %s\n", key, job.Secrets[key]) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}
	} else {
		// Add steps section (only for non-reusable workflow jobs)
		if len(job.Steps) > 0 {
			b.WriteString("    steps:\n")
			for _, step := range job.Steps {
				// Each step is already formatted with proper indentation
				b.WriteString(step)
			}
		}
	}

	// Add newline after each job for proper formatting
	b.WriteString("\n")
}

func buildRenderedJobEnv(job *Job) map[string]string {
	if job == nil {
		return nil
	}
	env := maps.Clone(job.Env)
	if job.Name == string(constants.ConclusionJobName) {
		if env == nil {
			env = make(map[string]string)
		}
		// Dependencies can be added after conclusion's steps are built. Project only
		// their results at render time so private or large outputs never enter env.
		results := make(map[string]map[string]string, len(job.Needs))
		for _, id := range job.Needs {
			results[id] = map[string]string{"result": fmt.Sprintf("${{ needs.%s.result }}", id)}
		}
		resultsJSON, err := json.Marshal(results)
		if err != nil {
			panic(fmt.Sprintf("BUG: failed to marshal conclusion job results: %v", err))
		}
		env["GH_AW_JOB_RESULTS"] = fmt.Sprintf("%q", resultsJSON)
	}
	if shouldInjectRuntimeFeaturesEnv(job) {
		if env == nil {
			env = make(map[string]string)
		}
		if _, exists := env[runtimeFeaturesEnvVarName]; !exists {
			env[runtimeFeaturesEnvVarName] = runtimeFeaturesEnvVarExpression
		}
	}
	return env
}

func shouldInjectRuntimeFeaturesEnv(job *Job) bool {
	if job == nil || job.Uses != "" {
		return false
	}
	if job.Name == string(constants.ReportExperimentsJobName) && !job.experimentsBrokerReporter {
		return false
	}
	_, ok := runtimeFeaturesBuiltInJobNames[job.Name]
	return ok
}
