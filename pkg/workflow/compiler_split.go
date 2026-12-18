package workflow

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"go.yaml.in/yaml/v3"
)

// Keep event facts intact for authorization and event-specific job conditions.
// Only the entry point and workflow-wide scheduling move to the caller.
func prepareSplitWorkflow(data *WorkflowData) (*WorkflowData, error) {
	servers := data.Tools.MCPConnectionTools()
	if len(collectMCPServerConfiguredMounts(servers)) != 0 || data.MCPScripts.Enabled() {
		return nil, errors.New("split compilation does not support MCP scripts or host mounts; use a remote MCP server")
	}
	for name, server := range servers {
		config, _ := server.(map[string]any)
		if command, _ := config["command"].(string); command != "" {
			return nil, fmt.Errorf("mcp-servers.%s: split compilation requires a remote server or self-contained container instead of a local command", name)
		}
	}
	if data.Triggers.Commands.Slash.Centralized || data.Triggers.Commands.Label.Decentralized {
		return nil, errors.New("split workflows cannot depend on a separate command router; use native event triggers")
	}
	if inlineBodyImportRe.MatchString(data.Prompt.PromptMarkdown) || inlineBodyImportRe.MatchString(data.Prompt.MarkdownContent) || data.AgentFile != "" {
		return nil, errors.New("split compilation cannot resolve runtime imports or agent files from the consumer; inline them in the source")
	}
	if !data.Prompt.InlinedImports || len(data.Document.RepositoryImports) > 0 || data.Document.AgentImportSpec != "" ||
		data.Skills.Enabled() || data.Engine != nil && data.Engine.CopilotSDK ||
		data.Steps != "" || data.PreSteps != "" || data.PostSteps != "" || data.PreAgentSteps != "" ||
		len(data.Jobs) > 0 || len(data.Triggers.ActivationHooks.Steps) > 0 || isWorkQueueEnabled(data) ||
		data.Network.AllowedInput || data.Triggers.ActivationChecks.StaleCheckFull() {
		return nil, errors.New("split compilation requires inline prompts and portable assets; repository imports, external agents, skills, SDK, custom jobs/steps, queues, network inputs and full source stale checks are unsupported")
	}
	result := *data
	// No consumer Markdown exists. The mandatory contract gate replaces the
	// source-vs-lock check, not the version, access or admission checks.
	result.Triggers.ActivationChecks.StaleCheck = activationchecks.StaleCheckDisabled
	return &result, nil
}

type splitPlan struct {
	permissions map[string]string
	runner      string
}

