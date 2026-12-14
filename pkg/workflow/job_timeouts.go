package workflow

import (
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/goccy/go-yaml"
)

var jobTimeoutsLog = logger.New("workflow:job_timeouts")

const (
	// awfStepTimeoutHeadroomMinutes is added to the GitHub Actions
	// agentic_execution step timeout when AWF enforces a literal
	// container.agentTimeout, so AWF's timer fires, writes its host-owned
	// timeout outcome, and finishes teardown before Actions cancels the step.
	awfStepTimeoutHeadroomMinutes = 2

	// awfAgentJobHeadroomMinutes is reserved above the padded AWF agent
	// execution step in the implicit default agent job timeout to cover
	// pre-agent setup, teardown, and artifact upload.
	awfAgentJobHeadroomMinutes = 10

	// githubActionsMaxStepTimeoutMinutes is GitHub Actions' maximum step
	// timeout-minutes limit on both GitHub-hosted and self-hosted runners.
	githubActionsMaxStepTimeoutMinutes = 360

	// githubHostedRunnerMaxJobTimeoutMinutes is the GitHub Actions job timeout
	// limit on standard GitHub-hosted runners (6 hours).
	githubHostedRunnerMaxJobTimeoutMinutes = 360
)

func safeOutputsJobTimeoutMinutes(data *WorkflowData) int {
	if data.SafeOutputs.TimeoutMinutes > 0 {
		return data.SafeOutputs.TimeoutMinutes
	}
	return 45
}

// resolveAgentJobTimeoutValue returns the timeout-minutes value emitted on the
// generated agent job. The agent job bounds every step of the job (setup,
// agentic execution and teardown), so it is resolved independently from the
// agentic execution step timeout:
//  1. jobs.agent.timeout-minutes
//  2. constants.DefaultAgentJobTimeout (60 minutes)
//
// When top-level timeout-minutes explicitly requests a longer agentic step than
// the built-in job default, the built-in default is raised to cover it. When
// AWF enforces a literal agentTimeout, the implicit default reserves setup and
// artifact-upload headroom above the padded execution step within runner limits.
func resolveAgentJobTimeoutValue(data *WorkflowData) string {
	if override, ok := builtinJobTimeoutOverride(data, string(constants.AgentJobName)); ok {
		return override
	}
	requiredJob := int(constants.DefaultAgentJobTimeout / time.Minute)
	if agentTimeout := awfEnforcedAgentTimeoutMinutes(data); agentTimeout > 0 {
		runnerMax := agentRunnerMaxTimeoutMinutes(data)
		paddedStep := addHeadroomWithinCap(agentTimeout, awfStepTimeoutHeadroomMinutes, minPositive(runnerMax, githubActionsMaxStepTimeoutMinutes))
		if candidate := addHeadroomWithinCap(paddedStep, awfAgentJobHeadroomMinutes, runnerMax); candidate > requiredJob {
			jobTimeoutsLog.Printf("Raising agent job default timeout to %d minutes to cover padded AWF step timeout (%d minutes) and teardown", candidate, paddedStep)
			requiredJob = candidate
		}
	} else if stepMinutes, ok := literalStepTimeoutMinutes(data); ok && stepMinutes > requiredJob {
		jobTimeoutsLog.Printf("Raising agent job default timeout to %d minutes to cover the configured step timeout", stepMinutes)
		requiredJob = stepMinutes
	}
	return strconv.Itoa(requiredJob)
}

// resolveExecutionStepTimeoutValue returns the timeout-minutes value emitted on
// a GitHub Actions agentic_execution step. When AWF enforces a literal
// container.agentTimeout on a non-detection agent step, it adds fixed teardown
// headroom within explicit job-cap and runner limits so AWF's container timeout
// expires before Actions cancels the step.
func resolveExecutionStepTimeoutValue(data *EngineRun) string {
	agentTimeout := awfEnforcedAgentTimeoutMinutes(data)
	if agentTimeout <= 0 {
		return resolveStepTimeoutValue(data)
	}
	capMinutes := agentStepHeadroomCapMinutes(data)
	padded := addHeadroomWithinCap(agentTimeout, awfStepTimeoutHeadroomMinutes, capMinutes)
	return strconv.Itoa(padded)
}

// awfEnforcedAgentTimeoutMinutes returns the literal container.agentTimeout (in
// minutes) enforced by AWF on a non-detection agent execution step, or 0 when
// AWF is disabled, the run is a detection or samples-replay step, the AWF
// version does not accept agentTimeout, or the configured timeout is an
// expression.
func awfEnforcedAgentTimeoutMinutes(input engineInput) int {
	data := engineSettings(input)

	if data == nil || workflowRunPhase(data) == runPhaseDetection || data.Slices.WorkflowPolicy.UseSamples || !isFirewallEnabled(data) {
		return 0
	}
	return resolveAWFAgentTimeoutMinutes(data, getFirewallConfig(data))
}

