package workflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var requestContinuationLog = logger.New("workflow:request_continuation")

type RequestContinuationConfig = model.RequestContinuationConfig

func continuationConclusion(config *RequestContinuationConfig) conclusionReport {
	if config == nil {
		return conclusionReport{}
	}
	return conclusionReport{step: &GitHubScriptStepConfig{
		StepName:      "Record continuation request",
		StepID:        "request_continuation",
		CustomEnvVars: buildTemplatableIntEnvVar("GH_AW_REQUEST_CONTINUATION_MAX", config.Max),
		Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/record_request_continuation.cjs'); await main();",
		ScriptFile:    "record_request_continuation.cjs",
	}}
}

// isQueueRoutedRequestContinuation reports whether a worker queues its successor.
func isQueueRoutedRequestContinuation(config *SafeOutputsConfig) bool {
	route := safeoutputs.RequestContinuationRoute(config)
	return route == safeoutputs.RequestContinuationRouteWorkqueue || route == safeoutputs.RequestContinuationRouteIssue
}

func (c *operation) resolveContinuationTarget(outputs *SafeOutputsConfig, markdownPath string) error {
	if safeoutputs.RequestContinuationRoute(outputs) != safeoutputs.RequestContinuationRouteDispatch {
		return nil
	}
	config := outputs.RequestContinuation
	file, awContext, err := resolveRequestContinuationDispatchTarget(&c.workflowReads, config.Workflow, markdownPath, c.getSharedImportCache())
	if err != nil {
		return err
	}
	config.WorkflowFile = file
	config.AWContext = awContext
	return nil
}

func validateRequestContinuationRoute(data *WorkflowData) error {
	if data == nil || data.SafeOutputs == nil || data.SafeOutputs.RequestContinuation == nil {
		return nil
	}
	config := data.SafeOutputs.RequestContinuation
	if config.ParseError != nil {
		return config.ParseError
	}
	switch config.Route {
	case "":
		return nil
	case safeoutputs.RequestContinuationRouteWorkqueue, safeoutputs.RequestContinuationRouteIssue:
		if !isWorkQueueEnabled(data) || !isWorkQueueWorker(data) {
			return fmt.Errorf("safe-outputs.request-continuation.route: %s requires an assignment-bound work-queue worker (tools.work-queue.worker: true); ordinary workflows use route: dispatch", config.Route)
		}
	case safeoutputs.RequestContinuationRouteDispatch:
		if isWorkQueueEnabled(data) {
			return errors.New("safe-outputs.request-continuation.route: dispatch requires an ordinary workflow; work-queue participants use route: workqueue or issue")
		}
		if hasWorkflowCallTrigger(data.Triggers.YAML) {
			return errors.New("safe-outputs.request-continuation.route: dispatch is not supported for workflow_call workflows; the follow-up must be dispatched by the repository that owns the target")
		}
	default:
		return fmt.Errorf("safe-outputs.request-continuation.route: unsupported route %q", config.Route)
	}
	if config.Max != nil && *config.Max != "1" {
		return errors.New("safe-outputs.request-continuation.max: a routed continuation accepts exactly one request; omit max or set max: 1")
	}
	requestContinuationLog.Printf("Validated request-continuation route=%s max_depth=%d", config.Route, safeoutputs.RequestContinuationMaxDepth(config))
	return nil
}

// resolveRequestContinuationDispatchTarget resolves one local workflow ID with the
// dispatch-workflow resolution order (.lock.yml, plain YAML, same-batch Markdown) and
// checks it can be called with exactly gh_aw_continuation (plus compiler-filled aw_context).
func resolveRequestContinuationDispatchTarget(reads *workflowReadRecorder, name, markdownPath string, caches ...*parser.ImportCache) (string, bool, error) {
	field := "safe-outputs.request-continuation.workflow"
	if name == "" || !safeoutputs.RequestContinuationWorkflowIDPattern.MatchString(name) || strings.Contains(name, "..") {
		return "", false, fmt.Errorf("%s: must be one literal workflow ID in this repository", field)
	}
	if name == getCurrentWorkflowName(markdownPath) || name == GetWorkflowIDFromPath(markdownPath) {
		return "", false, fmt.Errorf("%s: %q is this workflow; a continuation must dispatch a different workflow", field, name)
	}
	target, err := findWorkflowFile(reads, name, markdownPath)
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", field, err)
	}
	extension, found := resolveWorkflowExtension(target)
	if !found {
		return "", false, fmt.Errorf("%s: workflow %q not found in %s (checked %s.lock.yml, %s.yml, %s.yaml, %s.md)", field, name, constants.GetWorkflowDir(), name, name, name, name)
	}
	if err := rejectWorkQueueDispatchTarget(field, name, target, caches...); err != nil {
		return "", false, err
	}
	if err := validateDispatchTargetRepresentations(field, name, target, caches...); err != nil {
		return "", false, err
	}
	awContext, err := workflowHasAwContextInput(target, name, caches...)
	if err != nil {
		return "", false, fmt.Errorf("%s: inspect %q: %w", field, name, err)
	}
	return name + extension, awContext, nil
}

