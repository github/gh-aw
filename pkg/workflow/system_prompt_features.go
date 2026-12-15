package workflow

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

const systemPromptFeature = "system-prompt"
const piLazyNativeSkillsIsolation = "pi-native-skills-awf-docker"
const systemPromptAgentMode = "${{ needs.activation.outputs.system_prompt_mode }}"
const systemPromptManifestDigest = "${{ needs.activation.outputs.system_prompt_manifest_sha256 }}"

func systemPromptMode(input engineInput) string {
	data := engineSettings(input)
	if data == nil {
		return ""
	}
	mode, _ := data.features[systemPromptFeature].(string)
	return mode
}

func validateSystemPromptMode(data *WorkflowData) error {
	if _, configured := data.Slices.WorkflowPolicy.Features[systemPromptFeature]; !configured {
		return nil
	}
	mode := systemPromptMode(data)
	if mode != "eager" && mode != "lazy" && !isExpression(mode) {
		return errors.New("features.system-prompt must be eager, lazy, or a whole GitHub Actions expression")
	}
	return nil
}

func validatePiLazySystemPrompt(data *WorkflowData, useSamples ...bool) error {
	if systemPromptMode(data) != "lazy" || data.EngineConfig == nil || data.EngineConfig.ID != "pi" {
		return nil
	}
	if reason := piLazySystemPromptIncompatibility(data, useSamples...); reason != "" {
		return fmt.Errorf("features.system-prompt: lazy is not supported for Pi: %s; use a supported configuration or explicitly set features.system-prompt: eager", reason)
	}
	return nil
}

func lazySystemPromptSupported(data *WorkflowData, useSamples ...bool) bool {
	if data == nil || data.EngineConfig == nil {
		return false
	}
	if data.EngineConfig.ID == "pi" {
		return piLazySystemPromptIncompatibility(data, useSamples...) == ""
	}
	engine := data.EngineConfig
	if !slices.Contains([]string{"copilot", "claude", "codex"}, engine.ID) ||
		engine.IsInlineDefinition || engine.Command != "" || engine.Config != "" ||
		engine.Driver != "" || engine.InlineDriver != nil || engine.HarnessScript != "" ||
		engine.Durable != nil || engine.Version != "" || engine.Agent != "" ||
		len(engine.Args)+len(engine.Env)+len(engine.Extensions) != 0 ||
		effectiveSamplesFlag(data, useSamples...) || enclavesEnabled(data) ||
		!isFirewallEnabled(data) || isArcDindTopology(data) ||
		getSandboxRuntimeProfile(data).Runtime != AgentRuntimeDocker ||
		isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data) || data.effectiveTools().bashDisabled {
		return false
	}
	// These engines read explicitly routed files, not ambient skill directories.
	// Author setup and imports cannot override the immutable AW bundle.
	return systemPromptSandboxSupported(data)
}

func systemPromptIsolation(data *WorkflowData, useSamples ...bool) string {
	if !lazySystemPromptSupported(data, useSamples...) {
		return ""
	}
	if data.EngineConfig.ID == "pi" {
		if !data.EngineConfig.Bare {
			return piLazyNativeSkillsIsolation
		}
		return "pi-bare-awf-docker"
	}
	return "awf-docker-files"
}

// piLazySystemPromptIncompatibility admits only the managed Pi CLI and standard AWF bind mounts.
func piLazySystemPromptIncompatibility(data *WorkflowData, useSamples ...bool) string {
	engine := data.EngineConfig
	switch {
	case !engine.Bare && systemPromptMode(data) != "lazy" && !isExpression(systemPromptMode(data)):
		return "requires a lazy system prompt selection"
	case engine.IsInlineDefinition || engine.Command != "" || engine.Config != "" || engine.Driver != "" || engine.Durable != nil ||
		(engine.Version != "" && engine.Version != string(constants.DefaultPiVersion)) ||
		len(engine.Args)+len(engine.Env)+len(engine.Extensions) != 0:
		return "requires the default managed Pi CLI without engine overrides"
	case data.PreSteps != "" || data.CustomSteps != "" || data.PreAgentSteps != "" || data.PostSteps != "":
		return "custom pre-steps, steps, pre-agent-steps, and post-steps are unsupported"
	case data.Slices.Plugins.Enabled() || len(ambientFolders(data)) != 0 || data.Slices.Skills.Enabled():
		return "plugins, ambient folders, and external skills are unsupported"
	case effectiveSamplesFlag(data, useSamples...):
		return "sample and detection jobs are unsupported"
	case isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data):
		return "requires XPIA prompt protection"
	case enclavesEnabled(data) || !isFirewallEnabled(data) || isArcDindTopology(data) ||
		getSandboxRuntimeProfile(data).Runtime != AgentRuntimeDocker || !systemPromptSandboxSupported(data):
		return "requires the standard AWF Docker sandbox without custom mounts, MCP scripts, or sandbox overrides"
	}
	return ""
}

