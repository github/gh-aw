package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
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
	appTokens                  appTokenOrigins
	Name                       string
	DisplayName                string // Optional display name for the job (name property in YAML)
	RunsOn                     any
	RunnerComment              string
	workflowRunner             bool
	customFields               bool
	quoteEnvironment           bool
	If                         string
	HasWorkflowRunSafetyChecks bool // If true, the job's if condition includes workflow_run safety checks
	PermissionsComment         string
	Permissions                *Permissions
	AuthoredPermissions        *Permissions
	permissionLayout           permissionLayout
	CacheMode                  string
	TimeoutMinutes             int
	TimeoutMinutesExpression   string
	Concurrency                any               // Job-level concurrency configuration
	Environment                any               // Job environment configuration
	Defaults                   map[string]any    // Job-level run defaults
	Strategy                   map[string]any    // Job strategy configuration (matrix strategy)
	Container                  any               // Job container configuration
	Services                   map[string]any    // Job services configuration
	Snapshot                   any               // Job snapshot configuration
	CancelTimeoutMinutes       any               // Job cancellation timeout
	Env                        map[string]string // Job-level environment variables
	ContinueOnError            *bool             // continue-on-error flag for the job (nil means unset)
	steps                      jobsteps.List
	setup                      setupRequirements
	storage                    storageRequirements
	hasSecretMaskingSteps      bool
	Needs                      []string          // Job dependencies (needs clause)
	Outputs                    map[string]string // Plain output values, like Env and Secrets
	actionsCondition           bool
	experimentsBrokerReporter  bool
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

	if err := job.steps.Err(); err != nil {
		return fmt.Errorf("building steps in job %q: %w", job.Name, err)
	}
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
func (jm *JobManager) WriteJobsYAML(b *strings.Builder) error {
	_, err := jm.writeJobsYAML(b)
	return err
}

type checkoutPositions map[string][]int

// The emitted document is authoritative for validation. Keep only the
// positions of generated steps, adjusted for runner-specific insertions.
func (jm *JobManager) writeJobsYAML(b *strings.Builder) (checkoutPositions, error) {
	return jm.writeChangedJobs(b, nil)
}

func (jm *JobManager) writeChangedJobs(b *strings.Builder, changes *jobChanges) (checkoutPositions, error) {
	jobLog.Printf("Rendering %d jobs to YAML", len(jm.jobs))
	b.WriteString("jobs:\n")

	var positions checkoutPositions
	var workflowEnv map[string]any
	if changes != nil {
		workflowEnv = changes.workflowEnv
	}
	for name, job := range jm.ordered {
		steps, err := windowsSteps(job, workflowEnv)
		if err != nil {
			return nil, err
		}
		rendered := *job
		rendered.steps = steps
		if changes != nil {
			if err := changes.apply(&rendered); err != nil {
				return nil, err
			}
		}
		var origins []int
		hasCheckouts := steps.HasCheckouts()
		if hasCheckouts {
			origins = make([]int, steps.Len())
		}
		if err := jm.renderJobWithOrigins(b, &rendered, origins); err != nil {
			return nil, err
		}
		if hasCheckouts {
			if positions == nil {
				positions = make(checkoutPositions)
			}
			positions[name] = origins
		}
	}
	return positions, nil
}

//nolint:largefunc // The renderer preserves the generated workflow field order.
func (jm *JobManager) renderJobWithOrigins(b *strings.Builder, job *Job, origins []int) error {
	jobLog.Printf("Rendering job: %s (steps=%d, needs=%d, reusable=%t)", job.Name, job.steps.Len(), len(job.Needs), job.Uses != "")

	fmt.Fprintf(b, "  %s:\n", job.Name) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

	w := workflowyaml.JobWriter{Builder: b}
	// Add display name if present
	if job.DisplayName != "" {
		w.Field("name", authorYAMLString(job.DisplayName))
	}

	// Add needs clause if there are dependencies
	if len(job.Needs) > 0 {
		if len(job.Needs) == 1 {
			w.Field("needs", job.Needs[0])
		} else {
			w.Section("needs")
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

		if job.actionsCondition || conditions.HasNewlineInStringLiteral(job.If) {
			w.Field("if", "\""+conditions.EscapeForYAMLDoubleQuoted(job.If)+"\"")
		} else if strings.Contains(job.If, "\n") || len(job.If) > int(constants.MaxExpressionLineLength) {
			// Use YAML folded style for multiline expressions or long expressions
			w.Field("if", ">")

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
			w.Field("if", job.If)
		}
	}

	if err := job.writePlacement(b); err != nil {
		return err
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
		w.Field("cache-mode", job.CacheMode)
	}

	if err := job.writeLimits(b); err != nil {
		return err
	}

	// Add continue-on-error only when explicitly set
	if job.ContinueOnError != nil {
		if err := job.writeFields(b, jobField{"continue-on-error", *job.ContinueOnError}); err != nil {
			return err
		}
	}

	writeJobValues(w, "env", buildRenderedJobEnv(job))
	writeJobValues(w, "outputs", job.Outputs)

	// Check if this is a reusable workflow call
	if job.Uses != "" {
		jobLog.Printf("Rendering reusable workflow call: %s uses=%s with=%d secrets=%d", job.Name, job.Uses, len(job.With), len(job.Secrets))
		// Add uses directive for reusable workflow
		w.Field("uses", job.Uses)

		// Add with parameters if present
		if len(job.With) > 0 {
			w.Section("with")
			// Sort keys for consistent output
			withKeys := sliceutil.SortedKeys(job.With)

			for _, key := range withKeys {
				value := job.With[key]
				if text, ok := value.(string); ok {
					value = authorYAMLString(text)
				}
				fmt.Fprintf(b, "      %s: %v\n", key, value) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}

		// Add secrets if present
		if job.SecretsInherit {
			w.Field("secrets", "inherit")
		} else {
			writeJobValues(w, "secrets", job.Secrets)
		}
	} else {
		// Add steps section (only for non-reusable workflow jobs)
		if job.steps.Len() > 0 {
			w.Section("steps")
			if err := job.steps.WriteWithOrigins(b, origins); err != nil {
				return fmt.Errorf("rendering job %q: %w", job.Name, err)
			}
		}
	}

	// Add newline after each job for proper formatting
	b.WriteString("\n")
	return nil
}

func writeJobValues(w workflowyaml.JobWriter, section string, values map[string]string) {
	if len(values) == 0 {
		return
	}
	w.Section(section)
	for _, key := range sliceutil.SortedKeys(values) {
		value := values[key]
		// YAML numbers can exceed float64 even when the local parser sees a string.
		_, numberErr := strconv.ParseFloat(value, 64)
		if numberErr == nil || errors.Is(numberErr, strconv.ErrRange) || actions.NeedsScalarQuotes(value, section == "env") {
			value = strconv.Quote(value)
		}
		fmt.Fprintf(w.Builder, "      %s: %s\n", key, value) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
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
		env["GH_AW_JOB_RESULTS"] = string(resultsJSON)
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
