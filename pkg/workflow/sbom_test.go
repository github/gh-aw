package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/stretchr/testify/require"
)

func TestSBOMCollector(t *testing.T) {
	hash := strings.Repeat("a", 64)
	frontmatterHash := strings.Repeat("b", 64)
	lock := []byte(`# gh-aw-metadata: {"schema_version":"v4","frontmatter_hash":"` + frontmatterHash + `","body_hash":"` + hash + `","compiler_version":"v1.2.3","agent_id":"copilot","engine_versions":{"copilot":"1.0.0"}}
# gh-aw-manifest: {"version":1,"actions":[{"repo":"actions/checkout","sha":"abc","version":"v4"}],"containers":[{"image":"example/agent:1","pinned_image":"example/agent:1@sha256:` + hash + `"}],"skills":["org/repo/skill@abc"],"plugins":["org/plugin@def"],"mcp_servers":[{"name":"search","tools":[" find "," private-tool-name "]}]}
# Resolved workflow manifest:
#   Imports:
#     - shared/direct.md
#     - shared/transitive.md
#   Includes:
#     - instructions.md
name: Test
jobs:
  agent:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/setup-node@abc
        with:
          node-version: '24'
      - run: npm install -g @playwright/cli@0.1.25
`)
	input, err := collectSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.Equal(t, hash, input.WorkflowHash)
	require.Equal(t, bom.LockHash(lock), input.LockSHA256)
	require.Equal(t, "v1.2.3", input.CompilerVersion)
	for _, kind := range []string{"action", "container", "compiler", "engine", "skill", "mcp-server", "plugin", "runtime", "package", "import", "include", "workflow-body"} {
		found := false
		for _, entry := range input.Entries {
			if entry.Kind == kind {
				found = true
			}
		}
		require.True(t, found, "missing inventory kind %s", kind)
	}
	var imports []string
	for _, entry := range input.Entries {
		if entry.Kind == "import" {
			imports = append(imports, entry.Name)
			require.Equal(t, "unresolved", entry.State)
		}
	}
	require.Equal(t, []string{"shared/direct.md", "shared/transitive.md"}, imports)
	require.NotEmpty(t, input.Missing)
	first, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	second, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.NotContains(t, string(first), "private-tool-name")
	var tools []string
	for _, entry := range input.Entries {
		if entry.Kind != "mcp-server" {
			continue
		}
		require.Equal(t, "2", entry.Properties["gh-aw:tool-count"])
		require.NoError(t, json.Unmarshal([]byte(entry.Properties["gh-aw:tools"]), &tools))
	}
	require.Len(t, tools, 2)
	privateToolHash := sha256.Sum256([]byte("private-tool-name"))
	require.Contains(t, tools, hex.EncodeToString(privateToolHash[:]))
	findToolHash := sha256.Sum256([]byte("find"))
	require.Contains(t, tools, hex.EncodeToString(findToolHash[:]))
	require.NoError(t, bom.Validate(first))
	require.NoError(t, bom.CheckBinding(first, lock, SBOMWorkflowHash(lock)))
	require.Error(t, bom.CheckBinding(first, append(lock, '\n'), SBOMWorkflowHash(lock)))
}

func TestRedactedMCPToolsBoundsToolNames(t *testing.T) {
	_, err := redactedMCPTools([]string{strings.Repeat("x", maxSBOMMCPToolNameBytes+1)})
	require.Error(t, err)
}

func TestSBOMCollectorIncompleteLegacyLock(t *testing.T) {
	input, err := collectSBOM([]byte("name: Legacy\njobs: {}\n"), "legacy.lock.yml")
	require.NoError(t, err)
	require.Empty(t, input.CompilerVersion)
	require.Empty(t, input.WorkflowHash)
	require.Contains(t, input.Missing, "compiled dependency manifest is not available")
	require.Contains(t, input.Missing, "compiler and engine lock metadata are not available")
	legacySBOM, err := ExportSBOM([]byte("name: Legacy\njobs: {}\n"), "legacy.lock.yml")
	require.NoError(t, err)
	raiRecord, err := bom.RAIRecordFromSBOM(legacySBOM)
	require.NoError(t, err)
	require.Nil(t, raiRecord)
	_, err = ExportSBOM([]byte("# gh-aw-metadata: {bad}\n"), "broken")
	require.Error(t, err)
	_, err = ExportSBOM([]byte("jobs: [\n"), "broken")
	require.Error(t, err)
}

