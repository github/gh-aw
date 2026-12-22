package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var safeOutputAuthorizationLog = logger.New("workflow:safe_outputs_authorization")

type SafeOutputAuthorization = model.SafeOutputAuthorization

func parseAuthorizationStaged(raw any) *TemplatableBool {
	if raw == nil {
		return nil
	}
	value := TemplatableBool(fmt.Sprint(raw))
	return &value
}

func validateRawSafeOutputAuthorizations(raw map[string]any) error {
	for key, value := range raw {
		if key == "authorization" {
			if value == nil {
				return errors.New("safe-output authorization must be an endpoint/audience object")
			}
			if _, err := safeoutputs.ParseAuthorization(value); err != nil {
				return err
			}
			continue
		}
		m, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if key == "scripts" || key == "actions" || key == "jobs" || key == "dispatch-repository" || key == "dispatch_repository" {
			if err := validateRawSafeOutputAuthorizations(m); err != nil {
				return err
			}
		} else if auth, exists := m["authorization"]; exists {
			if auth == nil {
				return fmt.Errorf("safe-output %q authorization must be an endpoint/audience object", key)
			}
			if _, err := safeoutputs.ParseAuthorization(auth); err != nil {
				return fmt.Errorf("safe-output %q: %w", key, err)
			}
		}
	}
	return nil
}

func resolveWorkflowSafeOutputAuthorizations(data *WorkflowData) error {
	return resolveWorkflowSafeOutputAuthorizationsForMode(data, false)
}

func resolveWorkflowSafeOutputAuthorizationsForMode(data *WorkflowData, dryRun bool) error {
	if err := safeoutputs.ResolveSafeOutputAuthorizationsForMode(data.SafeOutputs, dryRun); err != nil {
		return err
	}
	config := data.SafeOutputs
	if config == nil {
		return nil
	}
	for _, name := range workQueuePreparedAdapterNames(data) {
		config.AuthorizationCoverage[name+":prepare_claim_adapter"] = config.AuthorizationCoverage[name]
	}
	if config.CallWorkflow != nil {
		for _, name := range config.CallWorkflow.Workflows {
			config.AuthorizationCoverage["call_workflow:launch:"+stringutil.NormalizeSafeOutputIdentifier(name)] = config.AuthorizationCoverage["call_workflow"]
		}
	}
	if isQueueRoutedRequestContinuation(config) {
		// Queue child admission is authorized independently by the worker finalizer.
		coverage := config.AuthorizationCoverage["request_continuation"]
		if coverage == safeoutputs.AuthorizationExecutorManager {
			coverage = safeoutputs.SafeOutputAuthorizationExecutor(safeoutputs.RequestContinuationAdmitAuthorization)
		}
		config.AuthorizationCoverage[safeoutputs.RequestContinuationAdmitAuthorization] = coverage
	}
	internal := map[string]bool{
		safeoutputs.CommentMemoryHandlerKey:           buildCommentMemoryHandlerConfig(data.EffectiveTools().Memory.Comment, config.Footer, config.BodyFooter) != nil,
		safeoutputs.LedgerMutationHandlerKey:          buildLedgerMutationHandlerConfig(data.EffectiveTools().Memory.Repo) != nil,
		"ledger_append":                               data.EffectiveTools().Memory.Ledger.Enabled(),
		safeoutputs.LedgerRequestCompactionHandlerKey: buildLedgerRequestCompactionHandlerConfig(data.EffectiveTools().Memory.Ledger) != nil,
	}
	for name, enabled := range internal {
		if !enabled {
			continue
		}
		if config.Authorization == nil {
			config.AuthorizationRequirements[name] = nil
			config.AuthorizationCoverage[name] = safeoutputs.CoverageUnconfigured
			continue
		}
		requirement := *config.Authorization
		requirement.Source = "global"
		config.AuthorizationRequirements[name] = &requirement
		config.AuthorizationCoverage[name] = safeoutputs.AuthorizationExecutorManager
		staged := safeoutputs.TemplatableBoolIsTrue(config.Staged)
		if name == safeoutputs.CommentMemoryHandlerKey && data.EffectiveTools().Memory.Comment != nil {
			staged = staged || data.EffectiveTools().Memory.Comment.IsStaged()
		}
		if staged {
			config.AuthorizationCoverage[name] = safeoutputs.CoverageStaged
		} else if !dryRun && config.IDToken != nil && *config.IDToken == "none" {
			return fmt.Errorf("safe-output %q authorization requires id-token: write; remove safe-outputs.id-token: none", name)
		}
	}
	return nil
}

// IsRecognizedAuthorizationCoverage reports whether coverage names a compiler
// executor or an explicit non-executing coverage state.
func IsRecognizedAuthorizationCoverage(coverage, executor string) bool {
	switch coverage {
	case safeoutputs.AuthorizationExecutorManager, safeoutputs.AuthorizationExecutorStandalone, safeoutputs.AuthorizationExecutorWorkflow,
		safeoutputs.AuthorizationExecutorScript, safeoutputs.AuthorizationExecutorAction, safeoutputs.AuthorizationExecutorJob,
		safeoutputs.CoverageStaged, safeoutputs.CoverageBuiltinExempt, safeoutputs.CoverageUnconfigured:
		return true
	case safeoutputs.AuthorizationExecutorQueue:
		return executor == safeoutputs.AuthorizationExecutorQueue
	default:
		return false
	}
}

