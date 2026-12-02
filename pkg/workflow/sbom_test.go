package workflow

import (
	"net/url"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/stretchr/testify/require"
)

func TestSBOMCollector(t *testing.T) {
	hash := strings.Repeat("a", 64)
	frontmatterHash := strings.Repeat("b", 64)
	lock := []byte(`# gh-aw-metadata: {"schema_version":"v4","frontmatter_hash":"` + frontmatterHash + `","body_hash":"` + hash + `","compiler_version":"v1.2.3","agent_id":"copilot","engine_versions":{"copilot":"1.0.0"}}
# gh-aw-manifest: {"version":1,"actions":[{"repo":"actions/checkout","sha":"abc","version":"v4"}],"containers":[{"image":"example/agent:1","pinned_image":"example/agent:1@sha256:` + hash + `"}],"skills":["org/repo/skill@abc"],"plugins":["org/plugin@def"],"mcp_servers":[{"name":"search","tools":["find"]}]}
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
	require.NoError(t, bom.Validate(first))
	require.NoError(t, bom.CheckBinding(first, lock, SBOMWorkflowHash(lock)))
	require.Error(t, bom.CheckBinding(first, append(lock, '\n'), SBOMWorkflowHash(lock)))
}

func TestSBOMCollectorIncompleteLegacyLock(t *testing.T) {
	input, err := collectSBOM([]byte("name: Legacy\njobs: {}\n"), "legacy.lock.yml")
	require.NoError(t, err)
	require.Empty(t, input.CompilerVersion)
	require.Empty(t, input.WorkflowHash)
	require.Contains(t, input.Missing, "compiled dependency manifest is not available")
	require.Contains(t, input.Missing, "compiler and engine lock metadata are not available")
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
		CompiledVersion:   "v1.2.3",
		ImportedFiles:     []string{"direct.md", "transitive.md", "@builtin:engines/copilot.md"},
		IncludedFiles:     []string{"included.md"},
		RepositoryImports: []string{"org/repository@abc"},
		AgentImportSpec:   "org/repository/agent.md@abc",
		CachedRuntimeRequirements: []RuntimeRequirement{{
			Runtime: &Runtime{ID: "python", DefaultVersion: "3.13"},
		}},
		ResolvedMCPServers: map[string]any{
			"remote": map[string]any{
				"url":     endpoint,
				"headers": map[string]any{"Authorization": "DO-NOT-EXPORT"},
				"env":     map[string]any{"API_TOKEN": "DO-NOT-EXPORT"},
			},
			"local": map[string]any{
				"command": "npx", "args": []string{"-y", "@example/mcp@1.2.3", "--token", "DO-NOT-EXPORT"},
			},
		},
	}
	withMetadata, err := WithSBOMMetadata(lock, data)
	require.NoError(t, err)
	require.NotContains(t, string(withMetadata), "DO-NOT-EXPORT")
	require.NotContains(t, string(withMetadata), "/private")
	again, err := WithSBOMMetadata(withMetadata, data)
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