func systemPromptSandboxSupported(data *WorkflowData) bool {
	if len(collectMCPServerConfiguredMounts(data.Tools.mcpConnectionTools())) != 0 || data.Slices.MCPScripts.Enabled() {
		return false
	}
	if gateway := data.Slices.Sandbox.MCP; gateway != nil {
		if (gateway.Container != "" && gateway.Container != constants.DefaultMCPGatewayContainer) ||
			(gateway.Version != "" && gateway.Version != defaultMCPGatewayVersionForWorkflow(data)) ||
			gateway.Entrypoint != "" || len(gateway.Args)+len(gateway.EntrypointArgs)+len(gateway.Env) != 0 {
			return false
		}
		for _, mount := range gateway.Mounts {
			switch mount {
			case "/opt:/opt:ro", "/tmp:/tmp:rw", "${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:rw", safeOutputsMount:
			default:
				return false
			}
		}
	}
	if agent := getAgentConfig(data); agent != nil && (agent.Command != "" || agent.Version != "" || len(agent.Args)+len(agent.Env)+len(agent.Mounts)+len(agent.Images) != 0) {
		return false
	}
	firewall := getFirewallConfig(data)
	return firewall == nil || (len(firewall.Args) == 0 && getAWFImageTag(firewall) == getAWFImageTag(nil))
}

// Only project fields intended for the model. Execution configs may also contain
// credentials, source code, or writable paths and must not be passed through.
func (c *Compiler) systemPromptFeatures(data *WorkflowData, checkouts []map[string]any) map[string]any {
	cliServers := getMCPCLIServerNames(data)
	cliOnly := getMCPCLIExcludeFromAgentConfig(data)
	contentsRead := data.Permissions.HasContentsReadAccess()
	features := map[string]any{
		"xpia":                 !isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data),
		"webhook":              len(data.Connectors.WebhookSubscriptions) > 0,
		"playwright":           hasPlaywrightTool(data.Tools),
		"playwright-cli":       hasPlaywrightTool(data.Tools),
		"firewall":             isFirewallEnabled(data),
		"github":               hasGitHubTool(data.Tools),
		"github-proxy":         isGitHubCLIModeEnabled(data),
		"github-cli":           slices.Contains(cliOnly, constants.GitHubMCPServerID.String()),
		"safe-outputs-cli":     !engineSupportsMCPToolCalls(c.engineCatalog, data) || slices.Contains(cliOnly, constants.SafeOutputsMCPServerID.String()),
		"connectors":           len(data.Connectors.Resolved) > 0,
		"comment-memory":       data.Slices.Memory.Comment != nil,
		"pr-checkout":          c.hasCommentRelatedTriggers(data) && c.shouldAddCheckoutStep(data) && contentsRead,
		"dispatch-item-number": data.Triggers.HasDispatchItemNumber,
		"repo-memory-ledger":   data.Slices.Memory.Repo != nil && data.Slices.Memory.Repo.LedgerEntry() != nil,
	}
	if trial := c.effectiveTrial(); trial.Enabled {
		features["trial-repository"] = trial.LogicalRepo
	}
	if !data.effectiveTools().bashDisabled {
		features["mcp-cli"] = cliServers
	}
	features["checkouts"] = checkouts
	features["enclave-repositories"] = data.Slices.Enclaves.AgentRepositories()
	maps.Copy(features, systemPromptMemoryFeatures(data))
	features["safe-outputs"] = systemPromptSafeOutputs(data)
	return features
}

