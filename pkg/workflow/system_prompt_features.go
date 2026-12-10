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
const piLazyNativeSkillsFeature = "pi-lazy-native-skills"
const piLazyNativeSkillsIsolation = "pi-native-skills-awf-docker"
const systemPromptAgentMode = "${{ needs.activation.outputs.system_prompt_mode }}"
const systemPromptManifestDigest = "${{ needs.activation.outputs.system_prompt_manifest_sha256 }}"

func systemPromptMode(data *WorkflowData) string {
	if data == nil {
		return ""
	}
	mode, _ := data.Features[systemPromptFeature].(string)
	return mode
}

func validateSystemPromptMode(data *WorkflowData) error {
	if _, configured := data.Features[systemPromptFeature]; !configured {
		return nil
	}
	mode := systemPromptMode(data)
	if mode != "eager" && mode != "lazy" && !isExpression(mode) {
		return errors.New("features.system-prompt must be eager, lazy, or a whole GitHub Actions expression")
	}
	return nil
}

func validatePiLazySystemPrompt(data *WorkflowData) error {
	if systemPromptMode(data) != "lazy" || data.EngineConfig == nil || data.EngineConfig.ID != "pi" {
		return nil
	}
	if reason := piLazySystemPromptIncompatibility(data); reason != "" {
		return fmt.Errorf("features.system-prompt: lazy is not supported for Pi: %s; use a supported configuration or explicitly set features.system-prompt: eager", reason)
	}
	return nil
}

func lazySystemPromptSupported(data *WorkflowData) bool {
	if data == nil || data.EngineConfig == nil {
		return false
	}
	if data.EngineConfig.ID == "pi" {
		return piLazySystemPromptIncompatibility(data) == ""
	}
	engine := data.EngineConfig
	if !slices.Contains([]string{"copilot", "claude", "codex"}, engine.ID) ||
		engine.IsInlineDefinition || engine.Command != "" || engine.Config != "" ||
		engine.Driver != "" || engine.InlineDriver != nil || engine.HarnessScript != "" ||
		engine.Durable != nil || engine.Version != "" || engine.Agent != "" ||
		len(engine.Args)+len(engine.Env)+len(engine.Extensions) != 0 ||
		data.UseSamples || data.IsDetectionRun || enclavesEnabled(data) ||
		!isFirewallEnabled(data) || isArcDindTopology(data) ||
		getSandboxRuntimeProfile(data).Runtime != AgentRuntimeDocker ||
		isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data) || data.BashDisabled {
		return false
	}
	// These engines read explicitly routed files, not ambient skill directories.
	// Author setup and imports cannot override the immutable AW bundle.
	return systemPromptSandboxSupported(data)
}

func systemPromptIsolation(data *WorkflowData) string {
	if !lazySystemPromptSupported(data) {
		return ""
	}
	if data.EngineConfig.ID == "pi" {
		if piLazyNativeSkillsRequested(data) {
			return piLazyNativeSkillsIsolation
		}
		return "pi-bare-awf-docker"
	}
	return "awf-docker-files"
}

func piLazyNativeSkillsRequested(data *WorkflowData) bool {
	enabled, _ := data.Features[piLazyNativeSkillsFeature].(bool)
	return enabled && data.EngineConfig != nil && !data.EngineConfig.Bare && systemPromptMode(data) == "lazy"
}