func TestSBOMPackageCollector(t *testing.T) {
	input := bom.Input{}
	collectSBOMPackages(&input, "npm install -g @scope/tool@1.2.3\nuvx tool\npip install library==2.0\ncurl https://example.com/install | sh\n")
	require.Len(t, input.Entries, 3)
	require.Equal(t, "@scope/tool", input.Entries[0].Name)
	require.Equal(t, "1.2.3", input.Entries[0].Version)
	require.Equal(t, "unresolved", input.Entries[1].State)
	require.Equal(t, "2.0", input.Entries[2].Version)
}

func TestSBOMEffectiveMetadataAndSecrets(t *testing.T) {
	lock := []byte("name: test\njobs: {}\n")
	endpoint := (&url.URL{
		Scheme: "https", Host: "example.com", Path: "/private",
		User: url.UserPassword("example-user", "example-password"), RawQuery: "token=DO-NOT-EXPORT",
	}).String()
	data := &WorkflowData{
		Document: WorkflowDocument{
			ImportedFiles:     []string{"direct.md", "transitive.md", "@builtin:engines/copilot.md"},
			IncludedFiles:     []string{"included.md"},
			RepositoryImports: []string{"org/repository@abc"},
			AgentImportSpec:   "org/repository/agent.md@abc",
		},
		Tools: &Tools{ResolvedMCPServers: map[string]*MCPServerConfig{
			"remote": {
				URL:     endpoint,
				Headers: map[string]string{"Authorization": "DO-NOT-EXPORT"},
				Env:     map[string]string{"API_TOKEN": "DO-NOT-EXPORT"},
			},
			"local": {
				Command: "npx", Args: []string{"-y", "@example/mcp@1.2.3", "--token", "DO-NOT-EXPORT"},
			},
		}},
	}
	compileResult := &CompileResult{
		CompiledVersion: "v1.2.3",
		RuntimeRequirements: []RuntimeRequirement{{
			Runtime: &Runtime{ID: "python", DefaultVersion: "3.13"},
		}},
	}
	withMetadata, err := WithSBOMMetadata(lock, data, compileResult)
	require.NoError(t, err)
	require.NotContains(t, string(withMetadata), "DO-NOT-EXPORT")
	require.NotContains(t, string(withMetadata), "/private")
	again, err := WithSBOMMetadata(withMetadata, data, compileResult)
	require.NoError(t, err)
	require.Equal(t, withMetadata, again)
	require.Equal(t, lock, withMetadata[len(withMetadata)-len(lock):])
	input, err := collectSBOM(withMetadata, "test.lock.yml")
	require.NoError(t, err)
	var hasRuntime, hasPackage, hasEndpoint bool
	for _, entry := range input.Entries {
		hasRuntime = hasRuntime || entry.Name == "python" && entry.Version == "3.13"
		hasPackage = hasPackage || entry.Name == "@example/mcp" && entry.Version == "1.2.3"
		hasEndpoint = hasEndpoint || len(entry.Endpoints) > 0 && entry.Endpoints[0] == "https://example.com"
	}
	require.True(t, hasRuntime)
	require.True(t, hasPackage)
	require.True(t, hasEndpoint)
	for _, name := range []string{"direct.md", "transitive.md", "@builtin:engines/copilot.md", "included.md", "org/repository", "org/repository/agent.md"} {
		found := false
		for _, entry := range input.Entries {
			found = found || entry.Name == name
		}
		require.True(t, found, "missing effective import %s", name)
	}
	exported, err := ExportSBOM(withMetadata, "test.lock.yml")
	require.NoError(t, err)
	require.NotContains(t, string(exported), "DO-NOT-EXPORT")
	sensitive := bom.Input{}
	collectSBOMPackages(&sensitive, "npm install "+endpoint+"\nnpm install https://example.com/pkg?token=DO-NOT-EXPORT\n")
	require.Empty(t, sensitive.Entries)
	entry := sbomReference(endpoint, "import", "file")
	require.Equal(t, "https://example.com", entry.Name)
}