func systemPromptCheckouts(data *WorkflowData, activationNeeds []string) ([]map[string]any, map[string]string) {
	var checkouts []map[string]any
	bindings := make(map[string]string)
	environment := parseEnvYAMLSection(data.Env)
	for _, checkout := range data.Slices.Checkout.Entries {
		if checkout == nil {
			continue
		}
		project := func(field, value string) any {
			if !hasExpressionMarker(value) {
				return value
			}
			if systemPromptCheckoutExpressionAvailable(value, activationNeeds, environment) {
				bindings[fmt.Sprintf("GH_AW_SYSTEM_PROMPT_CHECKOUT_%d_%s", len(checkouts), field)] = value
				return nil // The renderer looks up only this checkout slot.
			}
			return false // No binding: not available in activation.
		}
		repository := any("")
		if !checkout.Multi {
			repository = project("REPOSITORY", checkout.Repository)
		}
		fetch := make([]any, 0, len(checkout.Fetch))
		for index, ref := range checkout.Fetch {
			fetch = append(fetch, project(fmt.Sprintf("FETCH_%d", index), ref))
		}
		checkouts = append(checkouts, map[string]any{
			"repository": repository, "path": project("PATH", checkout.Path), "multi": checkout.Multi,
			"wiki": checkout.Wiki, "current": checkout.Current, "fetch-depth": checkout.FetchDepth,
			"fetch": fetch, "sparse": checkout.SparseCheckout != "",
		})
	}
	return checkouts, bindings
}

