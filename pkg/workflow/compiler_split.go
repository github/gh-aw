package workflow

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"

	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// Keep event facts intact for authorization and event-specific job conditions.
// Only the entry point and workflow-wide scheduling move to the caller.
func validateSplitWorkflow(data *WorkflowData) error {
	servers := data.Tools.MCPConnectionTools()
	if len(collectMCPServerConfiguredMounts(servers)) != 0 || data.MCPScripts.Enabled() {
		return errors.New("split compilation does not support MCP scripts or host mounts; use a remote MCP server")
	}
	for name, server := range servers {
		config, _ := server.(map[string]any)
		if command, _ := config["command"].(string); command != "" {
			return fmt.Errorf("mcp-servers.%s: split compilation requires a remote server or self-contained container instead of a local command", name)
		}
	}
	if data.Triggers.Commands.Slash.Centralized || data.Triggers.Commands.Label.Decentralized {
		return errors.New("split workflows cannot depend on a separate command router; use native event triggers")
	}
	if data.ModelPolicy.AdaptiveSetting.Enabled {
		return errors.New("split compilation does not support model-routing.adaptive because each caller numbers its own runs; set adaptive: false")
	}
	if safeoutputs.RequestContinuationRoute(data.SafeOutputs) == safeoutputs.RequestContinuationRouteDispatch {
		return errors.New("split compilation does not support safe-outputs.request-continuation.route: dispatch because the target would run in the consumer repository; use request-continuation: true for an advisory continuation")
	}
	if feature := unsupportedSplitFeature(data); feature != "" {
		return fmt.Errorf("split compilation does not support %s; remove it from the workflow", feature)
	}
	return nil
}

func unsupportedSplitFeature(data *WorkflowData) string {
	switch {
	case inlineBodyImportRe.MatchString(data.Prompt.PromptMarkdown) || inlineBodyImportRe.MatchString(data.Prompt.MarkdownContent):
		return "runtime imports"
	case !data.Prompt.InlinedImports:
		return "inlined-imports: false"
	case len(data.Document.RepositoryImports) > 0:
		return "repository-only imports"
	case data.AgentFile != "" || data.Document.AgentImportSpec != "":
		return "external agent files"
	case data.EffectiveTools().WorkQueue.Enabled():
		return "tools.work-queue"
	case data.Network.AllowedInput:
		return "network.allowed-input"
	case data.Triggers.ActivationChecks.StaleCheckFull():
		return "on.stale-check: full"
	case len(data.Triggers.ActivationHooks.Steps) > 0:
		return "on.steps"
	}
	for name, raw := range data.Jobs {
		if name == "pre-activation" {
			job, _ := raw.(map[string]any)
			for _, field := range []string{"steps", "pre-steps"} {
				if steps, ok := job[field].([]any); ok && len(steps) > 0 {
					return "jobs.pre-activation." + field
				}
			}
		}
	}
	return ""
}

func warnSplitPortability(warn func(string), data *WorkflowData, markdownPath string) {
	if paths := splitStepSections(data); len(paths) > 0 {
		warn(formatCompilerMessage(markdownPath, "warning", "Split workflow steps ("+strings.Join(paths, ", ")+") can run outside the agent sandbox with the caller's job credentials. Verify they work in the caller's checkout and do not execute untrusted code."))
	}
	for _, ref := range data.Skills.References {
		if !skills.ParseSpec(ref.Skill).IsRemote {
			warn(formatCompilerMessage(markdownPath, "warning", "Split workflows resolve local skills in the caller's checkout. Verify the skills are available there or use pinned remote references."))
			break
		}
	}
	if data.Engine != nil && data.Engine.CopilotSDK {
		warn(formatCompilerMessage(markdownPath, "warning", "Split workflows stage Copilot SDK agents from the caller's repository. Verify the expected agent files are available there."))
		warn(formatCompilerMessage(markdownPath, "warning", "Split workflows also run a caller-relative engine driver and may load caller-checkout SDK package dependencies. Verify the driver and package files are pinned and available."))
	}
}