// piLazySystemPromptIncompatibility admits only the managed Pi CLI and standard AWF bind mounts.
func piLazySystemPromptIncompatibility(data *WorkflowData) string {
	engine := data.EngineConfig
	switch {
	case !engine.Bare && !piLazyNativeSkillsRequested(data):
		return "requires engine.bare: true or the experimental features.pi-lazy-native-skills: true"
	case engine.IsInlineDefinition || engine.Command != "" || engine.Config != "" || engine.Driver != "" || engine.Durable != nil ||
		(engine.Version != "" && engine.Version != string(constants.DefaultPiVersion)) ||
		len(engine.Args)+len(engine.Env)+len(engine.Extensions) != 0:
		return "requires the default managed Pi CLI without engine overrides"
	case data.PreSteps != "" || data.CustomSteps != "" || data.PreAgentSteps != "" || data.PostSteps != "":
		return "custom pre-steps, steps, pre-agent-steps, and post-steps are unsupported"
	case len(data.Plugins)+len(data.AmbientFolders)+len(data.Skills)+len(data.SkillReferences) != 0:
		return "plugins, ambient folders, and external skills are unsupported"
	case data.UseSamples || data.IsDetectionRun:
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
	if len(collectMCPServerConfiguredMounts(data.Tools)) != 0 || IsMCPScriptsEnabled(data.MCPScripts) {
		return false
	}
	if sandbox := data.SandboxConfig; sandbox != nil && sandbox.MCP != nil {
		gateway := sandbox.MCP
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
	var contentsRead bool
	if data.CachedPermissions != nil {
		contentsRead = data.CachedPermissions.HasContentsReadAccess()
	} else {
		contentsRead = NewPermissionsParser(data.Permissions).HasContentsReadAccess()
	}
	features := map[string]any{
		"xpia":                 !isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data),
		"webhook":              len(data.WebhookSubscriptions) > 0,
		"playwright":           hasPlaywrightTool(data.ParsedTools),
		"playwright-cli":       isPlaywrightCLIMode(data.Tools),
		"firewall":             isFirewallEnabled(data),
		"github":               hasGitHubTool(data.ParsedTools),
		"github-proxy":         isGitHubCLIModeEnabled(data),
		"github-cli":           slices.Contains(cliOnly, constants.GitHubMCPServerID.String()),
		"safe-outputs-cli":     !engineSupportsMCPToolCalls(c.engineCatalog, data) || slices.Contains(cliOnly, constants.SafeOutputsMCPServerID.String()),
		"connectors":           len(data.Connectors) > 0,
		"comment-memory":       data.CommentMemoryConfig != nil,
		"pr-checkout":          c.hasCommentRelatedTriggers(data) && c.shouldAddCheckoutStep(data) && contentsRead,
		"dispatch-item-number": data.HasDispatchItemNumber,
		"repo-memory-ledger":   data.RepoMemoryConfig != nil && data.RepoMemoryConfig.ledgerEntry() != nil,
	}
	if c.trialMode {
		features["trial-repository"] = c.trialLogicalRepoSlug
	}
	if !data.BashDisabled {
		features["mcp-cli"] = cliServers
	}
	features["checkouts"] = checkouts
	var enclaves []*EnclaveRepository
	for _, enclave := range data.Enclaves {
		if enclave != nil && enclave.Agent != nil {
			enclaves = append(enclaves, enclave.Repos...)
		}
	}
	features["enclave-repositories"] = enclaves
	maps.Copy(features, systemPromptMemoryFeatures(data))
	features["safe-outputs"] = systemPromptSafeOutputs(data)
	return features
}

func systemPromptCheckouts(data *WorkflowData, activationNeeds []string) ([]map[string]any, map[string]string) {
	var checkouts []map[string]any
	bindings := make(map[string]string)
	environment := parseEnvYAMLSection(data.Env)
	for _, checkout := range data.CheckoutConfigs {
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
	if config := data.CacheMemoryConfig; config != nil {
		caches := make([]map[string]any, 0, len(config.Caches))
		for _, cache := range config.Caches {
			caches = append(caches, map[string]any{"id": cache.ID, "path": cacheMemoryDirFor(cache.ID), "description": cache.Description, "extensions": cache.AllowedExtensions})
		}
		features["cache-memory"] = caches
	}
	if config := data.RepoMemoryConfig; config != nil {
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
	if config := data.DriveMemoryConfig; config != nil {
		drives := make([]map[string]any, 0, len(config.Drives))
		for _, drive := range config.Drives {
			drives = append(drives, map[string]any{"id": drive.ID, "path": driveMemoryDirFor(drive.ID), "description": drive.Description, "restore-only": drive.RestoreOnly})
		}
		features["drive-memory"] = drives
	}
	if data.LedgerConfig.Enabled() {
		var ledgers []map[string]string
		for _, ledger := range data.LedgerConfig.Ledgers {
			ledgers = append(ledgers, map[string]string{"name": ledger.Name, "type": ledger.Type, "key": ledger.Key})
		}
		features["ledger"] = ledgers
		features["ledger-compaction"] = len(data.LedgerConfig.compactionEnabledLedgers()) > 0
	}
	return features
}

func generateSystemPromptSkillStep(yaml *strings.Builder, data *WorkflowData, operation string) {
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
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data))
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
	for name, builder := range handlerRegistry {
		if name == "create_report_incomplete_issue" {
			// This downstream handler is not registered as an agent-facing tool.
			continue
		}
		if handler := builder(config); handler != nil {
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
	for _, name := range collectLedgerSafeOutputToolNames(data.LedgerConfig) {
		tools[name] = 1
	}
	shared := make(map[string]any)
	for _, family := range []string{"dispatch_workflow", "call_workflow"} {
		handler := handlerRegistry[family](config)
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
	if lazySystemPromptSupported(data) {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_ISOLATION", systemPromptIsolation(data))
	}
	if len(data.WebhookSubscriptions) > 0 {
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