// rejectWorkQueueDispatchTarget rejects a target whose source or compiled lock is a
// work-queue workflow; queue work continues through the workqueue or issue route.
func rejectWorkQueueDispatchTarget(field, name string, target *findWorkflowFileResult, caches ...*parser.ImportCache) error {
	if target.mdExists {
		queue, err := mdHasWorkQueueTools(target.mdPath, caches...)
		if err != nil {
			return fmt.Errorf("%s: inspect %q: %w", field, name, err)
		}
		if queue {
			return fmt.Errorf("%s: %q is a work-queue workflow; queue work is continued with route: workqueue or issue, not dispatched directly", field, name)
		}
	}
	if target.lockExists {
		protocol, err := lockHasWorkQueueProtocol(target.lockPath)
		if err != nil {
			return fmt.Errorf("%s: inspect compiled %q: %w", field, name, err)
		}
		if protocol {
			return fmt.Errorf("%s: compiled %q is a work-queue worker; recompile it or choose an ordinary workflow", field, name)
		}
	}
	return nil
}

// validateDispatchTargetRepresentations checks every representation that exists so a
// stale compiled target cannot hide a changed source contract (and the source cannot
// hide a stale compiled one).
func validateDispatchTargetRepresentations(field, name string, target *findWorkflowFileResult, caches ...*parser.ImportCache) error {
	type representation struct {
		label  string
		inputs func() (map[string]any, bool, error)
	}
	var representations []representation
	if target.lockExists {
		representations = append(representations, representation{"compiled " + filepath.Base(target.lockPath), func() (map[string]any, bool, error) {
			return yamlWorkflowDispatchInputs(target.lockPath)
		}})
	} else if target.ymlExists {
		representations = append(representations, representation{filepath.Base(target.ymlPath), func() (map[string]any, bool, error) {
			return yamlWorkflowDispatchInputs(target.ymlPath)
		}})
	}
	if target.mdExists {
		representations = append(representations, representation{"source " + filepath.Base(target.mdPath), func() (map[string]any, bool, error) {
			dispatch, err := mdHasWorkflowDispatch(target.mdPath, caches...)
			if err != nil || !dispatch {
				return nil, false, err
			}
			inputs, err := extractMDWorkflowDispatchInputs(target.mdPath, caches...)
			return inputs, true, err
		}})
	}
	for _, rep := range representations {
		inputs, dispatch, err := rep.inputs()
		if err != nil {
			return fmt.Errorf("%s: read %s: %w", field, rep.label, err)
		}
		if !dispatch {
			return fmt.Errorf("%s: %s of %q does not support workflow_dispatch", field, rep.label, name)
		}
		if err := validateRequestContinuationReceiverInputs(inputs); err != nil {
			return fmt.Errorf("%s: %s of %q %w", field, rep.label, name, err)
		}
	}
	return nil
}

// yamlWorkflowDispatchInputs returns the workflow_dispatch inputs of a YAML workflow and
// whether it declares workflow_dispatch at all.
func yamlWorkflowDispatchInputs(path string) (map[string]any, bool, error) {
	workflow, err := readWorkflowYAML(path)
	if err != nil {
		return nil, false, err
	}
	onSection, ok := workflow["on"]
	if !ok || !containsWorkflowDispatch(onSection) {
		return nil, false, nil
	}
	return extractInputsFromParsedWorkflow(workflow, "workflow_dispatch"), true, nil
}

func validateRequestContinuationReceiverInputs(inputs map[string]any) error {
	for _, reserved := range []string{WorkQueueAssignmentInputName, "work_queue_claim"} {
		if _, present := inputs[reserved]; present {
			return fmt.Errorf("accepts the work-queue input %q; queue workers cannot be dispatch continuation targets", reserved)
		}
	}
	declared, ok := inputs[safeoutputs.RequestContinuationInputName]
	if !ok {
		return fmt.Errorf("must declare a workflow_dispatch string input %q to receive a continuation", safeoutputs.RequestContinuationInputName)
	}
	var definition map[string]any
	if fields, isMap := declared.(map[string]any); isMap {
		definition = fields
	}
	if kind, present := definition["type"]; present && kind != "string" {
		return fmt.Errorf("must declare input %q with type: string", safeoutputs.RequestContinuationInputName)
	}
	if value, present := definition["default"]; present && value != nil && value != "" {
		return fmt.Errorf("must not give input %q a nonempty default", safeoutputs.RequestContinuationInputName)
	}
	for _, name := range safeoutputs.SortedMapKeys(inputs) {
		if name == safeoutputs.RequestContinuationInputName || name == AwContextInputName {
			continue
		}
		definition, isMap := inputs[name].(map[string]any)
		if !isMap {
			continue
		}
		if required, isBool := definition["required"].(bool); !isBool || !required {
			continue
		}
		if value, present := definition["default"]; present && value != nil && value != "" {
			continue
		}
		return fmt.Errorf("requires input %q without a default; a continuation sends only %q", name, safeoutputs.RequestContinuationInputName)
	}
	return nil
}