func splitStepSections(data *WorkflowData) []string {
	var paths []string
	for _, section := range data.AgentStepSections() {
		if len(section.Steps) > 0 {
			paths = append(paths, section.Path)
		}
	}
	if len(data.Triggers.ActivationHooks.Steps) > 0 {
		paths = append(paths, "on.steps")
	}
	for name, raw := range data.Jobs {
		job, _ := raw.(map[string]any)
		for _, field := range []string{"setup-steps", "pre-steps", "steps"} {
			if steps, ok := job[field].([]any); ok && len(steps) > 0 {
				paths = append(paths, "jobs."+name+"."+field)
			}
		}
	}
	if len(data.SecretMasking.Steps) > 0 {
		paths = append(paths, "secret-masking.steps")
	}
	if outputs := data.SafeOutputs; outputs != nil {
		if len(outputs.Steps) > 0 {
			paths = append(paths, "safe-outputs.steps")
		}
		for name, job := range outputs.Jobs {
			if job != nil && len(job.Steps) > 0 {
				paths = append(paths, "safe-outputs.jobs."+name+".steps")
			}
		}
		if detection := outputs.ThreatDetection; detection != nil {
			if len(detection.Steps) > 0 {
				paths = append(paths, "safe-outputs.threat-detection.steps")
			}
			if len(detection.PostSteps) > 0 {
				paths = append(paths, "safe-outputs.threat-detection.post-steps")
			}
		}
	}
	slices.Sort(paths)
	return paths
}

type splitPlan struct {
	permissions map[string]string
	runner      any
}

const splitSuccessCondition = "needs.split_contract.result == 'success'"

func planSplitJobs(jobs *JobManager) (*splitPlan, error) {
	plan := &splitPlan{permissions: map[string]string{}}
	hasPreActivation := false
	for _, job := range jobs.ordered {
		if job.Name == "pre_activation" {
			hasPreActivation = true
			break
		}
	}
	for name, job := range jobs.ordered {
		if name == "split_contract" || job.Uses != "" || job.SecretsInherit {
			return nil, fmt.Errorf("jobs.%s: split compilation does not support nested workflow calls or reserved job IDs", name)
		}
		if name == "activation" {
			plan.runner = job.RunsOn
		}
		p := job.Permissions.ForJob()
		if p.Shorthand != "" && p.Shorthand != "none" {
			return nil, fmt.Errorf("jobs.%s: use explicit permission scopes for split compilation", name)
		}
		for scope, level := range p.Permissions {
			mergeSplitGrant(plan.permissions, string(scope), string(level))
		}
		// Gate even jobs with always() and failure(), not only graph roots.
		guard := splitSuccessCondition
		if hasPreActivation && name != "pre_activation" && name != "activation" && name != "conclusion" {
			guard += " && needs.pre_activation.outputs.activated == 'true'"
		}
		if job.If != "" {
			existing := conditions.StripExpressionWrapper(job.If)
			if !isGatewayProvenanceCondition(existing) {
				return nil, fmt.Errorf("jobs.%s.if: expected one condition for split compilation", name)
			}
			guard += " && (" + existing + ")"
		}
		job.If = "${{ " + guard + " }}"
		job.actionsCondition = true
		job.Needs = append(job.Needs, "split_contract")
		if hasPreActivation && name != "pre_activation" && name != "activation" && name != "conclusion" {
			job.Needs = append(job.Needs, "pre_activation")
		}
		if name == "activation" || name == "conclusion" {
			if job.Env == nil {
				job.Env = map[string]string{}
			}
			job.Env["GH_AW_SPLIT_SIGNATURE"] = "${{ inputs.split_signature }}"
			job.Env["GH_AW_SPLIT_FORMAT_VERSION"] = "${{ inputs.split_format_version }}"
			job.Env["GH_AW_SPLIT_CALLER"] = "${{ github.workflow_ref }}"
			job.Env["GH_AW_SPLIT_CALLEE"] = "${{ needs.split_contract.outputs.callee }}"
			job.Env["GH_AW_SPLIT_CALLEE_SHA"] = "${{ needs.split_contract.outputs.sha }}"
		}
	}
	if isEmptyRunsOnValue(plan.runner) || strings.Contains(fmt.Sprint(plan.runner), "needs.") {
		return nil, errors.New("split activation requires an independent runner")
	}
	return plan, nil
}

