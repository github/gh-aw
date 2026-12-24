package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"

	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var experimentsLog = logger.New("workflow:compiler_experiments")

// experimentsCacheDir is the runtime directory where the experiment state file is stored.
const experimentsCacheDir = "/tmp/gh-aw/experiments"

// experimentStateFile is the path to the experiment run-ledger JSONL file written by pick_experiment.cjs.
const experimentStateFile = experimentsCacheDir + "/state.jsonl"

// experimentsBranchPrefix is the git branch prefix used when storage: repo is selected.
// Branches are named "experiments/{sanitizedWorkflowID}".
const experimentsBranchPrefix = "experiments"

// experimentsBranchName returns the git branch name used for repo-based experiment storage.
// Format: "experiments/{sanitizedWorkflowID}"
func experimentsBranchName(workflowID string) string {
	return WorkflowStateBranchName(experimentsBranchPrefix, workflowID)
}

// WorkflowStateBranchName returns a durable state branch name using
// "{prefix}/{sanitizedWorkflowID}" format.
func WorkflowStateBranchName(prefix, workflowID string) string {
	sanitized := SanitizeWorkflowIDForCacheKey(workflowID)
	if sanitized == "" {
		sanitized = "default"
	}
	return path.Join(prefix, sanitized)
}

// ParseExperimentMetricEvalReference returns the referenced eval question ID when metric
// declares an eval-backed success metric.
func ParseExperimentMetricEvalReference(metric string) (string, bool) {
	return experiments.ParseMetricEvalReference(metric)
}

// ParseExperimentMetricGraderReference returns the referenced grader ID when metric
// declares a grader-backed metric.
func ParseExperimentMetricGraderReference(metric string) (string, bool) {
	return experiments.ParseMetricGraderReference(metric)
}

// ParseExperimentMetricOutcomeReference returns the adoption kind for a supported
// adoption:<kind> metric. An unrecognized kind retains the prefix match with an empty kind.
func ParseExperimentMetricOutcomeReference(metric string) (string, bool) {
	return experiments.ParseMetricOutcomeReference(metric)
}

// generateExperimentSteps creates the steps that pick and upload A/B experiment variants.
//
// When storage is "cache" (legacy) the steps are:
//  1. Restore experiment cache   – actions/cache/restore keyed by workflow ID
//  2. Pick variants              – pick_experiment.cjs (reads/writes state.jsonl/state.json, sets step outputs,
//     writes a Markdown step summary); outputs: one per experiment (e.g. "caveman=yes") + "experiments" JSON blob
//  3. Save experiment cache      – actions/cache/save keyed by workflow ID
//  4. Upload experiment artifact – actions/upload-artifact named "{workflowID}-experiment"
//
// When storage is "repo" (default) the steps are:
//  1. Restore experiment state from git – load_experiment_state_from_repo.cjs fetches state.jsonl/state.json
//     from the "experiments/{sanitizedID}" branch via the GitHub API (read-only; falls back to
//     empty state when the branch/file does not yet exist)
//  2. Pick variants              – same as cache mode
//  3. Upload experiment artifact – same as cache mode (NO cache save; a separate push job commits state)
func (c *compilation) generateExperimentSteps(data *WorkflowData) []actions.Step {
	cfg := data.Experiments
	if len(cfg.Experiments) == 0 {
		return nil
	}
	storage := cfg.EffectiveStorage()
	experimentsLog.Printf("Generating experiment steps for %d experiment(s): %v (storage=%s)", len(cfg.Experiments), sliceutil.SortedKeys(cfg.Experiments), storage)
	id := SanitizeWorkflowIDForCacheKey(data.WorkflowID)
	refs := c.references().generated
	pin := refs.Pin("actions/github-script")
	var steps []actions.Step
	key := "experiments-" + id + "-"
	switch storage {
	case experiments.StorageBroker:
		steps = append(steps, initializeBrokerExperimentStateStep(actions.StepOptions{}))
	case experiments.StorageCache:
		restore := actions.ActionStep{Uses: refs.StrictPin("actions/cache/restore")}
		restore.Name, restore.ID = "Restore experiment state", "restore-experiment-cache"
		restore.SetWith("key", actions.Literal(key+"${{ github.run_id }}"))
		restore.SetWith("restore-keys", actions.Literal(key))
		restore.SetWith("path", actions.Literal(experimentsCacheDir))
		steps = append(steps, restore)
	default:
		restore := activationScript(pin, "Restore experiment state from git", "restore-experiment-state", "load_experiment_state_from_repo.cjs", "")
		restore.SetEnv("GH_AW_EXPERIMENT_STATE_FILE", actions.Literal(experimentStateFile))
		restore.SetEnv("GH_AW_EXPERIMENT_STATE_DIR", actions.Literal(experimentsCacheDir))
		restore.SetEnv("GH_AW_EXPERIMENT_BRANCH", actions.Literal(experimentsBranchName(data.WorkflowID)))
		steps = append(steps, restore)
	}
	if usesExperimentsBroker(data) {
		pick := runnerTempScriptStep(pin, "const { assign } = require('"+SetupActionDestination+"/experiments_broker.cjs');\nawait assign({core});\n")
		pick.Name, pick.ID = "Pick experiment variants", "pick-experiment"
		setExperimentBrokerEnv(&pick.StepOptions, cfg, data.WorkflowID, artifactPrefixExprForActivationJob(data))
		steps = append(steps, pick)
	} else {
		pick := activationScript(pin, "Pick experiment variants", "pick-experiment", "pick_experiment.cjs", "")
		pick.SetEnv("GH_AW_EXPERIMENT_SPEC", actions.Literal(buildExperimentSpecJSON(cfg.Experiments)))
		pick.SetEnv("GH_AW_EXPERIMENT_STATE_FILE", actions.Literal(experimentStateFile))
		pick.SetEnv("GH_AW_EXPERIMENT_STATE_DIR", actions.Literal(experimentsCacheDir))
		pick.SetEnv("GH_AW_HARNESS_VERSION", actions.Literal(experimentHarnessVersion(data.Document)))
		steps = append(steps, pick)
	}
	if storage == experiments.StorageCache && !cfg.DryRunSuppressed {
		save := actions.ActionStep{Uses: refs.StrictPin("actions/cache/save")}
		save.Name, save.If = "Save experiment state", actions.Literal("always()")
		save.SetWith("key", actions.Literal(key+"${{ github.run_id }}"))
		save.SetWith("path", actions.Literal(experimentsCacheDir))
		steps = append(steps, save)
	}
	upload := actions.ActionStep{Uses: refs.StrictPin("actions/upload-artifact")}
	upload.Name, upload.If = "Upload experiment artifact", actions.Literal("always()")
	upload.SetWith("name", actions.Literal(experimentArtifactUploadName(data, id)))
	upload.SetWith("path", actions.Literal(experimentsCacheDir))
	upload.SetWith("if-no-files-found", actions.Literal("ignore"))
	upload.SetWith("retention-days", actions.Number(30))
	return append(steps, upload)
}