// Values that only exist in the agent job cannot describe its checkout at
// activation time. Never project credential contexts into the prompt.
func systemPromptCheckoutExpressionAvailable(value string, activationNeeds []string, environment map[string]any) bool {
	expressions, err := actionslanguageservice.ExtractExpressions(value)
	if err != nil || len(expressions) == 0 {
		return false
	}
	for _, span := range expressions {
		expression, err := actionslanguageservice.ParseSyntax(strings.TrimSpace(span.Content))
		if err != nil || expressionUsesCredentialReference(expression, false) {
			return false
		}
		for _, reference := range actionslanguageservice.References(expression) {
			switch strings.ToLower(reference[0]) {
			case "github", "inputs", "vars":
				if len(reference) < 2 {
					return false
				}
			case "env":
				if len(reference) != 2 || promptEnvironmentVariableUsesCredentials(environment, reference[1]) {
					return false
				}
			case "needs":
				if len(reference) < 3 || !slices.ContainsFunc(activationNeeds, func(job string) bool { return strings.EqualFold(job, reference[1]) }) {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

func systemPromptMemoryFeatures(data *WorkflowData) map[string]any {
	features := make(map[string]any)
	if config := data.Slices.Memory.Cache; config != nil {
		caches := make([]map[string]any, 0, len(config.Caches))
		for _, cache := range config.Caches {
			caches = append(caches, map[string]any{"id": cache.ID, "path": cacheMemoryDirFor(cache.ID), "description": cache.Description, "extensions": cache.AllowedExtensions})
		}
		features["cache-memory"] = caches
	}
	if config := data.Slices.Memory.Repo; config != nil {
		memories := make([]map[string]any, 0, len(config.Memories))
		for _, memory := range config.Memories {
			memories = append(memories, map[string]any{
				"id": memory.ID, "branch": memory.BranchName, "repository": memory.TargetRepo, "description": memory.Description,
				"extensions": memory.AllowedExtensions, "globs": memory.FileGlob, "wiki": memory.Wiki,
				"max-file-size": memory.MaxFileSize, "max-files": memory.MaxFileCount, "max-patch-size": memory.MaxPatchSize,
			})
		}
		features["repo-memory"] = memories
	}
	if config := data.Slices.Memory.Drive; config != nil {
		drives := make([]map[string]any, 0, len(config.Drives))
		for _, drive := range config.Drives {
			drives = append(drives, map[string]any{"id": drive.ID, "path": driveMemoryDirFor(drive.ID), "description": drive.Description, "restore-only": drive.RestoreOnly})
		}
		features["drive-memory"] = drives
	}
	if data.Slices.Memory.Ledger.Enabled() {
		var ledgers []map[string]string
		for _, ledger := range data.Slices.Memory.Ledger.Ledgers {
			ledgers = append(ledgers, map[string]string{"name": ledger.Name, "type": ledger.Type, "key": ledger.Key})
		}
		features["ledger"] = ledgers
		features["ledger-compaction"] = len(data.Slices.Memory.Ledger.CompactionEnabledLedgers()) > 0
	}
	return features
}

func generateSystemPromptSkillStep(yaml *strings.Builder, data *WorkflowData, operation string, useSamples ...bool) {
	if operation == "install" {
		yaml.WriteString("      - name: Install trusted system prompt skills\n")
		yaml.WriteString("        id: install-system-prompt-skills\n")
	} else {
		yaml.WriteString("      - name: Verify and clean trusted system prompt skills\n")
		yaml.WriteString("        if: ${{ always() && steps.install-system-prompt-skills.outcome == 'success' }}\n")
	}
	yaml.WriteString("        env:\n")
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MODE", systemPromptAgentMode)
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256", systemPromptManifestDigest)
	if data.EngineConfig.ID == "pi" {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data, useSamples...))
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_OPT_IN", "true")
	}
	yaml.WriteString("        run: node \"${RUNNER_TEMP}/gh-aw/actions/system_prompt_skills.cjs\" " + operation + "\n")
}

func systemPromptSafeOutputs(data *WorkflowData) map[string]any {
	config := data.SafeOutputs
	if !HasSafeOutputsEnabled(config) {
		return nil
	}
	tools := make(map[string]any)
	for _, row := range safeOutputHandlers {
		if handler := row.typed.build(config); handler != nil {
			name := row.ToolName
			tools[name] = handler["max"]
		}
	}
	for name := range config.Jobs {
		tools[name] = 1
	}
	for name := range config.Actions {
		tools[name] = 1
	}
	for name := range config.Scripts {
		tools[name] = 1
	}
	for _, name := range collectLedgerSafeOutputToolNames(data.Slices.Memory.Ledger) {
		tools[name] = 1
	}
	shared := make(map[string]any)
	for _, row := range []safeOutputHandlerDescriptor{dispatchWorkflowHandler, callWorkflowHandler} {
		family := row.ToolName
		handler := row.typed.build(config)
		if workflows, ok := handler["workflows"].([]string); ok && len(workflows) > 0 {
			delete(tools, family)
			for _, name := range workflows {
				tools[name] = nil
			}
			shared[family] = map[string]any{"tools": workflows, "max": handler["max"]}
		}
	}
	if config.DispatchRepository != nil && len(config.DispatchRepository.Tools) > 0 {
		delete(tools, "dispatch_repository")
		for name, dispatch := range config.DispatchRepository.Tools {
			tools[name] = dispatch.Max
		}
	}
	return map[string]any{
		"tools":                       tools,
		"shared-budgets":              shared,
		"create-pull-request":         config.CreatePullRequests != nil,
		"push-to-pull-request-branch": config.PushToPullRequestBranch != nil,
		"auto-create-issue":           config.CreateIssues != nil && config.AutoInjectedCreateIssue,
		"steer":                       isSteeringIssueEnabled(data),
		"continuation-route":          requestContinuationRoute(config),
	}
}

func (c *Compiler) emitSystemPromptFeatures(yaml *strings.Builder, data *WorkflowData, mode string, featureJSON string, checkoutBindings map[string]string) {
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MODE", mode)
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_FEATURES", featureJSON)
	for _, key := range slices.Sorted(maps.Keys(checkoutBindings)) {
		writeYAMLEnv(yaml, "          ", key, checkoutBindings[key])
	}
	useSamples := c.effectiveUseSamples(data)
	if lazySystemPromptSupported(data, useSamples) {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data, useSamples))
	}
	if len(data.Connectors.WebhookSubscriptions) > 0 {
		writeYAMLEnv(yaml, "          ", "GH_AW_WEBHOOK_TRIGGER", webhookTriggerExpression(data))
	}
	if isSteeringIssueEnabled(data) {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_STEERING_ISSUE", "${{ steps.create-steering-issue.outputs.issue_number }}")
	}
	for _, key := range []string{"item_type", "item_number", "comment_id", "issue_status"} {
		expression := "fromJSON(steps.generate_aw_info.outputs.aw_context || '{}')." + key
		if key == "issue_status" {
			expression += " != null"
		}
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_"+strings.ToUpper(key),
			"${{ "+expression+" }}")
	}
}