func splitEvents(value any) (map[string]any, error) {
	events := map[string]any{}
	switch v := value.(type) {
	case map[string]any:
		events = v
	case string:
		events[v] = nil
	case []any:
		for _, key := range v {
			name, ok := key.(string)
			if !ok {
				return nil, errors.New("invalid split event name")
			}
			events[name] = nil
		}
	default:
		return nil, errors.New("missing split events")
	}
	return events, nil
}

const splitProtocol = "github-event/dispatch-by-name/secrets-by-name/no-outputs/v1"

func splitInterface(events map[string]any, secrets []string) (splitCall, error) {
	call := splitCall{Inputs: map[string]splitInput{}, Secrets: map[string]splitSecret{}}
	if _, declared := events["workflow_call"]; declared {
		return call, errors.New("split: true generates its own on.workflow_call entry point; remove the existing workflow_call trigger")
	}
	if len(events) == 0 {
		return call, errors.New("split compilation needs at least one consumer event")
	}
	dispatch, ok := events["workflow_dispatch"].(map[string]any)
	if ok {
		encoded, err := yaml.Marshal(dispatch)
		if err != nil {
			return call, err
		}
		var manual splitCall
		if err := yaml.Unmarshal(encoded, &manual); err != nil {
			return call, err
		}
		for name, in := range manual.Inputs {
			switch in.Type {
			case "", "choice", "environment":
				in.Type = "string"
			case "string", "boolean", "number":
			default:
				return call, fmt.Errorf("unsupported split dispatch type %q", in.Type)
			}
			if len(events) > 1 {
				if in.Required || in.Type != "string" || in.Default != nil && in.Default != "" {
					return call, fmt.Errorf("split dispatch input %q with typed, required or default value needs a dispatch-only trigger", name)
				}
			}
			if !splitInputName.MatchString(name) || strings.EqualFold(name, "split_signature") || strings.EqualFold(name, "split_format_version") {
				return call, fmt.Errorf("invalid or reserved split input %q", name)
			}
			call.Inputs[name] = in
		}
	}
	for _, name := range []string{"split_signature", "split_format_version"} {
		call.Inputs[name] = splitInput{Type: "string", Required: true}
	}
	for _, name := range secrets {
		if !strings.EqualFold(name, "GITHUB_TOKEN") {
			call.Secrets[name] = splitSecret{}
		}
	}
	return call, nil
}

