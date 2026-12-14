//go:build !integration

package workflow

import (
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const maxFrontmatterConfigFields = 20

func TestHubStructFieldCountRatchet(t *testing.T) {
	assert.LessOrEqual(t, reflect.TypeFor[FrontmatterConfig]().NumField(), maxFrontmatterConfigFields,
		"FrontmatterConfig: keep optional settings in feature packages. Lower the cap when removing fields (ADR-87484).")
}

// One resolved field can own several authored keys. Decode-only keys need no
// model field. Keep paths independent of the temporary Slices wrapper.
var authoredWorkflowFields = map[string]struct{ domain, keys string }{
	"FrontmatterName":             {"identity", "name"},
	"FrontmatterEmoji":            {"identity", "emoji"},
	"Description":                 {"identity", "description"},
	"Intent":                      {"identity", "intent"},
	"TrackerID":                   {"identity", "tracker-id"},
	"Labels":                      {"identity", "labels"},
	"Resources":                   {"source", "resources"},
	"ThreatDetectionSuppressions": {"policy", "threat-detection-suppress"},
	"Source":                      {"source", "source"},
	"Redirect":                    {"source", "redirect"},
	"Triggers":                    {"actions", "on"},
	"Permissions":                 {"actions", "permissions"},
	"Concurrency":                 {"actions", "concurrency"},
	"ConcurrencyJobDiscriminator": {"actions", "concurrency.job-discriminator"},
	"RunName":                     {"actions", "run-name"},
	"Env":                         {"execution", "env"},
	"If":                          {"actions", "if"},
	"TimeoutMinutes":              {"execution", "timeout-minutes"},
	"CustomSteps":                 {"actions", "steps"},
	"PreSteps":                    {"actions", "pre-steps"},
	"PreAgentSteps":               {"actions", "pre-agent-steps"},
	"PostSteps":                   {"actions", "post-steps"},
	"RunsOn":                      {"execution", "runs-on"},
	"RunsOnSlim":                  {"actions", "runs-on-slim"},
	"Environment":                 {"execution", "environment"},
	"Container":                   {"execution", "container"},
	"Services":                    {"execution", "services"},
	"Jobs":                        {"actions", "jobs"},
	"Cache":                       {"actions", "cache"},
	"SafeOutputs":                 {"policy", "safe-outputs"},
	"Connectors":                  {"execution", "connectors"},
	"Tools":                       {"execution", "tools mcp-servers"},
	"ToolsTimeout":                {"execution", "tools.timeout"},
	"ToolsStartupTimeout":         {"execution", "tools.startup-timeout"},
	"Model":                       {"execution", "model"},
	"EngineConfig":                {"execution", "engine"},

	"Slices.SkipConditions":        {"actions", "on.skip-if-match on.skip-if-no-match on.skip-if-check-failing on.skip-roles on.skip-bots on.skip-author-associations"},
	"Slices.ActivationFeedback":    {"actions", "on.reaction on.status-comment"},
	"Slices.ActivationChecks":      {"actions", "on.stale-check on.report-blocked-version on.activation-context check-for-updates"},
	"Slices.ActivationCredentials": {"actions", "on.github-token on.github-app"},
	"Slices.ActivationHooks":       {"actions", "on.steps on.permissions on.needs on.restore-memory"},
	"Slices.RunGating":             {"actions", "on.admission on.cooldown on.manual-approval on.stop-after"},
	"Slices.TriggerAccess":         {"actions", "on.roles on.bots on.allow-bot-authored-trigger-comment user-rate-limit"},
	"Slices.Commands":              {"actions", "on.command on.slash_command on.label_command"},
	"Slices.Observability":         {"policy", "observability"},
	"Slices.SecretMasking":         {"policy", "secret-masking"},
	"Slices.DailyAICredits":        {"policy", "max-daily-ai-credits"},
	"Slices.WorkflowPolicy":        {"policy", "strict features inlined-imports metadata.docs docker-image-pull-policy github-app"},
	"Slices.Experiments":           {"execution", "experiments"},
	"Slices.Graders":               {"policy", "graders"},
	"Slices.Evals":                 {"policy", "evals"},
	"Slices.ExcludedEnv":           {"execution", "excluded-env"},
	"Slices.AmbientFolders":        {"execution", "ambient-folders"},
	"Slices.SkipIfDecision":        {"execution", "skip-if-decision"},
	"Slices.TokenBroker":           {"execution", "token-broker"},
	"Slices.Checkout":              {"execution", "checkout"},
	"Slices.Sandbox":               {"execution", "sandbox"},
	"Slices.MCPScripts":            {"execution", "mcp-scripts"},
	"Slices.Network":               {"execution", "network"},
	"Slices.Runner":                {"execution", "runner"},
	"Slices.LSP":                   {"execution", "tools.lsp lsp"},
	"Slices.Enclaves":              {"execution", "enclaves"},
	"Slices.ModelPolicy":           {"execution", "models model-routing"},
	"Slices.Budgets":               {"execution", "max-turns max-runs max-ai-credits max-turn-cache-misses max-tool-denials max-tool-calls"},
	"Slices.Memory":                {"execution", "tools.cache-memory tools.drive-memory tools.comment-memory tools.repo-memory tools.ledger"},
	"Slices.WorkQueue":             {"execution", "tools.work-queue"},
	"Slices.Runtimes":              {"execution", "runtimes"},
	"Slices.Skills":                {"execution", "skills"},
	"Slices.Plugins":               {"execution", "plugins"},
}

func TestWorkflowDataFieldOwnership(t *testing.T) {
	provenance := []string{
		"SourceDocument", "FrontmatterYAML", "ResolvedFrontmatterYAML", "FrontmatterFieldLines",
		"FrontmatterHash", "RoutingFrontmatterHash", "BodyHash", "RawMarkdown", "ImportedFiles",
		"ImportedMetadataDocuments", "routingHashImports", "IncludedFiles", "ImportInputs",
		"AgentImportSpec", "RepositoryImports", "EnvSources", "ActionPinSourceVersions",
	}
	derived := []string{
		"Name", "WorkflowID", "ImportedMarkdown", "ImportPaths", "PromptImports", "MainWorkflowMarkdown",
		"PromptMarkdown", "MarkdownContent", "SubAgentModels", "SubAgents", "AgentFile", "enginePrerequisites",
		"AgentImageRunner", "webFetchFallback", "NeedsTextOutput", "ServicePortExpressions", "KnownActionCredentialEnvVars",
	}
	awaitingEviction := map[string][]string{
		"host": {
			"RepoProtectedFilesExclude", "DryRun", "TrialMode", "TrialLogicalRepo", "StrictMode", "AllowActionRefs",
			"ValidateAWFConfig", "ActionMode", "stringSource", "ActionPinMappings", "ActionPinPrefixes", "ContainerPinMappings", "GHES",
		},
		"run": {
			"GeneratedPreSteps", "activationJobOmitted", "sandboxedRunStepSections", "sandboxedRunStepCounter",
			"engineDefinition", "AgentJobNeeds", "SafeOutputsInputEnvVars",
		},
		"result": {"ResolvedDependencyFiles", "CompiledPromptMarkdown", "DockerImages", "DockerImagePins", "parseActionResolutionFailures"},
	}

	var fields []string
	for field := range reflect.TypeFor[WorkflowData]().Fields() {
		if field.Name == "Slices" {
			for feature := range field.Type.Fields() {
				fields = append(fields, "Slices."+feature.Name)
			}
			continue
		}
		fields = append(fields, field.Name)
	}
	classified := slices.Collect(maps.Keys(authoredWorkflowFields))
	classified = append(classified, provenance...)
	classified = append(classified, derived...)
	var evictions []string
	for owner, names := range awaitingEviction {
		assert.Contains(t, []string{"host", "agentrun", "run", "result"}, owner)
		evictions = append(evictions, names...)
	}
	assert.ElementsMatch(t, fields, append(classified, evictions...), "classify each WorkflowData field exactly once")

	// Freeze the original names. Only removing a declaration retires its debt;
	// neither reclassifying it as derived nor swapping in a new flag counts.
	baseline := []string{
		"RepoProtectedFilesExclude", "DryRun", "TrialMode", "TrialLogicalRepo", "StrictMode", "AllowActionRefs",
		"ValidateAWFConfig", "ActionMode", "stringSource", "ActionPinMappings", "ActionPinPrefixes", "ContainerPinMappings", "GHES",
		"GeneratedPreSteps", "activationJobOmitted", "sandboxedRunStepSections", "sandboxedRunStepCounter",
		"engineDefinition", "AgentJobNeeds", "SafeOutputsInputEnvVars",
		"ResolvedDependencyFiles", "CompiledPromptMarkdown", "DockerImages", "DockerImagePins", "parseActionResolutionFailures",
	}
	remaining := slices.DeleteFunc(baseline, func(name string) bool { return !slices.Contains(fields, name) })
	assert.ElementsMatch(t, remaining, evictions, "the awaiting-eviction list may only shrink as fields leave WorkflowData")
}

func TestWorkflowDataAuthoredKeys(t *testing.T) {
	raw, err := os.ReadFile("../parser/schemas/main_workflow_schema.json")
	require.NoError(t, err)
	var schema map[string]any
	require.NoError(t, json.Unmarshal(raw, &schema))
	owners := make(map[string]string)
	for field, entry := range authoredWorkflowFields {
		assert.Contains(t, []string{"identity", "source", "actions", "execution", "policy"}, entry.domain, field)
		keys := strings.Fields(entry.keys)
		assert.NotEmpty(t, keys, field)
		for _, key := range keys {
			assert.True(t, schemaDeclaresWorkflowKey(schema, strings.Split(key, ".")), "%s claims unknown workflow key %s", field, key)
			assert.NotContains(t, owners, key, "%s already owned by %s, also claimed by %s", key, owners[key], field)
			owners[key] = field
		}
	}
}

func schemaDeclaresWorkflowKey(node any, path []string) bool {
	if len(path) == 0 {
		allowed, isBoolean := node.(bool)
		return !isBoolean || allowed
	}
	schema, ok := node.(map[string]any)
	if !ok {
		return false
	}
	properties, _ := schema["properties"].(map[string]any)
	if child, ok := properties[path[0]]; ok && schemaDeclaresWorkflowKey(child, path[1:]) {
		return true
	}
	alternatives, _ := schema["oneOf"].([]any)
	return slices.ContainsFunc(alternatives, func(branch any) bool {
		return schemaDeclaresWorkflowKey(branch, path)
	})
}