// authorizationImplementationDigest fingerprints compiler-time configuration for authorization binding. Inputs must never contain resolved secret values or other low-entropy secrets: this unsalted SHA-256 digest provides no confidentiality. The fingerprint supports correlation, not proof of integrity.
func authorizationImplementationDigest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("cannot serialize safe-output authorization implementation: %w", err)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func authorizationGateConfig(config *SafeOutputsConfig, name, executor string, implementation any, staged *TemplatableBool, phase string) (string, error) {
	normalized := stringutil.NormalizeSafeOutputIdentifier(name)
	digest, err := authorizationImplementationDigest(implementation)
	if err != nil {
		return "", err
	}
	value := map[string]any{
		"type": normalized, "instance": normalized, "executor": executor,
		"implementation": digest,
		"authorization":  config.AuthorizationRequirements[normalized],
		"staged":         false,
	}
	if staged != nil {
		value["staged"] = safeoutputs.AuthorizationStagedValue(staged)
	}
	if safeoutputs.TemplatableBoolIsTrue(config.Staged) {
		value["staged"] = true
	}
	if phase != "" {
		value["instance"] = normalized + ":" + phase
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("cannot serialize safe-output authorization gate: %w", err)
	}
	return string(encoded), nil
}

type authorizationGateOptions struct {
	Payload      string
	OutputPath   string
	Condition    string
	Phase        string
	ArtifactRoot string
}

func (c *compilerInputs) buildAuthorizationGateStep(data *WorkflowData, name, executor string, implementation any, staged *TemplatableBool, options authorizationGateOptions) ([]string, error) {
	return renderAuthorizationGateStep(c.getActionPin, data, name, executor, implementation, staged, options)
}

func renderAuthorizationGateStep(pin func(string) string, data *WorkflowData, name, executor string, implementation any, staged *TemplatableBool, options authorizationGateOptions) ([]string, error) {
	normalized := stringutil.NormalizeSafeOutputIdentifier(name)
	configuration, err := authorizationGateConfig(data.SafeOutputs, name, executor, implementation, staged, options.Phase)
	if err != nil {
		return nil, err
	}
	env := []string{
		fmt.Sprintf("          GH_AW_SAFE_OUTPUT_AUTHORIZATION_GATE: %q\n", configuration),
		fmt.Sprintf("          GH_AW_AUTHORIZATION_WORKFLOW_HASH: %q\n", data.Document.FrontmatterHash+":"+data.Document.BodyHash),
	}
	defaultEnv := safeOutputAuthorizationDefaultEnv(data.SafeOutputs)
	for _, name := range []string{compilerenv.DefaultSafeOutputAuthorizationURL, compilerenv.DefaultSafeOutputAuthorizationAudience} {
		if value, ok := defaultEnv[name]; ok {
			env = append(env, fmt.Sprintf("          %s: %s\n", name, value))
		}
	}
	if options.Payload != "" {
		env = append(env, "          GH_AW_AUTHORIZATION_PAYLOAD: "+options.Payload+"\n")
	}
	if options.OutputPath != "" {
		env = append(env, fmt.Sprintf("          GH_AW_AGENT_OUTPUT: %s\n", options.OutputPath))
	}
	if options.ArtifactRoot != "" {
		env = append(env, fmt.Sprintf("          GH_AW_AUTHORIZATION_ARTIFACT_ROOT: %s\n", options.ArtifactRoot))
	}
	if options.Phase == "prepare_claim_adapter" {
		env = append(env, "          GH_AW_AUTHORIZATION_CLAIM_HANDLE: ${{ steps.claim_adapter_context.outputs.claim_handle }}\n")
	}
	step := []string{
		"      - name: Authorize " + normalized + "\n",
		"        id: authorize_" + normalized + "\n",
	}
	if options.Condition != "" {
		step = append(step, "        if: "+options.Condition+"\n")
	}
	step = append(step,
		fmt.Sprintf("        uses: %s\n", pin("actions/github-script")),
		"        env:\n",
	)
	step = append(step, env...)
	step = append(step,
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require(`${process.env.RUNNER_TEMP}/gh-aw/actions/setup_globals.cjs`);\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            await require(`${process.env.RUNNER_TEMP}/gh-aw/actions/safe_output_authorization_gate.cjs`).main({core, context});\n",
	)
	return step, nil
}

func (c *compilerInputs) buildAuthorizationEvidenceUploadStep(data *WorkflowData, name string) []string {
	return renderAuthorizationEvidenceUploadStep(c.getActionPin, data, name)
}

func renderAuthorizationEvidenceUploadStep(pin func(string) string, data *WorkflowData, name string) []string {
	return []string{
		"      - name: Upload safe-output authorization evidence\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", pin("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %ssafe-output-authorization-%s\n", artifactPrefixExprForAgentDownstreamJob(data), stringutil.NormalizeSafeOutputIdentifier(name)),
		"          path: ${{ runner.temp }}/gh-aw/safe-output-authorization.jsonl\n",
		"          if-no-files-found: ignore\n",
		"          retention-days: 1\n",
	}
}
