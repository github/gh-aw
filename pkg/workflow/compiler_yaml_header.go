package workflow

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var compilerYAMLHeaderLog = logger.New("workflow:compiler_yaml_header")

func collectDetectionPolicyForManifest(outputs *SafeOutputsConfig) *lockmanifest.DetectionPolicy {
	policy := &lockmanifest.DetectionPolicy{Mode: "disabled"}
	if IsDetectionJobEnabled(outputs) {
		policy.Mode = "enabled"
	}
	if IsConditionalDetection(outputs) {
		policy.Mode = "conditional"
		policy.Condition = *outputs.ThreatDetection.EnabledExpr
	}
	return policy
}

func collectConnectorConfigsForManifest(connectors ConnectorState) []lockmanifest.ConnectorConfig {
	var configs []lockmanifest.ConnectorConfig
	for alias, connector := range connectors.Resolved {
		if connector == nil || connector.Plan == nil {
			continue
		}
		for _, trigger := range connector.Plan.TriggerNames() {
			config, ok := connector.Plan.TriggerConfig(trigger)
			if !ok {
				continue
			}
			configs = append(configs, lockmanifest.ConnectorConfig{
				Alias: alias, Trigger: trigger, Config: config,
			})
		}
	}
	slices.SortFunc(configs, func(a, b lockmanifest.ConnectorConfig) int {
		if order := strings.Compare(a.Alias, b.Alias); order != 0 {
			return order
		}
		return strings.Compare(a.Trigger, b.Trigger)
	})
	return configs
}

type headerInventory struct {
	markdown                lockmanifest.MarkdownMetadata // Full catalog from the activation metadata scan.
	dockerImages            []string                      // Display order from job construction.
	dockerImagePins         []lockmanifest.Container
	resolutionFailures      []lockmanifest.ResolutionFailure // Source and build lookups.
	admission               bool                             // Bound before dry-run narrowing.
	dynamicSecretReferences []string                         // Frontmatter plus the transformed body.
	secrets                 []string                         // Body references and workflow_call declarations.
	actions                 []string                         // Body references after pin mapping.
}

type headerInputs struct {
	split *SplitMetadata
	compilerBuild
	engineBinding
	skipHeader, noLogo         bool
	strict, dryRun, useSamples bool
	hasActionTag               bool
}

func (settings *buildSettings) headerInputs(engines engineBinding, strict, useSamples bool) headerInputs {
	return headerInputs{
		compilerBuild: settings.compilerBuild, engineBinding: engines,
		skipHeader: settings.skipHeader, noLogo: settings.noLogo,
		strict: strict, dryRun: settings.dryRun, useSamples: useSamples,
		hasActionTag: settings.actionTag != "",
	}
}

// generateWorkflowHeader generates the YAML header section including comments
// for description, source, imports/includes, frontmatter-hash, stop-time, and manual-approval.
// All ANSI escape codes are stripped from the output.
// The gh-aw-metadata line is placed first for easy machine parsing.
func (h headerInputs) generateWorkflowHeader(yaml *strings.Builder, data *WorkflowData, frontmatterHash, bodyHash string, inventory headerInventory, repoConfig *RepoConfig) error {
	// Skip the ASCII art banner in wasm/editor mode — it takes up too much space
	if h.skipHeader {
		compilerYAMLHeaderLog.Print("Skipping workflow header generation (skipHeader set)")
		return nil
	}
	compilerYAMLHeaderLog.Printf("Generating workflow header: secrets=%d, actions=%d, has_frontmatter_hash=%t", len(inventory.secrets), len(inventory.actions), frontmatterHash != "")
	h.generateLockMetadataHeader(yaml, data, frontmatterHash, bodyHash)
	if err := generateManifestHeader(yaml, data, inventory, h.useSamples); err != nil {
		return err
	}
	h.generateDescriptiveHeader(yaml, data, shouldIncludeLockFileLogo(repoConfig, h.noLogo))
	generateSourceHeader(yaml, data)
	generateConfigHeader(yaml, data.Env, inventory.secrets, inventory.actions, inventory.dockerImages)
	generateApprovalHeader(yaml, data.Triggers.RunGating)
	return nil
}

