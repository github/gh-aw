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
// model field. Paths refer to the resolved model, not the decoder.
var authoredWorkflowFields = map[string]struct{ domain, keys string }{
	"Name":                         {"identity", "name"},
	"Emoji":                        {"identity", "emoji"},
	"Description":                  {"identity", "description"},
	"Intent":                       {"identity", "intent"},
	"TrackerID":                    {"identity", "tracker-id"},
	"Labels":                       {"identity", "labels"},
	"Metadata":                     {"identity", "metadata.docs"},
	"Prompt.InlinedImports":        {"source", "inlined-imports"},
	"GitHubApp":                    {"policy", "github-app"},
	"Resources":                    {"source", "resources"},
	"ThreatDetectionSuppressions":  {"policy", "threat-detection-suppress"},
	"Source":                       {"source", "source"},
	"Redirect":                     {"source", "redirect"},
	"Triggers":                     {"actions", "on"},
	"Permissions":                  {"actions", "permissions"},
	"Concurrency":                  {"actions", "concurrency"},
	"ConcurrencyJobDiscriminator":  {"actions", "concurrency.job-discriminator"},
	"RunName":                      {"actions", "run-name"},
	"Env.YAML":                     {"execution", "env"},
	"If":                           {"actions", "if"},
	"TimeoutMinutes":               {"execution", "timeout-minutes"},
	"Steps":                        {"actions", "steps"},
	"PreSteps":                     {"actions", "pre-steps"},
	"PreAgentSteps":                {"actions", "pre-agent-steps"},
	"PostSteps":                    {"actions", "post-steps"},
	"RunsOn":                       {"execution", "runs-on"},
	"RunsOnSlim":                   {"actions", "runs-on-slim"},
	"Environment":                  {"execution", "environment"},
	"Container":                    {"execution", "container"},
	"Services":                     {"execution", "services"},
	"Jobs":                         {"actions", "jobs"},
	"Cache":                        {"actions", "cache"},
	"SafeOutputs":                  {"policy", "safe-outputs"},
	"Connectors":                   {"execution", "connectors"},
	"Tools":                        {"execution", "tools mcp-servers"},
	"Tools.LSP":                    {"execution", "tools.lsp lsp"},
	"Tools.ResolvedTimeout":        {"execution", "tools.timeout"},
	"Tools.ResolvedStartupTimeout": {"execution", "tools.startup-timeout"},
	"Model":                        {"execution", "model"},
	"Engine":                       {"execution", "engine"},

	"Triggers.SkipConditions":        {"actions", "on.skip-if-match on.skip-if-no-match on.skip-if-check-failing on.skip-roles on.skip-bots on.skip-author-associations"},
	"Triggers.ActivationFeedback":    {"actions", "on.reaction on.status-comment"},
	"Triggers.ActivationChecks":      {"actions", "on.stale-check on.report-blocked-version on.activation-context check-for-updates"},
	"Triggers.ActivationCredentials": {"actions", "on.github-token on.github-app"},
	"Triggers.ActivationHooks":       {"actions", "on.steps on.permissions on.needs on.restore-memory"},
	"Triggers.RunGating":             {"actions", "on.admission on.cooldown on.manual-approval on.stop-after"},
	"Triggers.TriggerAccess":         {"actions", "on.roles on.bots on.allow-bot-authored-trigger-comment user-rate-limit"},
	"Triggers.Commands":              {"actions", "on.command on.slash_command on.label_command"},
	"Observability":                  {"policy", "observability"},
	"SecretMasking":                  {"policy", "secret-masking"},
	"DailyAICredits":                 {"policy", "max-daily-ai-credits"},
	"WorkflowPolicy":                 {"policy", "strict features"},
	"Experiments":                    {"execution", "experiments"},
	"Graders":                        {"policy", "graders"},
	"Evals":                          {"policy", "evals"},
	"ExcludedEnv":                    {"execution", "excluded-env"},
	"AmbientFolders":                 {"execution", "ambient-folders"},
	"SkipIfDecision":                 {"execution", "skip-if-decision"},
	"TokenBroker":                    {"execution", "token-broker"},
	"Checkout":                       {"execution", "checkout"},
	"Sandbox":                        {"execution", "sandbox docker-image-pull-policy"},
	"MCPScripts":                     {"execution", "mcp-scripts"},
	"Network":                        {"execution", "network"},
	"Runner":                         {"execution", "runner"},
	"Enclaves":                       {"execution", "enclaves"},
	"ModelPolicy":                    {"execution", "models model-routing"},
	"Budgets":                        {"execution", "max-turns max-runs max-ai-credits max-turn-cache-misses max-tool-denials max-tool-calls"},
	"Tools.Memory":                   {"execution", "tools.cache-memory tools.drive-memory tools.comment-memory tools.repo-memory tools.ledger"},
	"Tools.WorkQueue":                {"execution", "tools.work-queue"},
	"Runtimes":                       {"execution", "runtimes"},
	"Skills":                         {"execution", "skills"},
	"Plugins":                        {"execution", "plugins"},
}