func agentStepHeadroomCapMinutes(data *EngineRun) int {
	capMinutes := minPositive(agentRunnerMaxTimeoutMinutes(data), githubActionsMaxStepTimeoutMinutes)
	if explicitJobCap, ok := builtinJobTimeoutOverrideMinutes(data, string(constants.AgentJobName)); ok {
		capMinutes = minPositive(capMinutes, explicitJobCap)
	}
	return capMinutes
}

// agentRunnerMaxTimeoutMinutes returns the known GitHub Actions job timeout cap
// for the agent job's runner, or 0 when the runner is self-hosted, custom, or
// expression-based.
func agentRunnerMaxTimeoutMinutes(input engineInput) int {
	data := engineSettings(input)

	if data == nil || strings.TrimSpace(data.RunsOn) == "" {
		return githubHostedRunnerMaxJobTimeoutMinutes
	}
	if strings.Contains(data.RunsOn, "${{") {
		return 0
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(data.RunsOn), &parsed); err != nil {
		return 0
	}
	runsOn, exists := parsed["runs-on"]
	if !exists || runsOn == nil {
		return 0
	}
	if usesUbuntuSlim(runsOn) {
		return ubuntuSlimMaxTimeoutMinutes
	}
	if usesSelfHostedRunner(runsOn) {
		return 0
	}
	labels := extractRunnerLabels(runsOn)
	if len(labels) == 0 {
		return 0
	}
	for _, label := range labels {
		if !isStandardGitHubHostedLabel(label) {
			return 0
		}
	}
	return githubHostedRunnerMaxJobTimeoutMinutes
}

func isStandardGitHubHostedLabel(label string) bool {
	label = strings.ToLower(strings.TrimSpace(label))
	switch label {
	case "macos-latest", "macos-15", "macos-15-intel", "macos-15-large", "macos-14", "macos-14-large", "macos-13", "macos-13-large":
		return true
	default:
		return standardGitHubHostedRunners[label]
	}
}

func minPositive(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 || a < b {
		return a
	}
	return b
}

// addHeadroomWithinCap adds headroom to base without exceeding cap (when
// cap > 0) and without shrinking base below its configured value.
func addHeadroomWithinCap(base, headroom, cap int) int {
	padded := base + headroom
	if cap > 0 && padded > cap {
		if base >= cap {
			return base
		}
		return cap
	}
	return padded
}

// resolveDetectionJobTimeoutValue returns the timeout-minutes value emitted on
// the generated detection job and on its agentic execution step:
//  1. jobs.detection.timeout-minutes
//  2. constants.DefaultDetectionJobTimeout (10 minutes)
func resolveDetectionJobTimeoutValue(input engineInput) string {
	data := engineSettings(input)

	if override, ok := builtinJobTimeoutOverride(data, string(constants.DetectionJobName)); ok {
		return override
	}
	return strconv.Itoa(int(constants.DefaultDetectionJobTimeout / time.Minute))
}

// builtinJobTimeoutOverride returns the jobs.<name>.timeout-minutes value
// configured in frontmatter, if any.
func builtinJobTimeoutOverride(input engineInput, jobName string) (string, bool) {
	data := engineSettings(input)

	minutes, ok := builtinJobTimeoutOverrideMinutes(data, jobName)
	if !ok {
		return "", false
	}
	return strconv.Itoa(minutes), true
}

func builtinJobTimeoutOverrideMinutes(data *EngineRun, jobName string) (int, bool) {
	if data == nil {
		return 0, false
	}
	jobConfig, ok := data.Jobs[jobName].(map[string]any)
	if !ok {
		return 0, false
	}
	job := &Job{}
	if err := extractCustomJobTimeoutMinutes(job, jobName, jobConfig); err != nil {
		// Invalid values are reported by the jobs.<name> validation pass.
		jobTimeoutsLog.Printf("Ignoring invalid jobs.%s.timeout-minutes: %v", jobName, err)
		return 0, false
	}
	if job.TimeoutMinutes > 0 {
		return job.TimeoutMinutes, true
	}
	return 0, false
}

// literalStepTimeoutMinutes returns the agentic execution step timeout when it
// resolves to a compile-time integer. Expressions cannot be compared at compile
// time and report false.
func literalStepTimeoutMinutes(input engineInput) (int, bool) {
	data := engineSettings(input)

	raw := strings.TrimSpace(resolveStepTimeoutValue(data))
	minutes, err := strconv.Atoi(raw)
	if err != nil || minutes <= 0 {
		return 0, false
	}
	return minutes, true
}