// workQueueWorkerContinuationRoute returns the effective request-continuation route of
// a worker source, resolving imported and included safe outputs as worker compilation does.
func (c *compilation) workQueueWorkerContinuationRoute(mdPath string) (string, error) {
	c.settings.workflowReads.recordPath(mdPath)
	content, err := os.ReadFile(mdPath) // #nosec G304 -- discovered in the compiled workflow's own directory
	if err != nil {
		return "", err
	}
	result, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(filepath.Dir(mdPath), c.settings.getSharedImportCache()))
	if err != nil || result == nil {
		return "", err
	}
	source := resolver{operation: c.settings, engineBinding: c.engines}
	resolver := source.inspectionResolver(mdPath, c.settings.getSharedImportCache())
	config := resolver.extractSafeOutputsConfig(result.Frontmatter)
	var imported []string
	if frontmatterDeclaresImports(result.Frontmatter) {
		imports, err := parser.ProcessImportsFromFrontmatterWithSource(result.Frontmatter, filepath.Dir(mdPath), c.settings.getSharedImportCache(), mdPath, string(content))
		if err != nil {
			return "", err
		}
		imported = append(imported, ExtractImportedSafeOutputs(imports.Frontmatters)...)
	}
	included, err := parser.ExpandIncludesForSafeOutputs(result.Markdown, filepath.Dir(mdPath), c.settings.getSharedImportCache())
	if err != nil {
		return "", err
	}
	imported = append(imported, included...)
	if len(imported) > 0 {
		if config, err = resolver.MergeSafeOutputs(config, imported, nil); err != nil {
			return "", err
		}
	}
	if config == nil || config.RequestContinuation == nil {
		return "", nil
	}
	if config.RequestContinuation.ParseError != nil {
		return "", config.RequestContinuation.ParseError
	}
	return config.RequestContinuation.Route, nil
}

// continuationEvidenceStepID binds the producing attempt's agent output for routed
// workflows; its continuation_evidence output becomes an agent job output.
const continuationEvidenceStepID = "bind_continuation_evidence"

// continuationEvidenceExpression is the agent job's bound evidence, read downstream.
func continuationEvidenceExpression() string {
	return fmt.Sprintf("${{ needs.%s.outputs.continuation_evidence }}", constants.AgentJobName)
}

// generateContinuationEvidenceStep hashes the final agent_output.json bytes right before
// the agent output uploads, under the same redaction, envelope and protected-session
// guards, so a later publisher can only route the attempt that produced the request.
func (c *compilation) generateContinuationEvidenceStep(yaml *strings.Builder, data *WorkflowData, protectedSessionCapture bool) {
	if data.SafeOutputs == nil || !safeoutputs.IsRoutedRequestContinuation(data.SafeOutputs) {
		return
	}
	outputPath := constants.TmpGhAwDirSlash + constants.AgentOutputFilename.String()
	if isArcDindTopology(data) {
		if rewritten := rewriteTmpGhAwPathsForArcDind([]string{outputPath}); len(rewritten) > 0 {
			outputPath = rewritten[0]
		}
	}
	condition := "always() && " + secretRedactionSuccessCondition(data) + " && steps.validate_final_recovery_envelopes.outcome == 'success'"
	if protectedSessionCapture {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	yaml.WriteString("      - name: Bind continuation evidence\n")
	yaml.WriteString("        id: " + continuationEvidenceStepID + "\n")
	yaml.WriteString("        if: " + condition + "\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_CONTINUATION_AGENT_OUTPUT: " + outputPath + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/bind_continuation_evidence.cjs');\n")
	yaml.WriteString("            await main({ core });\n")
}

// workQueueContinuationFinishEnv passes the manager's accepted-request receipts, the
// bound evidence and the compiled route policy to the worker finalizer.
func (c *compilation) workQueueContinuationFinishEnv(engines engineBinding, data *WorkflowData) []string {
	config := data.SafeOutputs.RequestContinuation
	env := []string{
		"          GH_AW_WORK_QUEUE_CONTINUATIONS: ${{ steps.process_safe_outputs.outputs.work_queue_continuations }}\n",
		"          GH_AW_CONTINUATION_EVIDENCE: " + continuationEvidenceExpression() + "\n",
		"          GH_AW_AGENT_OUTPUT: ${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}\n",
		"          GH_AW_CONTINUATION_ROUTE: " + fmt.Sprintf("%q", config.Route) + "\n",
		"          GH_AW_CONTINUATION_MAX_DEPTH: " + fmt.Sprintf("%q", strconv.Itoa(safeoutputs.RequestContinuationMaxDepth(config))) + "\n",
	}
	c.addBoundHandlerManagerConfigEnvVar(engines, &env, data)
	return env
}