func TestWorkflowDataFieldOwnership(t *testing.T) {
	provenance := []string{
		"Document.Source", "Document.FrontmatterYAML", "Document.ResolvedFrontmatterYAML", "Document.FrontmatterFieldLines",
		"Document.FrontmatterHash", "Document.RoutingFrontmatterHash", "Document.BodyHash", "Document.RawMarkdown", "Document.ImportedFiles",
		"Document.ImportedMetadataDocuments", "Document.routingHashImports", "Document.IncludedFiles", "Document.ImportInputs",
		"Document.AgentImportSpec", "Document.RepositoryImports", "Env.Sources", "Document.ActionPinSourceVersions",
	}
	derived := []string{
		"engineCatalog", "sandboxedAgentStepCount",
		"DisplayName", "WorkflowID", "Prompt.ImportedMarkdown", "Prompt.ImportPaths", "Prompt.PromptImports", "Prompt.MainWorkflowMarkdown",
		"Prompt.PromptMarkdown", "Prompt.MarkdownContent", "SubAgentModels", "SubAgents", "AgentFile", "enginePrerequisites",
		"AgentImageRunner", "webFetchFallback", "NeedsTextOutput", "ServicePortExpressions", "KnownActionCredentialEnvVars",
	}
	awaitingEviction := map[string][]string{
		"run": {
			"engineDefinition",
		},
		"result": {"parseActionResolutionFailures"},
	}

	var fields []string
	for field := range reflect.TypeFor[WorkflowData]().Fields() {
		switch field.Name {
		case "Document", "Prompt", "Env":
			for child := range field.Type.Fields() {
				fields = append(fields, field.Name+"."+child.Name)
			}
		case "Triggers", "Tools":
			// The trigger summary and tool declarations own the section itself.
			// Classify resolved features separately for detection decisions.
			fields = append(fields, field.Name)
			section := field.Type
			if section.Kind() == reflect.Pointer {
				section = section.Elem()
			}
			for child := range section.Fields() {
				if strings.HasPrefix(child.Type.PkgPath(), "github.com/github/gh-aw/pkg/workflow/feature/") || child.Name == "ResolvedTimeout" || child.Name == "ResolvedStartupTimeout" {
					fields = append(fields, field.Name+"."+child.Name)
				}
			}
		default:
			fields = append(fields, field.Name)
		}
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
		"DryRun", "TrialMode", "TrialLogicalRepo",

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
			switch {
			case strings.HasPrefix(key, "on."), key == "check-for-updates", key == "user-rate-limit":
				assert.True(t, strings.HasPrefix(field, "Triggers."), "%s belongs under Triggers", key)
			case strings.HasPrefix(key, "tools."):
				assert.True(t, strings.HasPrefix(field, "Tools."), "%s belongs under Tools", key)
			}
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