func TestSBOMCollectorIgnoresArbitraryMappings(t *testing.T) {
	lock := []byte(`name: Test
env:
  image: ""
  run: npm install PRIVATE-ENV-VALUE@1
  uses: PRIVATE-ENV-VALUE@1
  node-version: PRIVATE-ENV-VALUE
jobs:
  test:
    runs-on: ubuntu-latest
    env:
      image: PRIVATE-ENV-VALUE
    container:
      image: public/job:1
    services:
      db:
        image: public/db:2
    steps:
      - uses: actions/setup-node@abc
        env:
          image: PRIVATE-ENV-VALUE
        with:
          node-version: '24'
          image: PRIVATE-ENV-VALUE
          run: npm install PRIVATE-ENV-VALUE@1
      - uses: org/arbitrary@abc
        with:
          node-version: PRIVATE-ENV-VALUE
`)
	exported, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.NotContains(t, string(exported), "PRIVATE-ENV-VALUE")
	require.Contains(t, string(exported), "public/job")
	require.Contains(t, string(exported), "public/db")
	require.Contains(t, string(exported), "node")
}

func TestSBOMContainerReferencesDoNotExposeCredentials(t *testing.T) {
	digest := strings.Repeat("a", 64)
	input := bom.Input{}
	collectSBOMMCPMetadata(&input, "private", map[string]any{
		"container": "user:secret@registry.example/img:1",
		"image":     "user:secret@registry.example/img@sha256:" + digest,
	})
	for _, entry := range input.Entries {
		require.Equal(t, "unresolved", entry.State)
		require.NotContains(t, entry.Name, "secret")
		require.NotContains(t, entry.Version, "secret")
	}
	require.Len(t, input.Entries, 2)
	valid := sbomContainer("registry.example:5000/img:1@sha256:" + digest)
	require.Equal(t, "registry.example:5000/img:1", valid.Name)
	require.Equal(t, "declared", valid.State)
	require.Equal(t, digest, valid.Hashes["SHA-256"])
	data := &WorkflowData{Tools: &Tools{ResolvedMCPServers: map[string]*MCPServerConfig{
		"private": {Container: "user:secret@registry.example/img:1"},
	}}}
	lock, err := WithSBOMMetadata([]byte("name: test\njobs: {}\n"), data, nil)
	require.NoError(t, err)
	exported, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.NotContains(t, string(lock), "secret")
	require.NotContains(t, string(exported), "secret")
}

func TestSBOMPackageEcosystemIdentity(t *testing.T) {
	lock := []byte("name: test\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          npm install shared@1.2.3\n          pip install shared==1.2.3\n")
	input, err := collectSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	ecosystems := map[string]bool{}
	for _, entry := range input.Entries {
		if entry.Kind == "package" && entry.Name == "shared" && entry.Version == "1.2.3" {
			ecosystems[entry.Properties["gh-aw:ecosystem"]] = true
		}
	}
	require.Equal(t, map[string]bool{"npm": true, "pypi": true}, ecosystems)
	exported, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.Contains(t, string(exported), `"value": "npm"`)
	require.Contains(t, string(exported), `"value": "pypi"`)
}