func experimentHarnessVersion(doc WorkflowDocument) string {
	switch {
	case doc.FrontmatterHash == "" && doc.BodyHash == "":
		return "unknown"
	case doc.FrontmatterHash == "":
		return doc.BodyHash
	case doc.BodyHash == "":
		return doc.FrontmatterHash
	default:
		return doc.FrontmatterHash + ":" + doc.BodyHash
	}
}

// Both shorthand and object declarations resolve to full configs. encoding/json
// sorts the experiment names for deterministic output.
func buildExperimentSpecJSON(configs map[string]*ExperimentConfig) string {
	spec, _ := json.Marshal(configs) //nolint:jsonmarshalignoredeerror // Decoded experiments contain only JSON-safe values, including finite numbers.
	return string(spec)
}

// ExperimentExpressionMappings generates ExpressionMapping entries for all declared experiments.
//
// Each mapping maps the env-var name derived from "experiments.NAME"
// (e.g. GH_AW_EXPERIMENTS_CAVEMAN) to the step output expression
// "steps.pick-experiment.outputs.NAME".
//
// Adding these mappings to both expressionMappings and allExpressionMappings ensures:
//   - The "Interpolate variables and render templates" step has
//     GH_AW_EXPERIMENTS_NAME set from the step output, so that interpolate_prompt.cjs
//     can substitute __GH_AW_EXPERIMENTS_NAME__ placeholders BEFORE template rendering.
//   - The "Substitute placeholders" step can replace any remaining __GH_AW_EXPERIMENTS_NAME__
//     occurrences that were produced by the runtime-import mechanism.
func ExperimentExpressionMappings(experiments map[string][]string) []*ExpressionMapping {
	names := sliceutil.SortedKeys(experiments)
	mappings := make([]*ExpressionMapping, 0, len(names))
	for _, name := range names {
		envVar := ExperimentEnvVarName(name) // e.g. GH_AW_EXPERIMENTS_CAVEMAN
		// The step output expression resolves to the variant selected at runtime.
		// The step ID "pick-experiment" is defined by generateExperimentSteps (the step with
		// `id: pick-experiment` in the activation job).
		content := "steps.pick-experiment.outputs." + name // e.g. steps.pick-experiment.outputs.caveman
		original := "${{ experiments." + name + " }}"      // original expression in the markdown

		mappings = append(mappings, &ExpressionMapping{
			Original: original,
			EnvVar:   envVar,
			Content:  content,
		})
	}
	return mappings
}