func planSplitJobs(jobs *JobManager, version string) (*splitPlan, error) {
	plan := &splitPlan{permissions: map[string]string{}}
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
		guard := "needs.split_contract.result == 'success'"
		if job.If != "" {
			existing := stripExpressionWrapper(job.If)
			if !isGatewayProvenanceCondition(existing) {
				return nil, fmt.Errorf("jobs.%s.if: expected one condition for split compilation", name)
			}
			guard += " && (" + existing + ")"
		}
		job.If = "${{ " + guard + " }}"
		job.actionsCondition = true
		job.Needs = append(job.Needs, "split_contract")
		if name == "activation" || name == "conclusion" {
			if job.Env == nil {
				job.Env = map[string]string{}
			}
			job.Env["GH_AW_SPLIT_SIGNATURE"] = "${{ inputs.split_signature }}"
			job.Env["GH_AW_SPLIT_FORMAT_VERSION"] = "${{ inputs.split_format_version }}"
			job.Env["GH_AW_SPLIT_CALLER"] = "${{ github.workflow_ref }}"
			job.Env["GH_AW_SPLIT_CALLEE"] = "${{ needs.split_contract.outputs.callee }}"
			job.Env["GH_AW_SPLIT_CALLEE_SHA"] = "${{ needs.split_contract.outputs.sha }}"
			job.Env["GH_AW_SPLIT_CALLEE_VERSION"] = strconv.Quote(version)
		}
	}
	if plan.runner == "" || strings.Contains(plan.runner, "needs.") {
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
	if declaration, ok := events["workflow_call"]; ok {
		encoded, err := yaml.Marshal(declaration)
		if err != nil {
			return call, err
		}
		if err := yaml.Unmarshal(encoded, &call); err != nil {
			return call, err
		}
		if call.Inputs == nil {
			call.Inputs = map[string]splitInput{}
		}
		if call.Secrets == nil {
			call.Secrets = map[string]splitSecret{}
		}
		delete(events, "workflow_call")
	}
	if len(events) == 0 {
		return call, errors.New("split compilation needs at least one consumer event, not only workflow_call")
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
			if existing, exists := call.Inputs[name]; exists && !reflect.DeepEqual(existing, in) {
				return call, fmt.Errorf("conflicting split input %q", name)
			}
			call.Inputs[name] = in
		}
	}
	for name, in := range call.Inputs {
		if !splitInputName.MatchString(name) || strings.EqualFold(name, "split_signature") || strings.EqualFold(name, "split_format_version") {
			return call, fmt.Errorf("invalid or reserved split input %q", name)
		}
		if in.Required {
			inputs, _ := dispatch["inputs"].(map[string]any)
			if _, present := inputs[name]; !present {
				return call, fmt.Errorf("required split input %q needs a workflow_dispatch input", name)
			}
		}
	}
	for _, name := range []string{"split_signature", "split_format_version"} {
		call.Inputs[name] = splitInput{Type: "string", Required: true}
	}
	for _, name := range secrets {
		if !strings.EqualFold(name, "GITHUB_TOKEN") {
			if _, ok := call.Secrets[name]; !ok {
				call.Secrets[name] = splitSecret{}
			}
		}
	}
	return call, nil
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
	header["on"] = map[string]any{"workflow_call": call}
	encoded, err := yaml.Marshal(header)
	if err != nil {
		return err
	}
	for name := range events {
		if !splitEventName.MatchString(name) {
			return fmt.Errorf("unsupported split event %q", name)
		}
	}
	allowed := strings.Join(contract.Events, "|")
	doc.content = doc.envPrefix + string(encoded) + doc.content + fmt.Sprintf(splitGate, doc.split.runner, signature, splitFormatVersion, allowed)
	return nil
}

// GitHub rejects omitted required inputs before scheduling. Check exact bytes
// here as Actions expression equality folds case and coerces numeric strings.
const splitGate = `
  split_contract:
    %s
    permissions: {}
    outputs:
      callee: ${{ steps.verify.outputs.callee }}
      sha: ${{ steps.verify.outputs.sha }}
    steps:
      - name: Verify split contract
        id: verify
        shell: bash
        env:
          EXPECTED_SIGNATURE: '%s'
          EXPECTED_FORMAT: '%d'
          RECEIVED_SIGNATURE: ${{ inputs.split_signature }}
          RECEIVED_FORMAT: ${{ inputs.split_format_version }}
          CALLER: ${{ github.workflow_ref }}
          CALLEE: ${{ job.workflow_ref }}
          CALLEE_SHA: ${{ job.workflow_sha }}
          ALLOWED_EVENTS: '%s'
        run: |
          set -eu
          if [[ "$RECEIVED_SIGNATURE" != "$EXPECTED_SIGNATURE" || "$RECEIVED_FORMAT" != "$EXPECTED_FORMAT" || "|$ALLOWED_EVENTS|" != *"|$GITHUB_EVENT_NAME|"* ]]; then
            printf '::error::SPLIT_CONTRACT_INCOMPATIBLE caller=%%q callee=%%q expected=%%q/%%q received=%%q/%%q event=%%q; redeploy the caller with gh aw deploy --split\n' "$CALLER" "$CALLEE" "$EXPECTED_FORMAT" "$EXPECTED_SIGNATURE" "$RECEIVED_FORMAT" "$RECEIVED_SIGNATURE" "$GITHUB_EVENT_NAME"
            exit 1
          fi
          printf 'callee=%%s\nsha=%%s\n' "$CALLEE" "$CALLEE_SHA" >> "$GITHUB_OUTPUT"
`
