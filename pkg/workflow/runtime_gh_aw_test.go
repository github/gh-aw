//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectRuntimeFromCommand_GhAw(t *testing.T) {
	t.Run("release build uses compiler version", func(t *testing.T) {
		requirements := make(map[string]*RuntimeRequirement)
		detectRuntimeFromCommand("gh aw add https://github.com/githubnext/agentics/blob/main/workflows/ci-doctor.md", requirements, "v9.9.9")

		req, ok := requirements["gh-aw"]
		require.True(t, ok)
		assert.Equal(t, "v9.9.9", req.Version)
	})

	t.Run("dev build uses current build version", func(t *testing.T) {
		requirements := make(map[string]*RuntimeRequirement)
		detectRuntimeFromCommand("gh aw add https://github.com/githubnext/agentics/blob/main/workflows/ci-doctor.md", requirements, "dev-build-sha")

		req, ok := requirements["gh-aw"]
		require.True(t, ok)
		assert.Equal(t, "dev-build-sha", req.Version)
	})
}

func TestGetDomainsFromRuntimes_GhAw(t *testing.T) {
	domains := getDomainsFromRuntimes(map[string]runtimes.Entry{"gh-aw": {Version: "v0.72.1"}})

	assert.Contains(t, domains, "github.com")
	assert.Contains(t, domains, "github.github.com")
	assert.Contains(t, domains, "raw.githubusercontent.com")
}

func TestGenerateRuntimeSetupSteps_GhAw_DevBuildsFromSource(t *testing.T) {
	originalVersion := GetVersion()
	originalRelease := IsRelease()
	t.Cleanup(func() {
		SetVersion(originalVersion)
		SetIsRelease(originalRelease)
	})

	SetVersion("dev-build-sha")
	SetIsRelease(false)

	ghAwRuntime := findRuntimeByID("gh-aw")
	require.NotNil(t, ghAwRuntime)

	steps := GenerateRuntimeSetupSteps([]RuntimeRequirement{{
		Runtime: ghAwRuntime,
		Version: "",
	}}, nil)
	require.NotEmpty(t, steps)

	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "Build and install gh-aw CLI from source")
	assert.Contains(t, content, "gh extension remove aw || true")
	assert.Contains(t, content, "make build")
	assert.Contains(t, content, "gh extension install .")
	assert.Contains(t, content, "gh aw version")
	assert.Contains(t, content, "GH_TOKEN: ${{ github.token }}")
	assert.NotContains(t, content, "setup-cli@")
}

func TestGenerateRuntimeSetupSteps_GhAw_ReleaseUsesSetupCLI(t *testing.T) {
	originalVersion := GetVersion()
	originalRelease := IsRelease()
	t.Cleanup(func() {
		SetVersion(originalVersion)
		SetIsRelease(originalRelease)
	})

	SetVersion("v0.72.1")
	SetIsRelease(true)

	ghAwRuntime := findRuntimeByID("gh-aw")
	require.NotNil(t, ghAwRuntime)

	steps := GenerateRuntimeSetupSteps([]RuntimeRequirement{{
		Runtime: ghAwRuntime,
		Version: "",
	}}, nil)
	require.NotEmpty(t, steps)

	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "uses: github/gh-aw-actions/setup-cli@")
	assert.Contains(t, content, "version: v0.72.1")
}

func TestGenerateRuntimeSetupSteps_GhAw_ReleaseMergesAndSortsExtraFields(t *testing.T) {
	originalVersion := GetVersion()
	originalRelease := IsRelease()
	t.Cleanup(func() {
		SetVersion(originalVersion)
		SetIsRelease(originalRelease)
	})

	SetVersion("v0.72.1")
	SetIsRelease(true)

	ghAwRuntime := *findRuntimeByID("gh-aw")
	ghAwRuntime.ExtraWithFields = map[string]string{
		"alpha": "'runtime'",
		"zeta":  "false",
	}

	steps := GenerateRuntimeSetupSteps([]RuntimeRequirement{{
		Runtime: &ghAwRuntime,
		ExtraFields: map[string]any{
			"alpha": "user",
			"beta":  true,
		},
	}}, nil)
	require.NotEmpty(t, steps)

	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "alpha: user")
	assert.NotContains(t, content, "alpha: 'runtime'")
	assert.Contains(t, content, "beta: true")
	assert.Contains(t, content, "zeta: false")
	assert.Less(t, strings.Index(content, "alpha: user"), strings.Index(content, "beta: true"))
	assert.Less(t, strings.Index(content, "beta: true"), strings.Index(content, "zeta: false"))
}

func TestGenerateRuntimeSetupSteps_GhAw_ReleaseUsesWorkflowDataPin(t *testing.T) {
	originalVersion := GetVersion()
	originalRelease := IsRelease()
	t.Cleanup(func() {
		SetVersion(originalVersion)
		SetIsRelease(originalRelease)
	})

	SetVersion("v0.72.1")
	SetIsRelease(true)

	ghAwRuntime := findRuntimeByID("gh-aw")
	require.NotNil(t, ghAwRuntime)

	cache := actioncache.NewActionCache(t.TempDir())
	sha := "0123456789abcdef0123456789abcdef01234567"
	cache.Set("github/gh-aw-actions/setup-cli", "v0.72.1", sha)

	data := &WorkflowData{}
	pins := actionPinServices{actionReferences: actionReferences{
		cache:    cache,
		resolver: actioncache.NewActionResolver(cache),
	}}

	steps := generateRuntimeSetupStepsWithPins([]RuntimeRequirement{{
		Runtime: ghAwRuntime,
		Version: "",
	}}, &data.Document, pins)
	require.NotEmpty(t, steps)

	content := strings.Join(steps[0], "\n")
	assert.Contains(t, content, "uses: github/gh-aw-actions/setup-cli@"+sha)
	assert.Contains(t, content, "version: v0.72.1")
}

func TestGenerateAgenticWorkflowsInstallStepUsesCompilerActionCache(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	compiler := NewCompiler(WithVersion("v1.2.3"))
	compiler.actionMode = ActionModeRelease
	require.True(t, compiler.GetSharedActionCache().Set("github/gh-aw-actions/setup-cli", "v1.2.3", sha))

	pins := compiler.standaloneSteps().pinServices()
	steps := agenticWorkflowsInstallSteps(ghAwSetupStepConfig{
		actionMode: ActionModeRelease, cliVersion: "v1.2.3", actionRepo: GitHubActionsOrgRepo + "/setup-cli",
		pinContext: pins.pinContext(&WorkflowDocument{}), actionPins: pins.actionReferences,
	})
	require.Len(t, steps, 2)
	rendered := workflowyaml.SharedSteps(steps...)
	assert.Contains(t, rendered, "Copy gh-aw binary for MCP Server\n        run: |\n")
	assert.Contains(t, rendered, "uses: github/gh-aw-actions/setup-cli@"+sha+" # v1.2.3")
	assert.NotContains(t, rendered, "uses: github/gh-aw-actions/setup-cli@v1.2.3")
}