func (h headerInputs) generateLockMetadataHeader(yaml *strings.Builder, data *WorkflowData, frontmatterHash, bodyHash string) {
	// Add lock metadata as the very first line for easy machine parsing.
	// Single-line JSON format to minimize merge conflicts.
	if frontmatterHash != "" {
		agentInfo := AgentMetadataInfo{}
		// Agent ID: prefer EngineConfig.ID, fall back to legacy AI field
		if data.Engine != nil && data.Engine.ID != "" {
			agentInfo.AgentID = data.Engine.ID

		}
		// Agent model: only include if statically configured
		if data.Model != "" {
			agentInfo.AgentModel = data.Model
		}
		if agentInfo.AgentID == "copilot" {
			agentInfo.EngineBaseURLCustomized = isCopilotCustomConfig(workflowEngineSettings(data))
		}
		// Detection agent info: only if threat detection has its own engine config
		if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && data.SafeOutputs.ThreatDetection.EngineConfig != nil {
			agentInfo.DetectionAgentID = data.SafeOutputs.ThreatDetection.EngineConfig.ID
			agentInfo.DetectionAgentModel = data.SafeOutputs.ThreatDetection.Model
		}
		agentInfo.EngineVersions = h.collectEngineVersionsForMetadata(data)
		agentInfo.AgentImageRunner = data.AgentImageRunner
		metadata := h.lockMetadata(LockHashInfo{FrontmatterHash: frontmatterHash, BodyHash: bodyHash}, data.Triggers.RunGating.StopAfter, h.strict, agentInfo)
		metadata.Docs = data.Metadata.Docs
		metadata.SplitMetadata = h.split
		metadata.DryRun = h.dryRun
		if metadata.CompilerVersion == "" && h.hasActionTag {
			metadata.CompilerVersion = h.version
		}
		metadataJSON, err := metadata.ToJSON()
		if err != nil {
			compilerYAMLHeaderLog.Printf("Lock metadata JSON serialization failed, falling back to legacy frontmatter-hash header: %v", err)
			// Fallback to legacy format if JSON serialization fails
			fmt.Fprintf(yaml, "# frontmatter-hash: %s\n", frontmatterHash) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		} else {
			fmt.Fprintf(yaml, "# gh-aw-metadata: %s\n", metadataJSON) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
}

func generateManifestHeader(yaml *strings.Builder, data *WorkflowData, inventory headerInventory, useSamples bool) error {
	// Embed the gh-aw-manifest immediately after gh-aw-metadata for easy machine parsing.
	// The manifest records safe-update inventory and normalized webhook declarations
	// for CAO discovery without interpreting generated workflow steps.
	manifest := lockmanifest.New(inventory.secrets, inventory.actions, inventory.resolutionFailures, inventory.dockerImagePins, data.Redirect, data.Skills.Specs(), data.Plugins.Strings(), data.Triggers.HasPullRequest, data.Triggers.HasPullRequestTarget)
	manifest.DynamicSecretReferences = lockmanifest.NormalizeDynamicSecretReferences(inventory.dynamicSecretReferences)
	manifest.ConnectorConfigs = collectConnectorConfigsForManifest(data.Connectors)
	if data.EffectiveTools().WorkQueue.IsWorker() {
		manifest.WorkQueue = &lockmanifest.WorkQueue{Worker: true}
	}
	manifest.ThreatDetectionSuppressions = data.ThreatDetectionSuppressions
	manifest.MemoryValidationScripts = collectMemoryValidationScripts(data)
	manifest.MCPServers = manifestInventory(data, useSamples)
	manifest.ThreatDetection = collectDetectionPolicyForManifest(data.SafeOutputs)
	manifest.Admission = inventory.admission
	if data.SafeOutputs != nil && safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) {
		manifest.SafeOutputAuthorization = data.SafeOutputs.AuthorizationCoverage
	}
	manifest.WebhookSubscriptions = data.Connectors.WebhookSubscriptions
	line, err := manifest.Header(yaml.String(), inventory.markdown.Records)
	if err != nil {
		return fmt.Errorf("cannot generate gh-aw-manifest header: %w", err)
	}
	yaml.WriteString(line)
	return nil
}

func (b compilerBuild) generateDescriptiveHeader(yaml *strings.Builder, data *WorkflowData, logo bool) {
	// Add workflow header with logo and instructions
	sourceFile := "the corresponding .md file"
	if data.Source != "" {
		sourceFile = data.Source
	}
	header := b.workflowHeader(sourceFile, "gh-aw", "", logo)
	yaml.WriteString(header)

	// Add description comment if provided
	if data.Description != "" {
		cleanDescription := stringutil.StripANSI(data.Description)
		// Split description into lines and prefix each with "# "
		descriptionLines := strings.SplitSeq(strings.TrimSpace(cleanDescription), "\n")
		for line := range descriptionLines {
			fmt.Fprintf(yaml, "# %s\n", strings.TrimSpace(line)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add intent comment if provided
	if data.Intent != "" {
		if data.Description != "" {
			yaml.WriteString("#\n")
		}
		cleanIntent := stringutil.StripANSI(data.Intent)
		intentLines := strings.SplitSeq(strings.TrimSpace(cleanIntent), "\n")
		first := true
		for line := range intentLines {
			if first {
				fmt.Fprintf(yaml, "# Intent: %s\n", strings.TrimSpace(line)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
				first = false
				continue
			}
			// Indent continuation lines so they stay visually attached to the intent block
			fmt.Fprintf(yaml, "#         %s\n", strings.TrimSpace(line)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
}

func generateSourceHeader(yaml *strings.Builder, data *WorkflowData) {
	// Add source comment if provided
	if data.Source != "" {
		yaml.WriteString("#\n")
		cleanSource := stringutil.StripANSI(data.Source)
		// Normalize to Unix paths (forward slashes) for cross-platform compatibility
		cleanSource = filepath.ToSlash(cleanSource)
		fmt.Fprintf(yaml, "# Source: %s\n", cleanSource) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add manifest of imported/included files if any exist
	// Build a user-visible imports list by filtering out internal builtin engine paths
	// (e.g. "@builtin:engines/copilot.md") which are implementation details.
	var visibleImports []string
	for _, file := range data.Document.ImportedFiles {
		if !strings.HasPrefix(file, parser.BuiltinPathPrefix) {
			visibleImports = append(visibleImports, file)
		}
	}

	if len(visibleImports) > 0 || len(data.Document.IncludedFiles) > 0 {
		yaml.WriteString("#\n")
		yaml.WriteString("# Resolved workflow manifest:\n")

		if len(visibleImports) > 0 {
			yaml.WriteString("#   Imports:\n")
			for _, file := range visibleImports {
				cleanFile := stringutil.StripANSI(file)
				// Normalize to Unix paths (forward slashes) for cross-platform compatibility
				cleanFile = filepath.ToSlash(cleanFile)
				fmt.Fprintf(yaml, "#     - %s\n", cleanFile) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}

		if len(data.Document.IncludedFiles) > 0 {
			yaml.WriteString("#   Includes:\n")
			for _, file := range data.Document.IncludedFiles {
				cleanFile := stringutil.StripANSI(file)
				// Normalize to Unix paths (forward slashes) for cross-platform compatibility
				cleanFile = filepath.ToSlash(cleanFile)
				fmt.Fprintf(yaml, "#     - %s\n", cleanFile) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}
	}

	// Add inlined-imports comment to indicate the field was used at compile time
	if data.Prompt.InlinedImports {
		yaml.WriteString("#\n")
		yaml.WriteString("# inlined-imports: true\n")
	}
}

func generateConfigHeader(yaml *strings.Builder, env WorkflowEnv, secrets, actions, dockerImages []string) {
	// Add frontmatter-declared env vars with source attribution.
	// Note: programmatically injected env vars (e.g. OTEL_* from OTLP config) are not listed here.
	if len(env.Sources) > 0 {
		yaml.WriteString("#\n")
		yaml.WriteString("# Frontmatter env variables:\n")
		// Sort keys for deterministic output
		keys := sliceutil.SortedKeys(env.Sources)
		for _, k := range keys {
			fmt.Fprintf(yaml, "#   - %s: %s\n", k, env.Sources[k]) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add list of secrets referenced in the workflow
	if len(secrets) > 0 {
		yaml.WriteString("#\n")
		yaml.WriteString("# Secrets used:\n")
		for _, s := range secrets {
			fmt.Fprintf(yaml, "#   - %s\n", s) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add list of external custom actions referenced in the workflow
	if len(actions) > 0 {
		yaml.WriteString("#\n")
		yaml.WriteString("# Custom actions used:\n")
		for _, a := range actions {
			fmt.Fprintf(yaml, "#   - %s\n", a) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}

	// Add list of container images used in the workflow
	if len(dockerImages) > 0 {
		yaml.WriteString("#\n")
		yaml.WriteString("# Container images used:\n")
		for _, img := range dockerImages {
			fmt.Fprintf(yaml, "#   - %s\n", img) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
}

func generateApprovalHeader(yaml *strings.Builder, gating rungating.Resolved) {
	// Add stop-time comment if configured
	if gating.HasStopTime() {
		yaml.WriteString("#\n")
		cleanStopTime := stringutil.StripANSI(gating.StopAfter)
		fmt.Fprintf(yaml, "# Effective stop-time: %s\n", cleanStopTime) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	// Add manual-approval comment if configured
	if gating.HasManualApproval() {
		yaml.WriteString("#\n")
		cleanManualApproval := stringutil.StripANSI(gating.ManualApproval)
		fmt.Fprintf(yaml, "# Manual approval required: environment '%s'\n", cleanManualApproval) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	yaml.WriteString("\n")
}
