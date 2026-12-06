package workflow

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/goccy/go-yaml"
)

const systemPromptFeature = "system-prompt"
const systemPromptAgentMode = "${{ needs.activation.outputs.system_prompt_mode }}"
const systemPromptManifestDigest = "${{ needs.activation.outputs.system_prompt_manifest_sha256 }}"
const piPinnedSkillsEnv = "GH_AW_PI_PINNED_SKILL_NAMES"
const piProtectedWorkflowSkillsEnv = "GH_AW_PI_PROTECTED_WORKFLOW_SKILLS"

var lazyPinnedSkillName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// Only individual, immutable skill packages have a known registration name.
func lazyPinnedSkillNames(data *WorkflowData) ([]string, bool) {
	names := []string{}
	for _, reference := range activationSkillReferences(data) {
		spec := parseSkillRefSpec(reference.Skill)
		parts := strings.Split(spec.repoPath, "/")
		if !spec.isFullSHA || len(parts) != 3 {
			return nil, false
		}
		name := parts[2]
		if !lazyPinnedSkillName.MatchString(name) || strings.HasPrefix(name, "aw-") || slices.Contains(names, name) {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// Allow only the exact reviewed PR prefetch step, including its event bindings
// and read token. Changes to the shared import must be reviewed before admission.
func lazyPreAgentStepsSupported(steps string) bool {
	if steps == "" {
		return true
	}
	var parsed struct {
		Steps []map[string]any `yaml:"pre-agent-steps"`
	}
	if err := yaml.Unmarshal([]byte(steps), &parsed); err != nil || len(parsed.Steps) != 1 {
		return false
	}
	canonical, err := json.Marshal(parsed.Steps[0])
	return err == nil && fmt.Sprintf("%x", sha256.Sum256(canonical)) == "7d015f0d4b05ee9d1f3b63a528c1c245252ab839b0cf77e2239a1404e484da6b"
}

func systemPromptMode(data *WorkflowData) string {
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

// lazySystemPromptSupported only admits the managed Pi entry point with explicit,
// bare-mode skill discovery and AWF's standard Docker bind mounts.
func lazySystemPromptSupported(data *WorkflowData) bool {
	engine := data.EngineConfig
	if engine == nil || engine.ID != "pi" || !engine.Bare || engine.IsInlineDefinition ||
		engine.Command != "" || engine.Config != "" || engine.Driver != "" || engine.Durable != nil ||
		(engine.Version != "" && engine.Version != string(constants.DefaultPiVersion)) ||
		len(engine.Args) != 0 || len(engine.Env) != 0 || len(engine.Extensions) != 0 ||
		len(data.Plugins) != 0 || len(data.AmbientFolders) != 0 || enclavesEnabled(data) ||
		data.PreSteps != "" || data.CustomSteps != "" || !lazyPreAgentStepsSupported(data.PreAgentSteps) || data.PostSteps != "" ||
		data.UseSamples || data.IsDetectionRun || !isFirewallEnabled(data) || isArcDindTopology(data) ||
		getSandboxRuntimeProfile(data).Runtime != AgentRuntimeDocker ||
		isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data) {
		return false
	}
	if _, ok := lazyPinnedSkillNames(data); !ok {
		return false
	}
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
func (c *Compiler) systemPromptFeatures(data *WorkflowData) map[string]any {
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
	var checkouts []map[string]any
	for _, checkout := range data.CheckoutConfigs {
		if checkout != nil {
			checkouts = append(checkouts, map[string]any{
				"repository": checkout.Repository, "path": checkout.Path, "multi": checkout.Multi,
				"wiki": checkout.Wiki, "current": checkout.Current, "fetch-depth": checkout.FetchDepth,
				"fetch": checkout.Fetch, "sparse": checkout.SparseCheckout != "",
			})
		}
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

func generateSystemPromptSkillStep(yaml *strings.Builder, pinnedSkills []string, operation string) {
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
	if len(pinnedSkills) > 0 {
		encoded, _ := json.Marshal(pinnedSkills) //nolint:jsonmarshalignoredeerror // A string slice always marshals.
		writeYAMLEnv(yaml, "          ", piPinnedSkillsEnv, string(encoded))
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

func (c *Compiler) emitSystemPromptFeatures(yaml *strings.Builder, data *WorkflowData, mode string, featureJSON string) {
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MODE", mode)
	writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_FEATURES", featureJSON)
	if lazySystemPromptSupported(data) {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_ISOLATION", "pi-bare-awf-docker")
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