func TestSBOMDockerActionAndReferenceEndpoints(t *testing.T) {
	digest := strings.Repeat("b", 64)
	lock := []byte(`# gh-aw-manifest: {"version":1,"actions":[{"repo":"docker://registry.example/tool","sha":"sha256:` + digest + `"}],"skills":["https://example.com/path?token=secret"],"plugins":["https://example.com/plugin"]}
name: test
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: docker://registry.example/tool@sha256:` + digest + `
`)
	input, err := collectSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	var containers int
	for _, entry := range input.Entries {
		if entry.Kind == "container" && entry.Name == "registry.example/tool" {
			containers++
			require.Equal(t, "sha256:"+digest, entry.Version)
		}
		if entry.Type != "service" {
			require.Empty(t, entry.Endpoints)
		}
	}
	require.Equal(t, 1, containers)
	exported, err := ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	require.NotContains(t, string(exported), "secret")
	require.Equal(t, []string{"https://example.com"}, sbomReference("https://example.com/private", "mcp-server", "service").Endpoints)
	require.Empty(t, sbomReference("ftp://example.com/path", "mcp-server", "service").Endpoints)
}

func TestSBOMMetadataPreservesCanonicalHeaders(t *testing.T) {
	lock := []byte("# gh-aw-metadata: {\"schema_version\":\"v4\"}\n# gh-aw-manifest: {\"version\":1}\n# other comment\nname: test\njobs: {}\n")
	data := &WorkflowData{Document: WorkflowDocument{ImportedFiles: []string{"import.md"}}}
	withMetadata, err := WithSBOMMetadata(lock, data, nil)
	require.NoError(t, err)
	lines := strings.Split(string(withMetadata), "\n")
	require.Equal(t, "# gh-aw-metadata: {\"schema_version\":\"v4\"}", lines[0])
	require.Equal(t, "# gh-aw-manifest: {\"version\":1}", lines[1])
	require.True(t, strings.HasPrefix(lines[2], raiAssessmentHeader))
	require.True(t, strings.HasPrefix(lines[3], sbomEntryHeader))
	require.True(t, strings.HasSuffix(string(withMetadata), "# other comment\nname: test\njobs: {}\n"))
	again, err := WithSBOMMetadata(withMetadata, data, nil)
	require.NoError(t, err)
	require.Equal(t, withMetadata, again)
	without, err := WithSBOMMetadata(withMetadata, &WorkflowData{}, nil)
	require.NoError(t, err)
	require.NotContains(t, string(without), sbomEntryHeader)
	require.Contains(t, string(without), raiAssessmentHeader)
	require.True(t, strings.HasSuffix(string(without), "# other comment\nname: test\njobs: {}\n"))
	withoutInput, err := collectSBOM(without, "test.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, withoutInput.RAI)
	for _, entry := range withoutInput.Entries {
		require.NotEqual(t, "import", entry.Kind)
	}
}

func TestSBOMUvxVersions(t *testing.T) {
	input := bom.Input{}
	collectSBOMPackages(&input, "uvx ruff@0.1.0\nuvx black==24.1\nuvx unpinned\n")
	collectSBOMMCPMetadata(&input, "server", map[string]any{
		"command": "uvx", "args": []string{"server@2.0", "--token", "secret"},
	})
	require.Len(t, input.Entries, 4)
	for i, expected := range []struct{ name, version, state string }{
		{"ruff", "0.1.0", "declared"}, {"black", "24.1", "declared"},
		{"unpinned", "", "unresolved"}, {"server", "2.0", "declared"},
	} {
		require.Equal(t, expected.name, input.Entries[i].Name)
		require.Equal(t, expected.version, input.Entries[i].Version)
		require.Equal(t, expected.state, input.Entries[i].State)
		require.Equal(t, "pypi", input.Entries[i].Properties["gh-aw:ecosystem"])
	}
}

func TestSBOMIncludesRedactedRAIAssessment(t *testing.T) {
	lock := []byte("name: test\njobs: {}\n")
	enabled := "${{ inputs.detect }}"
	data := &WorkflowData{
		Intent: "PRIVATE_WORKFLOW_INTENT",
		SafeOutputs: &SafeOutputsConfig{
			Staged:       templatableBoolPtr("${{ inputs.staged }}"),
			CreateIssues: &CreateIssuesConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("false")}},
			ThreatDetection: &ThreatDetectionConfig{
				EnabledExpr: &enabled,
				Prompt:      "PRIVATE_DETECTOR_PROMPT",
			},
			Env: map[string]string{"API_TOKEN": "PRIVATE_SAFE_OUTPUT_SECRET"},
		},
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{
			Type: SandboxTypeAWF, Runtime: AgentRuntimeCloudHypervisor,
		}},
		Network: network.Config{
			Allowed:           []string{"github"},
			ExplicitlyDefined: true,
			Firewall:          &network.FirewallConfig{Enabled: true},
		},
		Tools: &ToolsConfig{GitHub: &GitHubToolConfig{Allowed: GitHubAllowedTools{"issue_read"}}},
	}
	withMetadata, err := WithSBOMMetadata(lock, data, nil)
	require.NoError(t, err)
	require.NotContains(t, string(withMetadata), "inputs.staged")
	require.NotContains(t, string(withMetadata), "inputs.detect")
	require.NotContains(t, string(withMetadata), "PRIVATE_DETECTOR_PROMPT")
	require.NotContains(t, string(withMetadata), "PRIVATE_SAFE_OUTPUT_SECRET")
	require.NotContains(t, string(withMetadata), "PRIVATE_WORKFLOW_INTENT")

	input, err := collectSBOM(withMetadata, "test.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, input.RAI)
	require.Equal(t, bom.RAIStateUnresolved, input.RAI.SafeOutputs.GlobalStaging.State)
	require.Equal(t, bom.RAIStateUnresolved, input.RAI.SafeOutputs.Outputs[0].Staging.State)
	require.Empty(t, input.RAI.SafeOutputs.Outputs[0].Staging.Value)
	require.Equal(t, bom.RAIStateUnresolved, input.RAI.ThreatDetection.State)
	require.Empty(t, input.RAI.ThreatDetection.Mode.Value)
	require.Equal(t, "awf", input.RAI.Sandbox.Selected.Value)
	require.Equal(t, "cloud-hypervisor", input.RAI.Sandbox.AgentRuntime.Value)
	require.Equal(t, "allowlist", input.RAI.Sandbox.Network.Value)
	require.Equal(t, "github_allowlist", input.RAI.Sandbox.ToolRestrictions.Value)
	require.NotNil(t, input.RAI.Assessment)
	require.Contains(t, input.RAI.Assessment.Disclaimer, "not a Microsoft Standard assessment")
	findings := make(map[string]bom.RAIAssessmentFinding)
	for _, finding := range input.RAI.Assessment.Findings {
		require.Equal(t, "needs_review", finding.Status, "there is no manual approval gate")
		findings[finding.ID] = finding
	}
	require.Contains(t, findings["privacy-protection"].Evidence, "A network policy is declared.")
	require.Contains(t, findings["privacy-protection"].Evidence, "A sandbox configuration is declared.")
	require.Contains(t, findings["accountability-impact-assessment"].Evidence, "A workflow intent is declared.")

	exported, err := ExportSBOM(withMetadata, "test.lock.yml")
	require.NoError(t, err)
	roundTripped, err := bom.RAIRecordFromSBOM(exported)
	require.NoError(t, err)
	require.Equal(t, input.RAI, roundTripped)
	require.NotContains(t, string(exported), "PRIVATE")
}

func TestSBOMRAIAssessmentDistinguishesDisabledAndStaged(t *testing.T) {
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			Staged: templatableBoolPtr("true"),
			CreateIssues: &CreateIssuesConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Staged: templatableBoolPtr("false")},
			},
			ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true},
		},
	}
	record := compileRAIRecord(data)
	require.Equal(t, bom.RAIStateResolved, record.SafeOutputs.State)
	require.Equal(t, "staged", record.SafeOutputs.Outputs[0].Staging.Value)
	require.Equal(t, bom.RAIStateDisabled, record.ThreatDetection.State)

	disabled := compileRAIRecord(&WorkflowData{})
	require.Equal(t, bom.RAIStateDisabled, disabled.SafeOutputs.State)
	require.Equal(t, bom.RAIStateNotApplicable, disabled.ThreatDetection.State)
	require.Equal(t, bom.RAIStateDisabled, disabled.Sandbox.State)
	require.NoError(t, disabled.Validate())
}