// Keep the trigger first and bypass the encoder's YAML 1.1 quoting of "on".
func marshalSplitYAML(on map[string]any, fields any) ([]byte, error) {
	var trigger, root yaml.Node
	if err := trigger.Encode(on); err != nil {
		return nil, err
	}
	if err := root.Encode(fields); err != nil {
		return nil, err
	}
	root.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Value: "on"}, &trigger}, root.Content...)
	// yaml.v3 defaults to 4-space indentation; use 2 to match the rest of the lock file.
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (doc *yamlFinalization) assembleSplit(preamble string) error {
	if strings.Contains(doc.content, "{{#runtime-import") {
		return errors.New("split compilation requires all prompt imports to be resolved; check imported files in the source repository")
	}
	if len(doc.inventory.dynamicSecretReferences) > 0 || doc.trial || doc.header.skipHeader {
		return errors.New("split compilation requires static secrets, a lock header and non-trial mode")
	}
	var header map[string]any
	if err := decodeSplitYAML([]byte(preamble), &header); err != nil {
		return err
	}
	events, err := splitEvents(header["on"])
	if err != nil {
		return err
	}
	call, err := splitInterface(events, doc.inventory.secrets)
	if err != nil {
		return err
	}
	contract := newSplitContract(call, events, doc.split.permissions)
	signature, err := contract.signature()
	if err != nil {
		return err
	}
	triggers := map[string]any{"on": events}
	if name, ok := header["name"]; ok {
		triggers["name"] = name
	}
	for _, key := range []string{"concurrency", "run-name"} {
		if v, ok := header[key]; ok {
			triggers[key] = v
			delete(header, key)
		}
	}
	doc.header.split = &SplitMetadata{CompilationMode: "split", SplitRole: "callee", SplitFormatVersion: splitFormatVersion, SplitSignature: signature, SplitTriggers: triggers}
	for _, schedule := range doc.data.Triggers.ScheduleSources {
		doc.header.split.SplitSchedules = append(doc.header.split.SplitSchedules, schedule.FuzzyCron)
	}
	delete(header, "on")
	encoded, err := marshalSplitYAML(map[string]any{"workflow_call": call}, header)
	if err != nil {
		return err
	}
	for name := range events {
		if !splitEventName.MatchString(name) {
			return fmt.Errorf("unsupported split event %q", name)
		}
	}
	allowed := strings.Join(contract.Events, "|")
	gate, err := renderSplitGate(doc.split.runner, signature, allowed)
	if err != nil {
		return err
	}
	doc.content = string(encoded) + doc.envPrefix + doc.content + gate
	return nil
}

func renderSplitGate(runner any, signature, allowed string) (string, error) {
	var b strings.Builder
	b.WriteString("\n  split_contract:\n")
	if err := (&Job{RunsOn: runner}).writePlacement(&b); err != nil {
		return "", err
	}
	w := workflowyaml.JobWriter{Builder: &b}
	w.Field("permissions", "{}")
	w.Section("outputs", workflowyaml.JobEntry{"callee", "${{ steps.verify.outputs.callee }}"}, workflowyaml.JobEntry{"sha", "${{ steps.verify.outputs.sha }}"})
	w.Section("steps")
	step := actions.RunStep{Shell: "bash", Run: splitGateScript}
	step.Name = "Verify split contract"
	step.ID = "verify"
	step.SetEnv("EXPECTED_SIGNATURE", actions.Literal(signature))
	step.SetEnv("EXPECTED_FORMAT", actions.Literal(strconv.Itoa(splitFormatVersion)))
	step.SetEnv("RECEIVED_SIGNATURE", actions.Context("inputs.split_signature"))
	step.SetEnv("RECEIVED_FORMAT", actions.Context("inputs.split_format_version"))
	step.SetEnv("CALLER", actions.Context("github.workflow_ref"))
	step.SetEnv("CALLEE", actions.Context("job.workflow_ref"))
	step.SetEnv("CALLEE_SHA", actions.Context("job.workflow_sha"))
	step.SetEnv("ALLOWED_EVENTS", actions.Literal(allowed))
	b.WriteString(workflowyaml.SharedSteps(step))
	return b.String(), nil
}

// GitHub rejects omitted required inputs before scheduling. Check exact bytes
// here as Actions expression equality folds case and coerces numeric strings.
const splitGateScript = `set -eu
if [[ "$RECEIVED_SIGNATURE" != "$EXPECTED_SIGNATURE" || "$RECEIVED_FORMAT" != "$EXPECTED_FORMAT" || "|$ALLOWED_EVENTS|" != *"|$GITHUB_EVENT_NAME|"* ]]; then
  printf '::error::SPLIT_CONTRACT_INCOMPATIBLE caller=%q callee=%q expected=%q/%q received=%q/%q event=%q; redeploy the caller with gh aw deploy\n' "$CALLER" "$CALLEE" "$EXPECTED_FORMAT" "$EXPECTED_SIGNATURE" "$RECEIVED_FORMAT" "$RECEIVED_SIGNATURE" "$GITHUB_EVENT_NAME"
  exit 1
fi
printf 'callee=%s\nsha=%s\n' "$CALLEE" "$CALLEE_SHA" >> "$GITHUB_OUTPUT"
`