var experimentReferencePrefix = []string{"experiments"}

// activationOutputsPrefix and pickExperimentOutputsPrefix are the two forms an experiment
// variant reference can take once rewritten out of the `experiments.<name>` placeholder:
// the activation job's own output (readable from any other job via `needs`), and the
// pick-experiment step's output (readable only from within the activation job itself,
// since a job cannot reference its own outputs via `needs`). Centralizing these prefixes
// keeps rewriteDeclaredExperimentNames and RewriteActivationOutputsToLocalStepOutputs in sync.
const (
	activationOutputsPrefix     = "needs.activation.outputs."
	pickExperimentOutputsPrefix = "steps.pick-experiment.outputs."
)

var activationOutputReferencePrefix = []string{"needs", "activation", "outputs"}

func rewriteDeclaredExperimentNames(s string, experiments map[string][]string, prefix []string, replacementPrefix string) string {
	if len(experiments) == 0 {
		return s
	}
	return rewriteExpressionReferences(s, prefix, func(name string) (string, bool) {
		_, declared := experiments[name]
		return replacementPrefix + name, declared
	})
}

// Only complete access paths are rewritten; string literals and properties of
// another value are not compiler placeholders.
func rewriteExpressionReferences(s string, prefix []string, replace func(string) (string, bool)) string {
	var b strings.Builder
	last := 0
	spans, err := actionslanguageservice.ExtractExpressions(s)
	if err != nil {
		return s
	}
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil {
			continue
		}
		actionslanguageservice.Walk(expression, func(node *actionslanguageservice.Expression) bool {
			path, ok := actionslanguageservice.Reference(node)
			if !ok {
				return true
			}
			index := len(prefix)
			if index >= 0 && index < len(path) && len(path) == index+1 && conditions.ReferenceHasPrefix(path, prefix) {
				if replacement, changed := replace(path[index]); changed {
					start, end := span.Start+3+node.Start, span.Start+3+node.End
					b.WriteString(s[last:start])
					b.WriteString(replacement)
					last = end
				}
			}
			return false
		})
	}
	b.WriteString(s[last:])
	return b.String()
}

// RewriteExperimentsReferenceForDownstreamJobs rewrites `experiments.<name>` references in s
// (for names declared in experiments) to `needs.activation.outputs.<name>`. Use this for
// expressions evaluated in any job other than activation (agent, detection, conclusion,
// safe-outputs, etc.), where the experiment variant is exposed via the activation job's
// outputs (see buildActivationJob).
func RewriteExperimentsReferenceForDownstreamJobs(s string, experiments map[string][]string) string {
	return rewriteDeclaredExperimentNames(s, experiments, experimentReferencePrefix, activationOutputsPrefix)
}

// RewriteActivationOutputsToLocalStepOutputs converts `needs.activation.outputs.<name>`
// references (as produced by RewriteExperimentsReferenceForDownstreamJobs, for names declared
// in experiments) back into `steps.pick-experiment.outputs.<name>`. Use this when a value
// already rewritten for downstream jobs must instead be evaluated inside the activation job
// itself, where a job cannot reference its own outputs via `needs`. Only declared experiment
// names are rewritten, so an unrelated `needs.activation.outputs.*` reference (not produced by
// the experiments rewrite) is left untouched.
func RewriteActivationOutputsToLocalStepOutputs(s string, experiments map[string][]string) string {
	return rewriteDeclaredExperimentNames(s, experiments, activationOutputReferencePrefix, pickExperimentOutputsPrefix)
}

// experimentArtifactUploadName returns the artifact name used when uploading the experiment
// artifact from the activation job.
// For workflow_call workflows the runtime prefix expression is prepended.
// For regular workflows the sanitized workflow ID is used as a prefix so the artifact name
// uniquely identifies the producing workflow (e.g. "smokecopilot-experiment").
// An empty sanitizedID falls back to the base name for defensive compatibility; in practice
// the compiler always sets a non-empty WorkflowID before this function is called.
func experimentArtifactUploadName(data *WorkflowData, sanitizedID string) string {
	if hasWorkflowCallTrigger(data.Triggers.YAML) {
		return artifactPrefixExprForActivationJob(data) + constants.ExperimentArtifactName.String()
	}
	if sanitizedID == "" {
		return constants.ExperimentArtifactName.String()
	}
	return sanitizedID + "-" + constants.ExperimentArtifactName.String()
}

// experimentArtifactDownloadName returns the artifact name used when downloading the experiment
// artifact from a downstream job.
// For workflow_call workflows the runtime prefix expression is prepended.
// For regular workflows the sanitized workflow ID is used as a prefix, matching the name
// produced by experimentArtifactUploadName.
// An empty sanitizedID falls back to the base name for defensive compatibility; in practice
// the compiler always sets a non-empty WorkflowID before this function is called.
func experimentArtifactDownloadName(data *WorkflowData) string {
	if hasWorkflowCallTrigger(data.Triggers.YAML) {
		return artifactPrefixExprForDownstreamJob(data) + constants.ExperimentArtifactName.String()
	}
	sanitizedID := SanitizeWorkflowIDForCacheKey(data.WorkflowID)
	if sanitizedID == "" {
		return constants.ExperimentArtifactName.String()
	}
	return sanitizedID + "-" + constants.ExperimentArtifactName.String()
}

// usageExperimentArtifactName returns the experiment artifact name the conclusion job downloads
// so experiment state and assignments can be staged into the usage artifact. It returns an
// empty string when no experiments are declared.
func usageExperimentArtifactName(data *WorkflowData) string {
	if len(data.Experiments.Experiments) == 0 {
		return ""
	}
	return experimentArtifactDownloadName(data)
}

// buildExperimentArtifactDownloadSteps creates a download step for the experiment artifact.
// The artifact is downloaded to experimentsCacheDir so the detection agent can read the
// current variant assignments from state.jsonl/state.json.
// The step is a no-op when no experiments are declared.
// pinAction resolves the download-artifact action reference; pass c.getActionPin from Compiler methods.
func buildExperimentArtifactDownloadSteps(data *WorkflowData, pinAction func(string) string) []actions.Step {
	if len(data.Experiments.Experiments) == 0 {
		return nil
	}
	artifactName := experimentArtifactDownloadName(data)
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName: artifactName,
		DownloadPath: experimentsCacheDir + "/",
		StepName:     "Download experiment artifact",
	}, pinAction)
}

// buildPushExperimentsStateJob creates a job that downloads the experiment-state artifact and
// commits it to a git branch ("experiments/{sanitizedID}") for durable storage across runs.
// Returns nil when there are no experiments or the storage mode is not "repo".
func (c *compilation) buildPushExperimentsStateJob(data *WorkflowData) (*Job, error) {
	if len(data.Experiments.Experiments) == 0 || data.Experiments.EffectiveStorage() != experiments.StorageRepo {
		return nil, nil
	}

	experimentsLog.Printf("Building push_experiments_state job (branch=%s)", experimentsBranchName(data.WorkflowID))
	setup := c.prepareStateCheckout(data, pushExperimentsStateJobName)
	return buildPushExperimentsStateJob(c.references().generated, setup, c.formatFrameworkJobRunsOn(data), experimentArtifactDownloadName(data), experimentsBranchName(data.WorkflowID)), nil
}

func buildPushExperimentsStateJob(refs actionrefs.References, setup stateJobSetup, runsOn, artifact, branch string) *Job {
	steps := setup.steps
	setup.slots = append(setup.slots, generatedAt(len(steps), mergedArtifactDownload("Download experiment artifact", artifact, experimentsCacheDir, refs.StrictPin("actions/download-artifact"))))
	setup.slots = append(setup.slots, generatedAt(len(steps), buildPushExperimentsStateScriptStep(refs, branch)))
	job := &Job{
		Name:        pushExperimentsStateJobName,
		RunsOn:      runsOn,
		If:          pushExperimentsStateJobCondition(),
		Permissions: permissions.NewContentsWrite(),
		Needs:       []string{string(constants.ActivationJobName)},
	}
	setup.stepSlots = setup.finish(refs, steps)
	job.addSetup(setup.setupResult)
	return job
}

func buildPushExperimentsStateScriptStep(refs actionrefs.References, branch string) actions.Step {
	step := statePushScript(refs, "Push experiment state to git", "push_experiments_state", "push_experiment_state.cjs")
	step.SetEnv("GH_AW_EXPERIMENT_STATE_DIR", actions.Literal(experimentsCacheDir))
	step.SetEnv("GH_AW_EXPERIMENT_BRANCH", actions.Literal(branch))
	return step
}

func pushExperimentsStateJobCondition() string {
	activationSucceeded := BuildEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.ActivationJobName)),
		BuildStringLiteral("success"),
	)
	notCancelled := &conditions.NotNode{Child: BuildFunctionCall("cancelled")}
	return RenderCondition(BuildAnd(BuildAnd(BuildFunctionCall("always"), notCancelled), activationSucceeded))
}
